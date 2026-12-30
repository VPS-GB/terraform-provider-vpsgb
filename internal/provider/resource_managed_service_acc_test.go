package provider

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// Acceptance: vpsgb_managed_service, vpsgb_certificate and vpsgb_game_server
// against a test instance of the API. The plan shows the price, the apply orders it, the customer pays
// (and approves a certificate's validation) via the
// VPSGB_ACC_SETTLE script, vpsgb_order_ready reaches active, import reads it back --
// then a managed service is changed (priced at plan, accepted at apply) and
// cancelled by destroy; the others refuse a destroy plan.

func settleOrderArgs(t *testing.T, args ...string) {
	t.Helper()
	script := os.Getenv("VPSGB_ACC_SETTLE")
	if script == "" {
		t.Skip("VPSGB_ACC_SETTLE is not set (the script that pays a test order)")
	}
	out, err := exec.Command("php", append([]string{script}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("settle %v: %v: %s", args, err, out)
	}
	t.Logf("settled: %s", out)
}

const accProvider = `
provider "vpsgb" {
  poll_interval = "1s"
}
`

func accReady(addr string) string {
	return fmt.Sprintf(`
resource "vpsgb_order_ready" "it" {
  id      = %s.id
  timeout = "3m"
}
`, addr)
}

func accRemoved(addr string) string {
	return fmt.Sprintf(`
removed {
  from = %s
  lifecycle { destroy = false }
}
`, addr)
}

func TestAccPaidManagedService(t *testing.T) {
	accFreshAccount(t)
	ref := accRef("ms")
	cfg := func(qty int, extra string) string {
		return fmt.Sprintf(`
resource "vpsgb_managed_service" "it" {
  plan             = "monitoring"
  quantity         = %d
  options          = { telemetry = "metrics" }
  company_name     = "Alice Fakekit Ltd"
  contact_name     = "Alice Fakekit"
  contact_email    = "alice@example.com"
  client_reference = %q
  tags             = { env = "acc" }
  %s
}
`, qty, ref, extra)
	}
	addr := "vpsgb_managed_service.it"
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: accProvider + cfg(2, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("12.00")),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("due_now"), knownvalue.StringExact("12.00")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("client_reference"), knownvalue.StringExact(ref)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("status"), knownvalue.StringExact("awaiting_customer")),
				},
			},
			{
				PreConfig:         func() { settleOrderArgs(t, ref) },
				Config:            accProvider + cfg(2, "") + accReady(addr),
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue("vpsgb_order_ready.it", tfjsonpath.New("status"), knownvalue.StringExact("active"))},
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				// The import reads every option group (the configuration names one).
				ImportStateVerifyIgnore: []string{"options"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					id = s.RootModule().Resources[addr].Primary.ID
					return id, nil
				},
				Config: accProvider + cfg(2, "") + accReady(addr),
			},
			{
				// The bill changes: the plan shows it, the apply accepts exactly it.
				Config: accProvider + cfg(3, "") + accReady(addr),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("18.00")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("quantity"), knownvalue.Int64Exact(3)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("pending_change"), knownvalue.Null()),
				},
			},
			{
				// Without on_destroy = "cancel", a destroy plan is refused.
				Config:      accProvider,
				ExpectError: regexp.MustCompile(`on_destroy is not set to "cancel"`),
			},
			{Config: accProvider + cfg(3, `on_destroy = "cancel"`) + accReady(addr)},
			// Destroy cancels it (30 days' notice); it leaves state as billing is confirmed stopped.
			{Config: accProvider},
		},
		CheckDestroy: func(_ *terraform.State) error {
			c := client.New(os.Getenv("VPSGB_ENDPOINT"), os.Getenv("VPSGB_TOKEN"))
			o, err := c.GetPaid(context.Background(), "/managed-services", id)
			if err != nil {
				return err
			}
			if o.Status != "cancelling" || o.Cancellation.BillingStopped == nil || !*o.Cancellation.BillingStopped {
				return fmt.Errorf("after destroy, %s is %s (billing stopped %v), want cancelling with billing stopped", id, o.Status, o.Cancellation.BillingStopped)
			}
			return nil
		},
	})
}
