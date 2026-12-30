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

func TestCertificateApproversDataSource_unit(t *testing.T) {
	approvers := capturedWebcerts(t, "certificate-approvers")
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /certificate-approvers": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("domain") != "shop.alice.example" || r.URL.Query().Get("product") != "positivessl" {
				jsonBody(422, `{"error":{"code":"validation_failed","message":"Some query parameters are not valid.","details":{"fields":[{"location":"query","pointer":"/domain","code":"format","message":"must be written as shop.alice.example"}],"canonical":{"domain":"shop.alice.example"}},"request_id":"r"}}`)(w, r)
				return
			}
			approvers(w, r)
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL, testToken) + `data "vpsgb_certificate_approvers" "a" {
  product = "positivessl"
  domain  = "shop.alice.example"
}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.vpsgb_certificate_approvers.a", tfjsonpath.New("base_domain"), knownvalue.StringExact("alice.example")),
					statecheck.ExpectKnownValue("data.vpsgb_certificate_approvers.a", tfjsonpath.New("source"), knownvalue.StringExact("authoritative")),
					statecheck.ExpectKnownValue("data.vpsgb_certificate_approvers.a", tfjsonpath.New("approvers").AtSliceIndex(0), knownvalue.StringExact("admin@alice.example")),
				},
			},
			{
				// A field error lands on the attribute it names.
				Config: providerBlock(srv.URL, testToken) + `data "vpsgb_certificate_approvers" "a" {
  product = "positivessl"
  domain  = "Shop.Alice.Example"
}`,
				ExpectError: regexp.MustCompile(`must be written as shop.alice.example`),
			},
		},
	})
}

func TestAccCertificateApproversDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			// The product's public code as GET /certificate-plans lists it today
			// (the slug of the customer-facing name), not the CA's own code.
			Config: `data "vpsgb_certificate_approvers" "a" {
  product = "ssl-gb-standard-dv"
  domain  = "shop.alice.example"
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_certificate_approvers.a", tfjsonpath.New("base_domain"), knownvalue.StringExact("alice.example")),
				statecheck.ExpectKnownValue("data.vpsgb_certificate_approvers.a", tfjsonpath.New("approvers"), knownvalue.ListSizeExact(5)),
			},
		}},
	})
}
