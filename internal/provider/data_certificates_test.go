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

func TestCertificatesDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /certificates": capturedWebcerts(t, "certificates")})
	ds := "data.vpsgb_certificates.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_certificates" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("certificates"), knownvalue.ListSizeExact(4)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("certificates").AtSliceIndex(3).AtMapKey("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("certificates").AtSliceIndex(1).AtMapKey("status_reason"), knownvalue.StringExact("payment")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.Null()),
			},
		}},
	})
}

func TestAccCertificatesDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_certificates" "all" {}
data "vpsgb_certificates" "live" { status = "active" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_certificates.all", tfjsonpath.New("certificates"), knownvalue.ListSizeExact(4)),
				statecheck.ExpectKnownValue("data.vpsgb_certificates.live", tfjsonpath.New("certificates"), knownvalue.ListSizeExact(1)),
			},
		}},
	})
}
