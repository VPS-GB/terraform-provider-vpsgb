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

// Canned in the API's shapes: every declared property present, null when there is nothing.
const (
	fxWebCreds = `{"data":{"web_site_id":"VPSGB-WEB-7K2M9QX4","sftp_host":null,"sftp_username":"u7k2m9qx4",` +
		`"sftp_password":"FtpPw-unit-only","database_name":"db_7k2m9qx4","database_username":"u7k2m9qx4_db","database_password":null}}`
	fxWebNotActive = `{"error":{"code":"wrong_state","message":"This website is not active, so it has no logins to give yet.",` +
		`"details":{"current_status":"pending","current_state":null},"request_id":"t"}}`
	fxMSCreds = `{"data":{"managed_service_id":"VPSGB-MS-KWDJH7NW","kind":"monitoring_ingest",` +
		`"endpoint":"https://ingest.example.com","username":"ms-kwdjh7nw","password":"IngestPw-unit-only"}}`
	fxMSNoCred = `{"error":{"code":"not_found","message":"This managed service has no credential to give.",` +
		`"details":{"reason":"no_credential"},"request_id":"t"}}`
	fxMSNotActive = `{"error":{"code":"wrong_state","message":"This managed service is not active, so its credential would not work.",` +
		`"details":{"current_status":"suspended","current_state":null},"request_id":"t"}}`
	fxForbidden = `{"error":{"code":"forbidden","message":"This token does not have the scope this needs.",` +
		`"details":{"required_scopes":["web:credentials"]},"request_id":"t"}}`
)

var regionsEmpty = jsonBody(200, `{"data":[],"meta":{"pagination":{"next_cursor":null,"total":0}}}`)

func credsConfig(url, block string) string {
	return providerBlock(url, testToken) + block + "\ndata \"vpsgb_regions\" \"all\" {}\n"
}

func TestWebSiteCredentialsEphemeral_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"GET /regions": regionsEmpty,
		"GET /web-sites/VPSGB-WEB-7K2M9QX4/credentials": jsonBody(200, fxWebCreds),
	})
	got := map[string]any{}
	d := func(k string) tfjsonpath.Path { return tfjsonpath.New("data").AtMapKey(k) }
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: credsConfig(srv.URL, `ephemeral "vpsgb_web_site_credentials" "blog" { web_site_id = "VPSGB-WEB-7K2M9QX4" }`) +
				echoOf("ephemeral.vpsgb_web_site_credentials.blog"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", d("web_site_id"), knownvalue.StringExact("VPSGB-WEB-7K2M9QX4")),
				statecheck.ExpectKnownValue("echo.test", d("sftp_host"), knownvalue.Null()),
				statecheck.ExpectKnownValue("echo.test", d("sftp_username"), knownvalue.StringExact("u7k2m9qx4")),
				statecheck.ExpectKnownValue("echo.test", d("sftp_password"), knownvalue.StringExact("FtpPw-unit-only")),
				statecheck.ExpectKnownValue("echo.test", d("database_name"), knownvalue.StringExact("db_7k2m9qx4")),
				statecheck.ExpectKnownValue("echo.test", d("database_username"), knownvalue.StringExact("u7k2m9qx4_db")),
				statecheck.ExpectKnownValue("echo.test", d("database_password"), knownvalue.Null()),
				captureEcho{got},
				secretOnlyInEcho{got, "sftp_password"},
			},
		}},
	})
}

func TestWebSiteCredentialsEphemeral_refused(t *testing.T) {
	for name, c := range map[string]struct {
		id, want string
		h        http.HandlerFunc
	}{
		"not active": {"VPSGB-WEB-7K2M9QX4", `not active`, jsonBody(409, fxWebNotActive)},
		"no scope":   {"VPSGB-WEB-7K2M9QX4", `does not have the scope`, jsonBody(403, fxForbidden)},
		"bad id":     {"web-7k2m9qx4", `a website id such as`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			routes := map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /regions": regionsEmpty}
			if c.h != nil {
				routes["GET /web-sites/"+c.id+"/credentials"] = c.h
			}
			srv := fakeAPI(t, routes)
			resource.UnitTest(t, resource.TestCase{
				TerraformVersionChecks:   ephemeralTF,
				ProtoV6ProviderFactories: echoFactories,
				Steps: []resource.TestStep{{
					Config: credsConfig(srv.URL, `ephemeral "vpsgb_web_site_credentials" "blog" { web_site_id = "`+c.id+`" }`) +
						echoOf("ephemeral.vpsgb_web_site_credentials.blog"),
					ExpectError: regexp.MustCompile(c.want),
				}},
			})
		})
	}
}

