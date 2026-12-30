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

func TestServerImagesDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":         tokenOK,
		"GET /server-images": captured(t, "open/server-images.json"),
	})
	ds := "data.vpsgb_server_images.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_images" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("images"), knownvalue.ListSizeExact(10)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("images").AtSliceIndex(5), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"code": knownvalue.StringExact("almalinux-9"), "name": knownvalue.StringExact("AlmaLinux 9"),
					"os_family": knownvalue.StringExact("almalinux"), "os_version": knownvalue.StringExact("9"),
					"architecture": knownvalue.StringExact("aarch64"), "orderable": knownvalue.Bool(false),
					"unavailable_reason":  knownvalue.StringExact("by_request"),
					"unavailable_message": knownvalue.StringExact("Available by request. We are not shipping this one until first-login access is confirmed."),
					"region_ids":          knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("lon1")}),
				})),
			},
		}},
	})
}

func TestAccCatalogueServerImages(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	ds := "data.vpsgb_server_images.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_server_images" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("images").AtSliceIndex(0).AtMapKey("code"), knownvalue.StringExact("ubuntu-26.04")),
			},
		}},
	})
}
