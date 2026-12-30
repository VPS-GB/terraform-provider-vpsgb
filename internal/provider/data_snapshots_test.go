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

func TestSnapshotsDataSource_unit(t *testing.T) {
	list := capturedServers(t, "snapshots")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /snapshots": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("server_id") != "VPSGB-VPS-F6S62322" {
				t.Errorf("server_id filter not sent: %s", r.URL.RawQuery)
			}
			list(w, r)
		},
	})
	ds := "data.vpsgb_snapshots.web"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_snapshots" "web" { server_id = "VPSGB-VPS-F6S62322" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("snapshots"), knownvalue.ListExact([]knownvalue.Check{knownvalue.ObjectExact(map[string]knownvalue.Check{
					"id":         knownvalue.StringExact("0175ca09-7fec-4b45-bc7a-b34467adea2a"),
					"name":       knownvalue.StringExact("before upgrade 2026-10-16 08:46"),
					"server_id":  knownvalue.StringExact("VPSGB-VPS-F6S62322"),
					"status":     knownvalue.StringExact("available"),
					"size_bytes": knownvalue.NotNull(),
					"created_at": knownvalue.StringExact("2026-10-16T08:46:17Z"),
				})})),
			},
		}},
	})
}

func TestAccServersSnapshotsDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: accChain + `data "vpsgb_snapshots" "of" { server_id = local.server_id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_snapshots.of", tfjsonpath.New("snapshots"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_snapshots.of", tfjsonpath.New("snapshots").AtSliceIndex(0).AtMapKey("status"), knownvalue.StringExact("available")),
			},
		}},
	})
}
