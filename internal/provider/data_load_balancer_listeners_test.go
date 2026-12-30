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

// The captured balancer: http:80 health-checked with alice's server behind it,
// and tcp:443 with nothing behind it (it has no
// pool) -- which the API reports as unhealthy.
func TestLoadBalancerListenersDataSource_unit(t *testing.T) {
	base := "/load-balancers/" + fxLB + "/listeners"
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":  tokenOK,
		"GET " + base: jsonBody(200, lbosFixture(t, "load_balancer_listeners")),
		"GET " + base + "/" + fxListener80 + "/targets": jsonBody(200, lbosFixture(t, "load_balancer_targets")),
		"GET " + base + "/" + fxListener44 + "/targets": jsonBody(200, lbosFixture(t, "load_balancer_targets_empty")),
	})
	ds := "data.vpsgb_load_balancer_listeners.front"
	l := func(i int, k string) tfjsonpath.Path { return tfjsonpath.New("listeners").AtSliceIndex(i).AtMapKey(k) }
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancer_listeners" "front" { load_balancer_id = "` + fxLB + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("listeners"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue(ds, l(0, "id"), knownvalue.StringExact(fxListener80)),
				statecheck.ExpectKnownValue(ds, l(0, "key"), knownvalue.StringExact("http:80")),
				statecheck.ExpectKnownValue(ds, l(0, "protocol"), knownvalue.StringExact("http")),
				statecheck.ExpectKnownValue(ds, l(0, "port"), knownvalue.Int64Exact(80)),
				statecheck.ExpectKnownValue(ds, l(0, "algorithm"), knownvalue.StringExact("least_connections")),
				statecheck.ExpectKnownValue(ds, l(0, "health_check"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(ds, l(0, "health_check_type"), knownvalue.StringExact("http")),
				statecheck.ExpectKnownValue(ds, l(0, "health_check_interval_seconds"), knownvalue.Int64Exact(5)),
				statecheck.ExpectKnownValue(ds, l(0, "health_check_http_path"), knownvalue.StringExact("/")),
				statecheck.ExpectKnownValue(ds, l(0, "health"), knownvalue.StringExact("healthy")),
				statecheck.ExpectKnownValue(ds, l(0, "targets"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectExact(map[string]knownvalue.Check{
						"id": knownvalue.StringExact("6d240402-b51c-4336-815a-db5447074224"), "key": knownvalue.StringExact("10.128.1.3:8080"),
						"listener_id": knownvalue.StringExact(fxListener80), "server_id": knownvalue.StringExact(fxServer),
						"address": knownvalue.StringExact("10.128.1.3"), "port": knownvalue.Int64Exact(8080),
						"state": knownvalue.StringExact("ready"), "health": knownvalue.StringExact("healthy"),
					}),
				})),
				statecheck.ExpectKnownValue(ds, l(1, "key"), knownvalue.StringExact("tcp:443")),
				statecheck.ExpectKnownValue(ds, l(1, "algorithm"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, l(1, "health_check"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(ds, l(1, "health_check_type"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, l(1, "health"), knownvalue.StringExact("unhealthy")),
				statecheck.ExpectKnownValue(ds, l(1, "targets"), knownvalue.ListExact([]knownvalue.Check{})),
			},
		}},
	})
}

// Another customer's load balancer is the API's 404 (the same answer as a
// missing one): an error, never an empty list that looks true.
func TestLoadBalancerListenersDataSource_notYours(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /load-balancers/VPSGB-LBR-NOTMINE01/listeners": notFound("load balancer"),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancer_listeners" "x" { load_balancer_id = "VPSGB-LBR-NOTMINE01" }`,
			ExpectError: regexp.MustCompile(`(?s)Could not list the listeners.*not_found`),
		}},
	})
}

func TestAccLoadBalancerListenersDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_load_balancers" "active" { status = "active" }
data "vpsgb_load_balancer_listeners" "one" { load_balancer_id = data.vpsgb_load_balancers.active.load_balancers[0].id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer_listeners.one", tfjsonpath.New("listeners").AtSliceIndex(0).AtMapKey("key"),
					knownvalue.StringExact("http:80")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer_listeners.one", tfjsonpath.New("listeners").AtSliceIndex(0).AtMapKey("targets").AtSliceIndex(0).AtMapKey("server_id"),
					knownvalue.StringRegexp(regexp.MustCompile(`^(VPSGB-)?VPS-`))),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer_listeners.one", tfjsonpath.New("listeners").AtSliceIndex(1).AtMapKey("health"),
					knownvalue.StringExact("unhealthy")),
			},
		}},
	})
}
