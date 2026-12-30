package provider

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Acceptance: the paid resources against a test instance of the
// API. The plan shows the price, the apply
// orders it, the customer pays via the
// VPSGB_ACC_SETTLE script, vpsgb_order_ready reaches active,
// import reads it back, and a destroy plan is refused.

func settleOrder(t *testing.T, clientRef string) {
	t.Helper()
	script := os.Getenv("VPSGB_ACC_SETTLE")
	if script == "" {
		t.Skip("VPSGB_ACC_SETTLE is not set (the script that pays a test order)")
	}
	out, err := exec.Command("php", script, clientRef).CombinedOutput()
	if err != nil {
		t.Fatalf("settle %s: %v: %s", clientRef, err, out)
	}
	t.Logf("settled: %s", out)
}

func accPaidCase(t *testing.T, addr, resourceCfg, clientRef, price string, ignore ...string) resource.TestCase {
	ready := fmt.Sprintf(`
resource "vpsgb_order_ready" "it" {
  id      = %s.id
  timeout = "3m"
}
`, addr)
	removed := fmt.Sprintf(`
removed {
  from = %s
  lifecycle { destroy = false }
}
`, addr)
	provider := `
provider "vpsgb" {
  poll_interval = "1s"
}
`
	return resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: provider + resourceCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact(price)),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("client_reference"), knownvalue.StringExact(clientRef)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact(price)),
				},
			},
			{
				PreConfig: func() { settleOrder(t, clientRef) },
				Config:    provider + resourceCfg + ready,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_order_ready.it", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				},
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: ignore,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[addr].Primary.ID, nil
				},
				Config: provider + resourceCfg + ready,
			},
			{
				// A destroy plan is refused: destroying would not stop the billing.
				Config:      provider,
				ExpectError: regexp.MustCompile(`cannot be destroyed this way`),
			},
			{Config: provider + removed},
		},
	}
}

func accRef(kind string) string {
	return "acc-" + kind + "-" + strconv.FormatInt(time.Now().UnixNano()%1e10, 36)
}

func TestAccPaidServer(t *testing.T) {
	ref := accRef("server")
	cfg := fmt.Sprintf(`
resource "vpsgb_server" "it" {
  name             = "acc-web"
  plan             = "AG-2.8"
  image            = "debian-12"
  ssh_public_key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl acc@example"
  client_reference = %q
  tags             = { env = "acc" }
}
`, ref)
	// ssh_public_key is not read back (the API keeps its fingerprint); an
	// imported VPS's price is its order snapshot (the plan showed 0.00 due now:
	// nothing is invoiced until approval).
	resource.Test(t, accPaidCase(t, "vpsgb_server.it", cfg, ref, "12.50", "ssh_public_key", "price"))
}

func TestAccPaidLoadBalancer(t *testing.T) {
	ref := accRef("lb")
	cfg := fmt.Sprintf(`
resource "vpsgb_load_balancer" "it" {
  name             = "acc-lb"
  plan             = "lb-standard"
  client_reference = %q
}
`, ref)
	resource.Test(t, accPaidCase(t, "vpsgb_load_balancer.it", cfg, ref, "6.00"))
}

// accFreshAccount runs a test as VPSGB_ACC_FRESH_TOKEN's account when it is set:
// object storage and a managed service are one per account, and a combined
// run has already given the main test account both.
func accFreshAccount(t *testing.T) {
	t.Helper()
	if v := os.Getenv("VPSGB_ACC_FRESH_TOKEN"); v != "" {
		t.Setenv("VPSGB_TOKEN", v)
	}
}

func TestAccPaidObjectStorage(t *testing.T) {
	accFreshAccount(t)
	ref := accRef("os")
	cfg := fmt.Sprintf(`
resource "vpsgb_object_storage" "it" {
  plan             = "obj-50"
  client_reference = %q
}
`, ref)
	resource.Test(t, accPaidCase(t, "vpsgb_object_storage.it", cfg, ref, "1.50"))
}
