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

func TestServerPlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":        tokenOK,
		"GET /server-plans": captured(t, "open/server-plans.json"),
	})
	plans := tfjsonpath.New("plans")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", plans, knownvalue.ListSizeExact(14)),
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", plans.AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code":         knownvalue.StringExact("AB-1.1"),
					"name":         knownvalue.StringExact("Basic 1"),
					"family":       knownvalue.StringExact("basic"),
					"vcpu":         knownvalue.Float64Exact(1),
					"cpu_share":    knownvalue.Null(),
					"memory_mb":    knownvalue.Int64Exact(1024),
					"disk_gb":      knownvalue.Int64Exact(10),
					"architecture": knownvalue.StringExact("aarch64"),
					"price": knownvalue.ObjectExact(map[string]knownvalue.Check{
						"amount": knownvalue.StringExact("5.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month"),
					}),
					"orderable":           knownvalue.Bool(true),
					"unavailable_reason":  knownvalue.Null(),
					"unavailable_message": knownvalue.Null(),
					"region_ids":          knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("lon1")}),
					"options":             knownvalue.ListSizeExact(5),
				})),
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", plans.AtSliceIndex(0).AtMapKey("options").AtSliceIndex(1), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"group":         knownvalue.StringExact("storage"),
					"group_name":    knownvalue.StringExact("Storage"),
					"code":          knownvalue.StringExact("plus-50"),
					"name":          knownvalue.StringExact("+50 GB"),
					"extra_disk_gb": knownvalue.Int64Exact(50),
					"price": knownvalue.ObjectExact(map[string]knownvalue.Check{
						"amount": knownvalue.StringExact("2.50"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month"),
					}),
					"default":             knownvalue.Bool(false),
					"orderable":           knownvalue.Bool(false),
					"unavailable_reason":  knownvalue.StringExact("by_request"),
					"unavailable_message": knownvalue.StringExact("That storage upgrade is not available to order online yet -- ask us and we will size it with you."),
				})),
			},
		}},
	})
}

// The live gates: every plan listed, none orderable, the reason neutral.
func TestServerPlansDataSource_closedGates(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":        tokenOK,
		"GET /server-plans": captured(t, "closed/server-plans.json"),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", tfjsonpath.New("plans").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"orderable":          knownvalue.Bool(false),
					"unavailable_reason": knownvalue.StringExact("not_yet_available"),
				})),
			},
		}},
	})
}

// Public: works with no token at all, and never calls GET /token.
func TestServerPlansDataSource_noToken(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /server-plans": captured(t, "open/server-plans.json"),
	})
	t.Setenv("VPSGB_TOKEN", "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "vpsgb" {
  endpoint = "` + srv.URL + `/api/v1"
}
data "vpsgb_server_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", tfjsonpath.New("plans"), knownvalue.ListSizeExact(14)),
			},
		}},
	})
}

func TestAccCatalogueServerPlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_server_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", tfjsonpath.New("plans").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code":       knownvalue.StringExact("AB-1.1"),
					"memory_mb":  knownvalue.Int64Exact(1024),
					"region_ids": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("lon1")}),
					"price": knownvalue.ObjectExact(map[string]knownvalue.Check{
						"amount": knownvalue.StringExact("5.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month"),
					}),
				})),
				statecheck.ExpectKnownValue("data.vpsgb_server_plans.all", tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("options"), knownvalue.ListSizeExact(5)),
			},
		}},
	})
}
