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

func TestWebSitesDataSource_unit(t *testing.T) {
	list := capturedWebcerts(t, "web-sites")
	var gotQuery string
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /web-sites": func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.RawQuery
			list(w, r)
		},
	})
	ds := "data.vpsgb_web_sites.prod"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `
data "vpsgb_web_sites" "prod" {
  status = "active"
  group  = "production"
  tags   = { env = "it" }
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("web_sites"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("web_sites").AtSliceIndex(0).AtMapKey("id"), knownvalue.StringExact("VPSGB-WEB-9A5PDMGB")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("web_sites").AtSliceIndex(0).AtMapKey("state"), knownvalue.StringExact("unknown")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("web_sites").AtSliceIndex(1).AtMapKey("php_enabled"), knownvalue.Bool(false)),
			},
		}},
	})
	if gotQuery != "group=production&limit=100&status=active&tag=env%3Ait" {
		t.Errorf("filters sent as %q", gotQuery)
	}
}

func TestAccWebSitesDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_web_sites" "all" {}
data "vpsgb_web_sites" "prod" { group = "production" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_web_sites.all", tfjsonpath.New("web_sites"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue("data.vpsgb_web_sites.prod", tfjsonpath.New("web_sites"), knownvalue.ListSizeExact(1)),
			},
		}},
	})
}
