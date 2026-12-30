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

func TestObjectStoragePlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                tokenOK,
		"GET /object-storage-plans": captured(t, "open/object-storage-plans.json"),
	})
	ds := "data.vpsgb_object_storage_plans.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_object_storage_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans"), knownvalue.ListSizeExact(5)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(4), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("obj-1000"), "storage_gb": knownvalue.Int64Exact(1000), "s3_compatible": knownvalue.Bool(true),
					"price": knownvalue.ObjectPartial(map[string]knownvalue.Check{"amount": knownvalue.StringExact("16.00")}),
				})),
			},
		}},
	})
}

func TestAccCatalogueObjectStoragePlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_object_storage_plans.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_object_storage_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("code"), knownvalue.StringExact("obj-50")),
			},
		}},
	})
}
