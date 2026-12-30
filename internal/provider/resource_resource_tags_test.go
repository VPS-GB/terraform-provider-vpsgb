package provider

import (
	"net/http"
	"os"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// tagsFake is GET/PUT /resources/{id}/tags for one reference, starting from
// the captured PUT answer.
func tagsFake(t *testing.T) (map[string]http.HandlerFunc, *recorder, string) {
	start := capturedData(t, "tags-put")
	id := start["id"].(string)
	var mu sync.Mutex
	cur := map[string]any{"id": id, "group": start["group"], "tags": start["tags"]}
	rec := newRecorder()
	route := "/resources/" + id + "/tags"
	return map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET " + route: func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			writeData(w, 200, cur)
		},
		"PUT " + route: func(w http.ResponseWriter, r *http.Request) {
			b := rec.take("PUT", r)
			mu.Lock()
			defer mu.Unlock()
			cur = map[string]any{"id": id, "group": b["group"], "tags": b["tags"]}
			writeData(w, 200, cur)
		},
	}, rec, id
}

func TestResourceTagsResource_unit(t *testing.T) {
	routes, rec, id := tagsFake(t)
	srv := fakeAPI(t, routes)
	res := "vpsgb_resource_tags.web"
	cfg := func(body string) string {
		return providerBlock(srv.URL, testToken) + `resource "vpsgb_resource_tags" "web" {
  resource_id = "` + id + `"
` + body + `
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(`group = "web"
  tags = { env = "prod", team = "ops" }`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact(id)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("group"), knownvalue.StringExact("web")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{
						"env": knownvalue.StringExact("prod"), "team": knownvalue.StringExact("ops")})),
				},
			},
			{
				// Update in place: a tag changed, one removed, the group dropped.
				Config: cfg(`tags = { env = "staging" }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("group"), knownvalue.Null()),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{
						"env": knownvalue.StringExact("staging")})),
				},
			},
			{
				// Omitting tags means none: the plan says {} rather than "unknown".
				Config: cfg(``),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("tags"), knownvalue.MapSizeExact(0)),
				},
			},
			{ResourceName: res, ImportState: true, ImportStateId: id, ImportStateVerify: true},
		},
	})
	puts := rec.all("PUT")
	if len(puts) < 4 {
		t.Fatalf("want a PUT per create, two updates and the destroy, got %d", len(puts))
	}
	last := puts[len(puts)-1]
	if last["group"] != nil || len(last["tags"].(map[string]any)) != 0 {
		t.Errorf("destroy must PUT an empty group and map, sent %v", last)
	}
	if first := puts[0]; first["group"] != "web" {
		t.Errorf("create sent %v", first)
	}
}

func TestResourceTagsResource_refusedAtPlan(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	for _, c := range []struct{ body, want string }{
		{`tags = { Env = "x" }`, `write "env"`},
		{`tags = { env = " x" }`, `must not start or end with a space`},
		{`tags = { group = "x" }`, `set it with the group attribute`},
		{`group = ""`, `must not be empty`},
	} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_resource_tags" "x" {
  resource_id = "VPSGB-VPS-AAAA0001"
  ` + c.body + `
}`,
				ExpectError: regexp.MustCompile(regexp.QuoteMeta(c.want)),
			}},
		})
	}
}

// The API's own refusal, as captured, lands on the attribute it names.
func TestResourceTagsResource_apiRefusal(t *testing.T) {
	routes, _, id := tagsFake(t)
	routes["PUT /resources/"+id+"/tags"] = jsonBody(422, string(capturedWrite(t, "tags-422")))
	srv := fakeAPI(t, routes)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_resource_tags" "x" {
  resource_id = "` + id + `"
  tags = { env = "prod" }
}`,
			ExpectError: regexp.MustCompile(`tag keys are lower-case`),
		}},
	})
}

// TestAccWritesResourceTags runs against a test instance: alice's active object
// storage (found through the resources data source), tagged, changed,
// imported and cleared.
func TestAccWritesResourceTags(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	res := "vpsgb_resource_tags.acc"
	cfg := func(body string) string {
		// Not the fixture server (accChain): this replaces and, on destroy,
		// clears every tag, and the other tests and the API checks read the
		// servers' groups. Alice's object storage carries none they need.
		return `data "vpsgb_resources" "spare" {
  type   = "object_storage"
  status = "active"
}
resource "vpsgb_resource_tags" "acc" {
  resource_id = data.vpsgb_resources.spare.resources[0].id
` + body + `
}`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(`group = "tf-acc"
  tags = { env = "acc", owner = "terraform" }`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("group"), knownvalue.StringExact("tf-acc")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("tags"), knownvalue.MapSizeExact(2)),
				},
			},
			{
				Config: cfg(`tags = { env = "acc2" }`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("group"), knownvalue.Null()),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{
						"env": knownvalue.StringExact("acc2")})),
				},
			},
			{ResourceName: res, ImportState: true, ImportStateIdFunc: stateID(res), ImportStateVerify: true},
		},
	})
}
