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

func TestWebSitePlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":          tokenOK,
		"GET /web-site-plans": captured(t, "open/web-site-plans.json"),
	})
	ds := "data.vpsgb_web_site_plans.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_web_site_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("linux"), "storage_gb": knownvalue.Int64Exact(10), "bandwidth_gb": knownvalue.Null(),
					"php_version": knownvalue.StringExact("8.4"), "orderable": knownvalue.Bool(true),
					"price": knownvalue.ObjectPartial(map[string]knownvalue.Check{"amount": knownvalue.StringExact("1.99")}),
				})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("options").AtSliceIndex(2), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"group": knownvalue.StringExact("storage"), "group_name": knownvalue.StringExact("Storage"), "code": knownvalue.StringExact("25gb"),
					"name": knownvalue.StringExact("25GB SSD"), "storage_gb": knownvalue.Int64Exact(25), "default": knownvalue.Bool(false),
					"price": knownvalue.ObjectExact(map[string]knownvalue.Check{"amount": knownvalue.StringExact("1.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month")}),
				})),
			},
		}},
	})
}

func TestAccCatalogueWebSitePlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_web_site_plans.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_web_site_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("code"), knownvalue.StringExact("linux")),
			},
		}},
	})
}
