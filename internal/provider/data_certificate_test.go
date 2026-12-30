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

func TestCertificateDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                           tokenOK,
		"GET /certificates/VPSGB-SSL-YGVCDMBG": capturedWebcerts(t, "certificate-issued"),
		"GET /certificates/VPSGB-SSL-TBTATTPV": capturedWebcerts(t, "certificate-http"),
		"GET /certificates/VPSGB-SSL-BDA6QZ33": capturedWebcerts(t, "certificate-ov"),
	})
	issued, http1, ov := "data.vpsgb_certificate.issued", "data.vpsgb_certificate.http", "data.vpsgb_certificate.ov"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `
data "vpsgb_certificate" "issued" { id = "VPSGB-SSL-YGVCDMBG" }
data "vpsgb_certificate" "http"   { id = "VPSGB-SSL-TBTATTPV" }
data "vpsgb_certificate" "ov"     { id = "VPSGB-SSL-BDA6QZ33" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("product"), knownvalue.StringExact("positivessl")),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("validation_method"), knownvalue.StringExact("dns_cname")),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("validation").AtMapKey("dns").AtMapKey("type"), knownvalue.StringExact("CNAME")),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("validation").AtMapKey("http_file"), knownvalue.Null()),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("certificate_pem"), knownvalue.StringRegexp(regexp.MustCompile(`\A-----BEGIN CERTIFICATE-----\n`))),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("chain_pem"), knownvalue.StringRegexp(regexp.MustCompile(`-----END CERTIFICATE-----\n\z`))),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("not_after"), knownvalue.StringExact("2027-11-17T10:49:12Z")),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.Null()),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("cancellation").AtMapKey("notice_days"), knownvalue.Null()),
				statecheck.ExpectKnownValue(issued, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{})),
				statecheck.ExpectKnownValue(http1, tfjsonpath.New("status_reason"), knownvalue.StringExact("domain_validation")),
				statecheck.ExpectKnownValue(http1, tfjsonpath.New("required_action").AtMapKey("type"), knownvalue.StringExact("domain_validation")),
				statecheck.ExpectKnownValue(http1, tfjsonpath.New("validation").AtMapKey("http_file").AtMapKey("path"), knownvalue.StringRegexp(regexp.MustCompile(`\A/\.well-known/pki-validation/`))),
				statecheck.ExpectKnownValue(http1, tfjsonpath.New("certificate_pem"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ov, tfjsonpath.New("organization").AtMapKey("name"), knownvalue.StringExact("Alice Fakekit Ltd")),
				statecheck.ExpectKnownValue(ov, tfjsonpath.New("payment").AtMapKey("status"), knownvalue.StringExact("due")),
				statecheck.ExpectKnownValue(ov, tfjsonpath.New("validation"), knownvalue.Null()),
			},
		}},
	})
}

func TestAccCertificateDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	id := accEnv(t, "VPSGB_ACC_CERTIFICATE")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_certificate" "c" { id = "` + id + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_certificate.c", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue("data.vpsgb_certificate.c", tfjsonpath.New("common_name"), knownvalue.StringExact("dns.alice.example")),
				statecheck.ExpectKnownValue("data.vpsgb_certificate.c", tfjsonpath.New("certificate_pem"), knownvalue.StringRegexp(regexp.MustCompile(`BEGIN CERTIFICATE`))),
			},
		}},
	})
}
