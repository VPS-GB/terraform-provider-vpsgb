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

func TestServersDataSource_unit(t *testing.T) {
	list := capturedServers(t, "servers-list")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /servers": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("group") == "web" {
				if q.Get("status") != "active" || q["tag"][0] != "env:prod" || q.Get("limit") != "100" {
					t.Errorf("filters not sent as the API takes them: %s", r.URL.RawQuery)
				}
				jsonBody(200, `{"data":[],"meta":{"pagination":{"next_cursor":null,"total":0}}}`)(w, r)
				return
			}
			list(w, r)
		},
	})
	ds := "data.vpsgb_servers.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `
data "vpsgb_servers" "all" {}
data "vpsgb_servers" "filtered" {
  status = "active"
  group  = "web"
  tags   = { env = "prod" }
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers"), knownvalue.ListSizeExact(4)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers").AtSliceIndex(0).AtMapKey("state"), knownvalue.StringExact("unknown")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers").AtSliceIndex(1).AtMapKey("status"), knownvalue.StringExact("provisioning")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers").AtSliceIndex(1).AtMapKey("state"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers").AtSliceIndex(2).AtMapKey("status_reason"), knownvalue.StringExact("under_review")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers").AtSliceIndex(3).AtMapKey("required_action").AtMapKey("type"), knownvalue.StringExact("payment")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("servers").AtSliceIndex(3).AtMapKey("payment").AtMapKey("status"), knownvalue.StringExact("due")),
				statecheck.ExpectKnownValue("data.vpsgb_servers.filtered", tfjsonpath.New("servers"), knownvalue.ListSizeExact(0)),
			},
		}},
	})
}

func TestAccServersServersDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_servers" "all" {}
data "vpsgb_servers" "web" {
  group = "web"
  tags  = { env = "prod" }
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_servers.all", tfjsonpath.New("servers"), knownvalue.ListSizeExact(4)),
				statecheck.ExpectKnownValue("data.vpsgb_servers.web", tfjsonpath.New("servers"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_servers.web", tfjsonpath.New("servers").AtSliceIndex(0).AtMapKey("status"), knownvalue.StringExact("active")),
			},
		}},
	})
}
