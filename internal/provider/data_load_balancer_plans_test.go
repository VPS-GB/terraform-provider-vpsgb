package provider

import (
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestLoadBalancerPlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":               tokenOK,
		"GET /load-balancer-plans": captured(t, "open/load-balancer-plans.json"),
	})
	ds := "data.vpsgb_load_balancer_plans.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_load_balancer_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans"), knownvalue.ListSizeExact(3)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(1), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("lb-plus"), "max_listeners": knownvalue.Int64Exact(5),
					"max_targets_per_listener": knownvalue.Int64Exact(15), "public_address": knownvalue.Bool(true),
					"price":     knownvalue.ObjectExact(map[string]knownvalue.Check{"amount": knownvalue.StringExact("12.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month")}),
					"orderable": knownvalue.Bool(true),
				})),
			},
		}},
	})
}

func TestAccCatalogueLoadBalancerPlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_load_balancer_plans.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_load_balancer_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("code"), knownvalue.StringExact("lb-standard")),
			},
		}},
	})
}