func TestManagedServiceCredentialsEphemeral_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":   tokenOK,
		"GET /regions": regionsEmpty,
		"GET /managed-services/VPSGB-MS-KWDJH7NW/credentials": jsonBody(200, fxMSCreds),
	})
	got := map[string]any{}
	d := func(k string) tfjsonpath.Path { return tfjsonpath.New("data").AtMapKey(k) }
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: credsConfig(srv.URL, `ephemeral "vpsgb_managed_service_credentials" "mon" { managed_service_id = "VPSGB-MS-KWDJH7NW" }`) +
				echoOf("ephemeral.vpsgb_managed_service_credentials.mon"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", d("managed_service_id"), knownvalue.StringExact("VPSGB-MS-KWDJH7NW")),
				statecheck.ExpectKnownValue("echo.test", d("kind"), knownvalue.StringExact("monitoring_ingest")),
				statecheck.ExpectKnownValue("echo.test", d("endpoint"), knownvalue.StringExact("https://ingest.example.com")),
				statecheck.ExpectKnownValue("echo.test", d("username"), knownvalue.StringExact("ms-kwdjh7nw")),
				statecheck.ExpectKnownValue("echo.test", d("password"), knownvalue.StringExact("IngestPw-unit-only")),
				captureEcho{got},
				secretOnlyInEcho{got, "password"},
			},
		}},
	})
}

func TestManagedServiceCredentialsEphemeral_refused(t *testing.T) {
	for name, c := range map[string]struct {
		want string
		h    http.HandlerFunc
	}{
		"no credential": {`has no credential to give`, jsonBody(404, fxMSNoCred)},
		"not active":    {`not active`, jsonBody(409, fxMSNotActive)},
		"not found":     {`no such managed service`, notFound("managed service")},
	} {
		t.Run(name, func(t *testing.T) {
			srv := fakeAPI(t, map[string]http.HandlerFunc{
				"GET /token": tokenOK, "GET /regions": regionsEmpty,
				"GET /managed-services/VPSGB-MS-KWDJH7NW/credentials": c.h,
			})
			resource.UnitTest(t, resource.TestCase{
				TerraformVersionChecks:   ephemeralTF,
				ProtoV6ProviderFactories: echoFactories,
				Steps: []resource.TestStep{{
					Config: credsConfig(srv.URL, `ephemeral "vpsgb_managed_service_credentials" "mon" { managed_service_id = "VPSGB-MS-KWDJH7NW" }`) +
						echoOf("ephemeral.vpsgb_managed_service_credentials.mon"),
					ExpectError: regexp.MustCompile(c.want),
				}},
			})
		})
	}
}

// TestAccWebSiteCredentials reads VPSGB_ACC_WEB_SITE_ID (an active website of
// the token's account; the token needs web:credentials).
func TestAccWebSiteCredentials(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	id := os.Getenv("VPSGB_ACC_WEB_SITE_ID")
	if id == "" {
		t.Skip("VPSGB_ACC_WEB_SITE_ID not set (an active website of the token's account)")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: `ephemeral "vpsgb_web_site_credentials" "acc" { web_site_id = "` + id + `" }
data "vpsgb_regions" "all" {}
` + echoOf("ephemeral.vpsgb_web_site_credentials.acc"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("web_site_id"), knownvalue.StringExact(id)),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data"), knownvalue.MapSizeExact(7)),
			},
		}},
	})
}

// TestAccManagedServiceCredentials reads VPSGB_ACC_MANAGED_SERVICE_ID (an
// active monitoring service; the token needs managed_services:read and
// managed_services:credentials).
func TestAccManagedServiceCredentials(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	id := os.Getenv("VPSGB_ACC_MANAGED_SERVICE_ID")
	if id == "" {
		t.Skip("VPSGB_ACC_MANAGED_SERVICE_ID not set (an active monitoring managed service of the token's account)")
	}
	got := map[string]any{}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: `ephemeral "vpsgb_managed_service_credentials" "acc" { managed_service_id = "` + id + `" }
data "vpsgb_regions" "all" {}
` + echoOf("ephemeral.vpsgb_managed_service_credentials.acc"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("managed_service_id"), knownvalue.StringExact(id)),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("kind"), knownvalue.StringExact("monitoring_ingest")),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("username"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("password"), knownvalue.NotNull()),
				captureEcho{got},
				secretOnlyInEcho{got, "password"},
			},
		}},
	})
}
