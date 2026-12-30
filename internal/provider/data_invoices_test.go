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

func TestInvoicesDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /billing/invoices": fixture(t, "invoices.json")})
	lb := tfjsonpath.New("invoices").AtSliceIndex(5)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_invoices" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_invoices.all", tfjsonpath.New("invoices"), knownvalue.ListSizeExact(7)),
				statecheck.ExpectKnownValue("data.vpsgb_invoices.all", lb.AtMapKey("id"), knownvalue.StringExact("rt5T9k2Z8t")),
				// The branded load-balancer invoice, attributed from the order side.
				statecheck.ExpectKnownValue("data.vpsgb_invoices.all", lb.AtMapKey("resource_id"), knownvalue.StringExact("VPSGB-LBR-42UZNQWE")),
				statecheck.ExpectKnownValue("data.vpsgb_invoices.all", lb.AtMapKey("balance").AtMapKey("amount"), knownvalue.StringExact("0.00")),
				statecheck.ExpectKnownValue("data.vpsgb_invoices.all", tfjsonpath.New("invoices").AtSliceIndex(1).AtMapKey("lines").AtSliceIndex(0).AtMapKey("quantity"),
					knownvalue.Float64Exact(5)),
				statecheck.ExpectKnownValue("data.vpsgb_invoices.all", tfjsonpath.New("invoices").AtSliceIndex(6).AtMapKey("status"), knownvalue.StringExact("issued")),
			},
		}},
	})
}

func TestInvoicesDataSource_unitFilters(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /billing/invoices": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("status") != "paid" || r.URL.Query().Get("resource_id") != "VPSGB-LBR-42UZNQWE" {
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			}
			jsonBody(200, `{"data":[],"meta":{"pagination":{"next_cursor":null,"total":0}}}`)(w, r)
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_invoices" "lb" {
  status      = "paid"
  resource_id = "VPSGB-LBR-42UZNQWE"
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_invoices.lb", tfjsonpath.New("invoices"), knownvalue.ListSizeExact(0)),
			},
		}},
	})
}

func TestInvoiceDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /billing/invoices/rt5T9k2Z8t": fixture(t, "invoice_lb.json")})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_invoice" "one" { id = "rt5T9k2Z8t" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_invoice.one", tfjsonpath.New("number"), knownvalue.StringExact("0001")),
				statecheck.ExpectKnownValue("data.vpsgb_invoice.one", tfjsonpath.New("issued_on"), knownvalue.StringExact("2026-10-16")),
				statecheck.ExpectKnownValue("data.vpsgb_invoice.one", tfjsonpath.New("total"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"amount": knownvalue.StringExact("6.00"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.Null()})),
				statecheck.ExpectKnownValue("data.vpsgb_invoice.one", tfjsonpath.New("lines").AtSliceIndex(0).AtMapKey("description"),
					knownvalue.StringExact("Standard load balancer")),
			},
		}},
	})
}

func TestAccInvoicesDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "vpsgb_invoices" "paid" { status = "paid" }
data "vpsgb_invoice" "first" { id = data.vpsgb_invoices.paid.invoices[0].id }
`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_invoice.first", tfjsonpath.New("status"), knownvalue.StringExact("paid")),
				statecheck.ExpectKnownValue("data.vpsgb_invoice.first", tfjsonpath.New("balance").AtMapKey("amount"), knownvalue.StringExact("0.00")),
			},
		}},
	})
}
