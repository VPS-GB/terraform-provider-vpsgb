package provider

import (
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Every page is read (one item per page here), in the API's order, with state
// and health null: the list never reads the backend.
func TestLoadBalancersDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":          tokenOK,
		"GET /load-balancers": pagedList(t, "load_balancers_list"),
	})
	ds := "data.vpsgb_load_balancers.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancers" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers").AtSliceIndex(0).AtMapKey("id"), knownvalue.StringExact(fxLBUnpaid)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers").AtSliceIndex(0).AtMapKey("status"), knownvalue.StringExact("awaiting_customer")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers").AtSliceIndex(1).AtMapKey("id"), knownvalue.StringExact(fxLB)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers").AtSliceIndex(1).AtMapKey("state"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers").AtSliceIndex(1).AtMapKey("health"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("load_balancers").AtSliceIndex(1).AtMapKey("addresses").AtSliceIndex(0).AtMapKey("address"),
					knownvalue.StringExact("10.128.1.4")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("name"), knownvalue.Null()),
			},
		}},
	})
}

// Filters become the API's query parameters: name, status, group, and one
// tag=key:value per tag.
func TestLoadBalancersDataSource_filters(t *testing.T) {
	var got map[string][]string
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /load-balancers": func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query()
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"data":[` + string(lbosFixtureItem(t, "load_balancers_list", 1)) + `],"meta":{"pagination":{"next_cursor":null,"total":1}}}`))
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `
data "vpsgb_load_balancers" "web" {
  status = "active"
  group  = "web"
  tags   = { env = "prod" }
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_load_balancers.web", tfjsonpath.New("load_balancers").AtSliceIndex(0).AtMapKey("id"),
					knownvalue.StringExact(fxLB)),
			},
		}},
	})
	want := map[string]string{"status": "active", "group": "web", "tag": "env:prod", "limit": "100"}
	for k, v := range want {
		if len(got[k]) != 1 || got[k][0] != v {
			t.Errorf("query %s = %v, want [%s]", k, got[k], v)
		}
	}
	if _, ok := got["name"]; ok {
		t.Errorf("an unset filter was sent: name=%v", got["name"])
	}
}

func TestLoadBalancersDataSource_noToken(t *testing.T) {
	t.Setenv("VPSGB_TOKEN", "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `provider "vpsgb" { endpoint = "http://127.0.0.1:1/api/v1" }` + "\n" + `data "vpsgb_load_balancers" "all" {}`,
			ExpectError: regexp.MustCompile(`A VPS GB token is required`),
		}},
	})
}

func TestAccLoadBalancersDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_load_balancers" "all" {}
data "vpsgb_load_balancers" "unpaid" { status = "awaiting_customer" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_load_balancers.all", tfjsonpath.New("load_balancers"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancers.all", tfjsonpath.New("load_balancers").AtSliceIndex(1).AtMapKey("state"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancers.unpaid", tfjsonpath.New("load_balancers"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancers.unpaid", tfjsonpath.New("load_balancers").AtSliceIndex(0).AtMapKey("required_action").AtMapKey("type"),
					knownvalue.StringExact("payment")),
			},
		}},
	})
}
