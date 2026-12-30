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

func TestLoadBalancerDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                  tokenOK,
		"GET /load-balancers/" + fxLB: jsonBody(200, lbosFixture(t, "load_balancer")),
	})
	ds := "data.vpsgb_load_balancer.front"
	at := func(p ...string) tfjsonpath.Path {
		path := tfjsonpath.New(p[0])
		for _, s := range p[1:] {
			path = path.AtMapKey(s)
		}
		return path
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancer" "front" { id = "` + fxLB + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, at("name"), knownvalue.StringExact("IT front door")),
				statecheck.ExpectKnownValue(ds, at("plan"), knownvalue.StringExact("lb-standard")),
				statecheck.ExpectKnownValue(ds, at("region"), knownvalue.StringExact("lon1")),
				statecheck.ExpectKnownValue(ds, at("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(ds, at("status_reason"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, at("required_action"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, at("state"), knownvalue.StringExact("ready")),
				statecheck.ExpectKnownValue(ds, at("health"), knownvalue.StringExact("healthy")),
				statecheck.ExpectKnownValue(ds, at("addresses"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectExact(map[string]knownvalue.Check{
						"address": knownvalue.StringExact("10.128.1.4"), "ip_version": knownvalue.Int64Exact(4),
						"scope": knownvalue.StringExact("private"),
					}),
				})),
				statecheck.ExpectKnownValue(ds, at("max_listeners"), knownvalue.Int64Exact(2)),
				statecheck.ExpectKnownValue(ds, at("max_targets_per_listener"), knownvalue.Int64Exact(5)),
				statecheck.ExpectKnownValue(ds, at("price"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"due_now": knownvalue.ObjectExact(map[string]knownvalue.Check{
						"amount": knownvalue.StringExact("6.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.Null(),
					}),
					"recurring": knownvalue.ObjectExact(map[string]knownvalue.Check{
						"amount": knownvalue.StringExact("6.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month"),
					}),
				})),
				statecheck.ExpectKnownValue(ds, at("payment"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"required": knownvalue.Bool(true), "status": knownvalue.StringExact("paid"), "method": knownvalue.StringExact("invoice"),
					"pay_url": knownvalue.Null(), "invoice_id": knownvalue.StringExact("PKk82YREZF"),
				})),
				statecheck.ExpectKnownValue(ds, at("cancellation"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"self_service": knownvalue.Bool(false), "notice_days": knownvalue.Int64Exact(7), "terms_url": knownvalue.Null(),
				})),
				statecheck.ExpectKnownValue(ds, at("group"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, at("tags"), knownvalue.MapExact(map[string]knownvalue.Check{})),
				statecheck.ExpectKnownValue(ds, at("created_at"), knownvalue.StringExact("2026-10-16T08:35:24Z")),
			},
		}},
	})
}

// Awaiting payment: the status block says what to do and where.
func TestLoadBalancerDataSource_awaitingPayment(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                        tokenOK,
		"GET /load-balancers/" + fxLBUnpaid: jsonBody(200, lbosFixture(t, "load_balancer_unpaid")),
	})
	ds := "data.vpsgb_load_balancer.unpaid"
	payURL := "https://www.vpsgb.co.uk/pay?product=load-balancer&ref=" + fxLBUnpaid
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancer" "unpaid" { id = "` + fxLBUnpaid + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.StringExact("awaiting_customer")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status_reason"), knownvalue.StringExact("payment")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("required_action").AtMapKey("type"), knownvalue.StringExact("payment")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("required_action").AtMapKey("url"), knownvalue.StringExact(payURL)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("payment").AtMapKey("status"), knownvalue.StringExact("due")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("payment").AtMapKey("pay_url"), knownvalue.StringExact(payURL)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("state"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("health"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("addresses"), knownvalue.ListExact([]knownvalue.Check{})),
			},
		}},
	})
}

// The backend down: the API still answers from the order, and so does the data source.
func TestLoadBalancerDataSource_backendDown(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                  tokenOK,
		"GET /load-balancers/" + fxLB: jsonBody(200, lbosFixture(t, "load_balancer_backend_down")),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancer" "front" { id = "` + fxLB + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.front", tfjsonpath.New("state"), knownvalue.StringExact("unknown")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.front", tfjsonpath.New("health"), knownvalue.StringExact("unknown")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.front", tfjsonpath.New("name"), knownvalue.StringExact("IT front door")),
			},
		}},
	})
}

func TestLoadBalancerDataSource_notFound(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /load-balancers/VPSGB-LBR-NOTMINE01": notFound("load balancer"),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, fxToken) + `data "vpsgb_load_balancer" "x" { id = "VPSGB-LBR-NOTMINE01" }`,
			ExpectError: regexp.MustCompile(`(?s)Could not read load balancer VPSGB-LBR-NOTMINE01.*not_found`),
		}},
	})
}

// Against a test instance of the API: the first active load balancer, by
// reference, ready and healthy behind alice's own server.
func TestAccLoadBalancerDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_load_balancers" "active" { status = "active" }
data "vpsgb_load_balancer" "one" { id = data.vpsgb_load_balancers.active.load_balancers[0].id }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^(VPSGB-)?LBR-`))),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("state"), knownvalue.StringExact("ready")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("health"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("addresses").AtSliceIndex(0).AtMapKey("scope"),
					knownvalue.StringExact("private")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("price").AtMapKey("recurring").AtMapKey("period"),
					knownvalue.StringExact("month")),
				statecheck.ExpectKnownValue("data.vpsgb_load_balancer.one", tfjsonpath.New("cancellation").AtMapKey("self_service"),
					knownvalue.Bool(false)),
			},
		}},
	})
}

func TestAccLoadBalancerDataSource_notYours(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ref := os.Getenv("VPSGB_ACC_OTHER_LB")
	if ref == "" {
		t.Skip("set VPSGB_ACC_OTHER_LB to another customer's load balancer reference")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `data "vpsgb_load_balancer" "theirs" { id = "` + ref + `" }`,
			ExpectError: regexp.MustCompile(`not_found`),
		}},
	})
}
