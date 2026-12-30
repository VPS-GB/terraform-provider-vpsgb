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

func TestWebSiteDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                                   tokenOK,
		"GET /web-sites/VPSGB-WEB-GE9QT2TF":            capturedWebcerts(t, "web-site-git"),
		"GET /web-sites/VPSGB-WEB-GE9QT2TF/git-deploy": capturedWebcerts(t, "web-site-git-deploy"),
		"GET /web-sites/VPSGB-WEB-9A5PDMGB":            capturedWebcerts(t, "web-site"),
		"GET /web-sites/VPSGB-WEB-9A5PDMGB/git-deploy": capturedStatus(t, 404, "web-site-git-deploy-404"),
	})
	ds := "data.vpsgb_web_site.git"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `
data "vpsgb_web_site" "git"   { id = "VPSGB-WEB-GE9QT2TF" }
data "vpsgb_web_site" "plain" { id = "VPSGB-WEB-9A5PDMGB" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("domain"), knownvalue.StringExact("alice-git.example")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status_reason"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("php_version"), knownvalue.StringExact("8.4")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("php_enabled"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("options").AtMapKey("storage"), knownvalue.StringExact("25gb")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("storage_gb"), knownvalue.Int64Exact(25)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("sftp").AtMapKey("host"), knownvalue.StringExact("sftp.hosting.example")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("database").AtMapKey("host"), knownvalue.StringExact("localhost")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"amount": knownvalue.StringExact("2.99"), "currency": knownvalue.StringExact("GBP"), "period": knownvalue.StringExact("month")})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("due_now").AtMapKey("period"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("payment").AtMapKey("status"), knownvalue.StringExact("paid")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("cancellation").AtMapKey("notice_days"), knownvalue.Int64Exact(7)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("group"), knownvalue.StringExact("production")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("tags"), knownvalue.MapExact(map[string]knownvalue.Check{"env": knownvalue.StringExact("it")})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("git_deploy").AtMapKey("deploy_status"), knownvalue.StringExact("ok")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("git_deploy").AtMapKey("repository_url"), knownvalue.StringExact("https://github.com/alice-fakekit/site")),
				statecheck.ExpectKnownValue("data.vpsgb_web_site.plain", tfjsonpath.New("git_deploy"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.vpsgb_web_site.plain", tfjsonpath.New("php_enabled"), knownvalue.Bool(true)),
			},
		}},
	})
}

func TestWebSiteDataSource_notFound(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                        tokenOK,
		"GET /web-sites/VPSGB-WEB-ZZZZZZZZ": jsonBody(404, `{"error":{"code":"not_found","message":"There is no website with that id on this account.","details":null,"request_id":"r"}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_web_site" "x" { id = "VPSGB-WEB-ZZZZZZZZ" }`,
			ExpectError: regexp.MustCompile(`no website with that id`),
		}},
	})
}

func TestAccWebSiteDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	id := accEnv(t, "VPSGB_ACC_WEB_SITE")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_web_site" "s" { id = "` + id + `" }`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_web_site.s", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue("data.vpsgb_web_site.s", tfjsonpath.New("state"), knownvalue.StringExact("running")),
				statecheck.ExpectKnownValue("data.vpsgb_web_site.s", tfjsonpath.New("php_enabled"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue("data.vpsgb_web_site.s", tfjsonpath.New("git_deploy").AtMapKey("deploy_status"), knownvalue.StringExact("ok")),
			},
		}},
	})
}
