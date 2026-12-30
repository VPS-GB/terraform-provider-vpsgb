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

func TestGameTitlesDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":       tokenOK,
		"GET /game-titles": capturedPages(t, "open/game-titles.json", "open/game-titles.page2.json", "open/game-titles.page3.json"),
	})
	ds := "data.vpsgb_game_titles.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_game_titles" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("titles"), knownvalue.ListSizeExact(230)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("category"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("titles").AtSliceIndex(0), knownvalue.ObjectPartial(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("abiotic-factor"), "category": knownvalue.StringExact("games"),
					"min_memory_mb": knownvalue.Int64Exact(2048), "unavailable_reason": knownvalue.StringExact("by_request"),
				})),
			},
		}},
	})
}

func TestAccCatalogueGameTitles(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_game_titles.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_game_titles" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("titles"), knownvalue.ListSizeExact(230)),
			},
		}},
	})
}

// category is passed to the API, which filters; every page still followed.
func TestGameTitlesDataSource_category(t *testing.T) {
	apps := capture(t, "open/game-titles.category-apps.json")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /game-titles": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("category") != "apps" {
				t.Errorf("category not sent: %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(apps))
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_game_titles" "apps" { category = "apps" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_game_titles.apps", tfjsonpath.New("titles"), knownvalue.ListSizeExact(7)),
				statecheck.ExpectKnownValue("data.vpsgb_game_titles.apps", tfjsonpath.New("titles").AtSliceIndex(1).AtMapKey("code"), knownvalue.StringExact("code-server")),
			},
		}},
	})
}
