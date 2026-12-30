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

func TestCertificatePlansDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":             tokenOK,
		"GET /certificate-plans": captured(t, "open/certificate-plans.json"),
	})
	ds := "data.vpsgb_certificate_plans.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_certificate_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans"), knownvalue.ListSizeExact(19)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("ssl-gb-lite-dv"), "validation": knownvalue.StringExact("DV"), "term_months": knownvalue.Int64Exact(12),
					"included_names": knownvalue.Null(),
					"price":          knownvalue.ObjectExact(map[string]knownvalue.Check{"amount": knownvalue.StringExact("19.99"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.Null()}),
				})),
			},
		}},
	})
}

func TestAccCatalogueCertificatePlans(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_certificate_plans.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_certificate_plans" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plans").AtSliceIndex(0).AtMapKey("term_months"), knownvalue.Int64Exact(12)),
			},
		}},
	})
}
