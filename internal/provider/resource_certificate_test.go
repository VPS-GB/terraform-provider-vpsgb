package provider

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// vpsgb_certificate against fakeAPI, with captured answers (testdata/paid2/;
// helpers in resource_managed_service_test.go).

const certConfig = `
resource "vpsgb_certificate" "c" {
  product           = "ssl-gb-lite-dv"
  common_name       = %q
  csr               = "-----BEGIN CERTIFICATE REQUEST-----\nMIIfake\n-----END CERTIFICATE REQUEST-----\n"
  validation_method = %q
  %s
  client_reference  = %q
  tags              = { env = "it" }
  group             = "it-group"
}
`

const certRemoved = `
removed {
  from = vpsgb_certificate.c
  lifecycle { destroy = false }
}
`

// TestPaidCertificateOneOffImmutableDestroy proves the one-off price: the
// plan shows due_now and NO recurring price; the create accepts it with
// recurring and period null; a fixed input is a plan-time error; a destroy
// plan is refused.
func TestPaidCertificateOneOffImmutableDestroy(t *testing.T) {
	create := paid2Fixture(t, "create-certificate")
	d := fixtureData(t, create)
	id, cref, cn := d["id"].(string), d["client_reference"].(string), d["common_name"].(string)
	var creates int
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"POST /quotes": func(w http.ResponseWriter, r *http.Request) {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["type"] != "certificate" || b["plan"] != "ssl-gb-lite-dv" {
				t.Errorf("quote body: %v", b)
			}
			_, _ = w.Write([]byte(paid2Fixture(t, "quote-certificate")))
		},
		"POST /certificates": func(w http.ResponseWriter, r *http.Request) {
			creates++
			raw := map[string]json.RawMessage{}
			_ = json.NewDecoder(r.Body).Decode(&raw)
			var acc map[string]any
			_ = json.Unmarshal(raw["accept"], &acc)
			if v, ok := acc["recurring"]; !ok || v != nil || acc["period"] != nil || acc["due_now"] != "19.99" {
				t.Errorf("accept for a one-off must carry recurring and period null: %s", raw["accept"])
			}
			if string(raw["product"]) != `"ssl-gb-lite-dv"` || string(raw["common_name"]) != `"`+cn+`"` || string(raw["validation_method"]) != `"dns_cname"` {
				t.Errorf("create body: %v", raw)
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(create))
		},
		"GET /certificates/" + id: jsonBody(200, create),
	})
	cfg := providerBlock(srv.URL, testToken)
	addr := "vpsgb_certificate.c"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg + fmtS(certConfig, cn, "dns_cname", "", cref),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("due_now"), knownvalue.StringExact("19.99")),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.Null()),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("period"), knownvalue.Null()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.StringExact(id)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("product"), knownvalue.StringExact("ssl-gb-lite-dv")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("additional_names"), knownvalue.ListExact([]knownvalue.Check{})),
				},
			},
			{
				// A refresh and a plan with nothing changed: no diff (no read-back drift).
				Config:           cfg + fmtS(certConfig, cn, "dns_cname", "", cref),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config:      cfg + fmtS(certConfig, "other."+cn, "dns_cname", "", cref),
				ExpectError: regexp.MustCompile(`common_name cannot be changed on an existing certificate`),
			},
			{Config: cfg, ExpectError: regexp.MustCompile(`This certificate cannot be destroyed this way`)},
			{Config: cfg + certRemoved},
		},
	})
	if creates != 1 {
		t.Fatalf("creates %d, want 1", creates)
	}
}

// TestPaidCertificateApproverChange proves the one in-place change a
// certificate has: where the approval email goes, by PATCH, without touching
// anything billed.
func TestPaidCertificateApproverChange(t *testing.T) {
	patched := paid2Fixture(t, "patch-certificate")
	d := fixtureData(t, patched)
	id, cn, newApprover := d["id"].(string), d["common_name"].(string), d["approver_email"].(string)
	cref, _ := d["client_reference"].(string)
	if cref == "" { // a capture of an order created without one
		cref = "it-certificate-mail"
		patched = strings.Replace(patched, `"client_reference":null`, `"client_reference":"`+cref+`"`, 1)
	}
	// The configuration's tags and group, as an order created with them reads.
	patched = strings.Replace(strings.Replace(patched, `"group":null`, `"group":"it-group"`, 1), `"tags":{}`, `"tags":{"env":"it"}`, 1)
	patched = strings.Replace(patched, `"tags":[]`, `"tags":{"env":"it"}`, 1)
	original := "admin@" + cn
	created := strings.ReplaceAll(patched, `"`+newApprover+`"`, `"`+original+`"`)
	get := &switchable{body: created}
	var patches int
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":              tokenOK,
		"POST /quotes":            jsonBody(200, paid2Fixture(t, "quote-certificate")),
		"POST /certificates":      jsonBody(201, created),
		"GET /certificates/" + id: get.handler(),
		"PATCH /certificates/" + id: func(w http.ResponseWriter, r *http.Request) {
			patches++
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["approver_email"] != newApprover || len(b) != 1 {
				t.Errorf("PATCH body: %v", b)
			}
			get.set(patched)
			_, _ = w.Write([]byte(patched))
		},
	})
	cfg := providerBlock(srv.URL, testToken)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg + fmtS(certConfig, cn, "email", `approver_email = "`+original+`"`, cref)},
			{
				Config: cfg + fmtS(certConfig, cn, "email", `approver_email = "`+newApprover+`"`, cref),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("vpsgb_certificate.c", plancheck.ResourceActionUpdate),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_certificate.c", tfjsonpath.New("approver_email"), knownvalue.StringExact(newApprover)),
				},
			},
			{Config: cfg + certRemoved},
		},
	})
	if patches != 1 {
		t.Fatalf("PATCHes %d, want 1", patches)
	}
}

// TestPaidCertificateApproverWithoutEmail proves the config rule is checked
// before anything is asked: approver_email only with email validation.
func TestPaidCertificateApproverWithoutEmail(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock("http://127.0.0.1:1", testToken) + fmtS(certConfig, "x.example.com", "dns_cname", `approver_email = "admin@example.com"`, "c1"),
			ExpectError: regexp.MustCompile(`approver_email goes with email validation`),
		}},
	})
}
