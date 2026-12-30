package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Acceptance: vpsgb_game_server against a test instance (helpers in
// resource_managed_service_acc_test.go).

func TestAccPaidGameServer(t *testing.T) {
	ref := accRef("game")
	cfg := fmt.Sprintf(`
resource "vpsgb_game_server" "it" {
  title            = "beammp"
  plan             = "gh-2"
  name             = "Acc world"
  client_reference = %q
}
`, ref)
	addr := "vpsgb_game_server.it"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: accProvider + cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("6.00")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(addr, tfjsonpath.New("client_reference"), knownvalue.StringExact(ref))},
			},
			{
				PreConfig:         func() { settleOrderArgs(t, ref) },
				Config:            accProvider + cfg + accReady(addr),
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue("vpsgb_order_ready.it", tfjsonpath.New("status"), knownvalue.StringExact("active"))},
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[addr].Primary.ID, nil
				},
				Config: accProvider + cfg + accReady(addr),
			},
			{Config: accProvider, ExpectError: regexp.MustCompile(`cannot be destroyed this way`)},
			{Config: accProvider + accRemoved(addr)},
		},
	})
}
