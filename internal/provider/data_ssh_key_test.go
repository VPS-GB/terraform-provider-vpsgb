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

func TestSSHKeyDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		// The name has a space: it must arrive percent-encoded as %20.
		"GET /ssh-keys/work key": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.EscapedPath() != "/api/v1/ssh-keys/work%20key" {
				t.Errorf("name not escaped: %s", r.URL.EscapedPath())
			}
			capturedServers(t, "ssh-key")(w, r)
		},
	})
	ds := "data.vpsgb_ssh_key.work"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `data "vpsgb_ssh_key" "work" { name = "work key" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.StringExact("work key")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("type"), knownvalue.StringExact("ssh-ed25519")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("fingerprint"), knownvalue.StringExact("SHA256:Cn/wiyeKTMDtBrm0IEPpAqQ/cJIrw6Dalwu9npCtQko")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("public_key"), knownvalue.StringRegexp(regexp.MustCompile(`^ssh-ed25519 AAAA\S+ work key$`))),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("created_at"), knownvalue.StringExact("2026-10-16T08:46:17Z")),
			},
		}},
	})
}

func TestAccServersSSHKeyDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_ssh_key" "work" { name = "work key" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_ssh_key.work", tfjsonpath.New("created_at"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue("data.vpsgb_ssh_key.work", tfjsonpath.New("fingerprint"), knownvalue.StringRegexp(regexp.MustCompile(`^SHA256:`))),
			},
		}, {
			Config:      `data "vpsgb_ssh_key" "none" { name = "no such key" }`,
			ExpectError: regexp.MustCompile(`not_found`),
		}},
	})
}
