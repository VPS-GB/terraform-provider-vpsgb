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

func TestManagedServicePlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                 tokenOK,
		"GET /managed-service-plans": captured(t, "open/managed-service-plans.json"),
	})
	ds := "data.vpsgb_managed_service_plans.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_managed_service_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans"), knownvalue.ListSizeExact(8)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(4), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("monitoring"), "category": knownvalue.StringExact("monitoring"),
					"unit":                knownvalue.ObjectExact(map[string]knownvalue.Check{"code": knownvalue.StringExact("host"), "name": knownvalue.StringExact("monitored host"), "name_plural": knownvalue.StringExact("monitored hosts")}),
					"quantity":            knownvalue.ObjectExact(map[string]knownvalue.Check{"min": knownvalue.Int64Exact(1), "max": knownvalue.Int64Exact(100), "default": knownvalue.Int64Exact(5)}),
					"unit_price":          knownvalue.ObjectPartial(map[string]knownvalue.Check{"amount": knownvalue.StringExact("6.00")}),
					"storage_gb_per_unit": knownvalue.Null(), "onboarding_hours": knownvalue.Null(), "orderable": knownvalue.Bool(true),
					"options": knownvalue.ListSizeExact(4),
				})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(4).AtMapKey("options").AtSliceIndex(1), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("logs"), "per_unit": knownvalue.Bool(true), "default": knownvalue.Bool(false),
				})),
			},
		}},
	})
}

func TestAccCatalogueManagedServicePlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_managed_service_plans.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_managed_service_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("code"), knownvalue.StringExact("backup-workstations")),
			},
		}},
	})
}
