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

func TestSSHKeysDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /ssh-keys": capturedServers(t, "ssh-keys")})
	ds := "data.vpsgb_ssh_keys.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_ssh_keys" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("ssh_keys").AtSliceIndex(0).AtMapKey("id"), knownvalue.StringExact("laptop")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("ssh_keys").AtSliceIndex(1).AtMapKey("name"), knownvalue.StringExact("work key")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("ssh_keys").AtSliceIndex(1).AtMapKey("fingerprint"), knownvalue.StringRegexp(regexp.MustCompile(`^SHA256:`))),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("ssh_keys").AtSliceIndex(0).AtMapKey("created_at"), knownvalue.Null()),
			},
		}},
	})
}

func TestAccServersSSHKeysDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_ssh_keys" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_ssh_keys.all", tfjsonpath.New("ssh_keys").AtSliceIndex(0).AtMapKey("id"), knownvalue.StringExact("laptop")),
			},
		}},
	})
}
