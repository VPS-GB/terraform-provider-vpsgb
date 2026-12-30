package provider

import (
	"encoding/json"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// vpsgb_game_server against fakeAPI, with captured answers (testdata/paid2/;
// helpers in resource_managed_service_test.go).

const gameConfig = `
resource "vpsgb_game_server" "g" {
  title            = "beammp"
  plan             = "gh-2"
  name             = %q
  client_reference = %q
  tags             = { env = "it" }
  group            = "it-group"
}
`

// TestPaidGameServerPriceCreateImmutableDestroy proves: the price in the plan;
// the create sends title, plan, name and exactly that price; a renamed server
// is a plan-time error (no rename exists); a destroy plan is refused.
func TestPaidGameServerPriceCreateImmutableDestroy(t *testing.T) {
	create := paid2Fixture(t, "create-game_server")
	d := fixtureData(t, create)
	id, cref, name := d["id"].(string), d["client_reference"].(string), d["name"].(string)
	var creates int
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"POST /quotes": jsonBody(200, paid2Fixture(t, "quote-game_server")),
		"POST /game-servers": func(w http.ResponseWriter, r *http.Request) {
			creates++
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			acc, _ := b["accept"].(map[string]any)
			if b["title"] != "beammp" || b["plan"] != "gh-2" || b["name"] != name || acc["recurring"] != "6.00" || acc["due_now"] != "6.00" {
				t.Errorf("create body: %v", b)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(create))
		},
		"GET /game-servers/" + id: jsonBody(200, create),
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg + fmtS(gameConfig, name, cref),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue("vpsgb_game_server.g", tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.StringExact("6.00")),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_game_server.g", tfjsonpath.New("title"), knownvalue.StringExact("beammp")),
					statecheck.ExpectKnownValue("vpsgb_game_server.g", tfjsonpath.New("region"), knownvalue.StringExact("lon1")),
				},
			},
			{Config: cfg + fmtS(gameConfig, "Renamed", cref), ExpectError: regexp.MustCompile(`name cannot be changed on an existing game server`)},
			{Config: cfg, ExpectError: regexp.MustCompile(`This game server cannot be destroyed this way`)},
			{Config: cfg + `removed {
  from = vpsgb_game_server.g
  lifecycle { destroy = false }
}
`},
		},
	})
	if creates != 1 {
		t.Fatalf("creates %d, want 1", creates)
	}
}

// TestPaidGameServerNameRule proves a name checkout would clean is refused in
// the config, before any request.
func TestPaidGameServerNameRule(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock("http://127.0.0.1:1", testToken) + fmtS(gameConfig, "Two  spaces", "g1"),
			ExpectError: regexp.MustCompile(`repeated spaces`),
		}},
	})
}
