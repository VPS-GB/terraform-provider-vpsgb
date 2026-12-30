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

func TestServerImageDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":         tokenOK,
		"GET /server-images": captured(t, "open/server-images.json"),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_image" "u" {
  os_family  = "ubuntu"
  os_version = "24.04"
}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.vpsgb_server_image.u", tfjsonpath.New("code"), knownvalue.StringExact("ubuntu-24.04")),
					statecheck.ExpectKnownValue("data.vpsgb_server_image.u", tfjsonpath.New("architecture"), knownvalue.StringExact("aarch64")),
					statecheck.ExpectKnownValue("data.vpsgb_server_image.u", tfjsonpath.New("orderable"), knownvalue.Bool(true)),
				},
			},
			{
				Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_server_image" "u" { os_family = "ubuntu" }`,
				ExpectError: regexp.MustCompile(`2 server images match os_family = "ubuntu": ubuntu-26.04, ubuntu-24.04`),
			},
			{
				Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_image" "r" {
  os_family      = "rocky"
  orderable_only = true
}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.vpsgb_server_image.r", tfjsonpath.New("code"), knownvalue.StringExact("rocky-9")),
				},
			},
			{
				Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_server_image" "w" { os_family = "windows" }`,
				ExpectError: regexp.MustCompile(`no server image matches os_family = "windows"`),
			},
		},
	})
}

func TestAccCatalogueServerImage(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_server_image" "u" {
  os_family  = "ubuntu"
  os_version = "24.04"
}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_server_image.u", tfjsonpath.New("code"), knownvalue.StringExact("ubuntu-24.04")),
			},
		}},
	})
}
