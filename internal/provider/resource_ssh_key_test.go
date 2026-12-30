package provider

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// sshKeyFake is the key store, answering in the captured shape: POST makes a
// key (409 key_exists, as captured, for a taken name), GET reads one, DELETE
// removes one.
func sshKeyFake(t *testing.T, preset map[string]string) (http.Handler, *recorder) {
	tmpl := capturedData(t, "ssh-key-create")
	conflict := string(capturedWrite(t, "ssh-key-409"))
	var mu sync.Mutex
	keys := map[string]string{}
	for k, v := range preset {
		keys[k] = v
	}
	rec := newRecorder()
	item := func(name string) map[string]any {
		out := map[string]any{}
		for k, v := range tmpl {
			out[k] = v
		}
		out["id"], out["name"], out["public_key"] = name, name, keys[name]
		return out
	}
	notFound := `{"error":{"code":"not_found","message":"There is no such SSH key.","details":null,"request_id":"t"}}`
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1")
		switch {
		case p == "/token":
			tokenOK(w, r)
		case r.Method == "POST" && p == "/ssh-keys":
			b := rec.take("POST", r)
			name := b["name"].(string)
			if _, ok := keys[name]; ok {
				jsonBody(409, conflict)(w, r)
				return
			}
			keys[name] = b["public_key"].(string)
			writeData(w, 201, item(name))
		case strings.HasPrefix(p, "/ssh-keys/"):
			name, _ := url.PathUnescape(strings.TrimPrefix(p, "/ssh-keys/"))
			if _, ok := keys[name]; !ok {
				jsonBody(404, notFound)(w, r)
				return
			}
			if r.Method == "DELETE" {
				rec.take("DELETE", r)
				delete(keys, name)
				w.WriteHeader(204)
				return
			}
			writeData(w, 200, item(name))
		default:
			t.Errorf("sshKeyFake: unexpected %s %s", r.Method, p)
			w.WriteHeader(404)
		}
	}), rec
}

func TestSSHKeyResource_unit(t *testing.T) {
	h, rec := sshKeyFake(t, nil)
	srv := newTestServer(t, h)
	key := capturedData(t, "ssh-key-create")["public_key"].(string)
	res := "vpsgb_ssh_key.laptop"
	cfg := func(name, pk string) string {
		return providerBlock(srv.URL, testToken) + `resource "vpsgb_ssh_key" "laptop" {
  name       = "` + name + `"
  public_key = ` + pk + `
}`
	}
	heredoc := "<<-EOT\n    " + key + "\n  EOT" // as file() reads a .pub: with a newline
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("work laptop", heredoc),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact("work laptop")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("type"), knownvalue.StringExact("ssh-ed25519")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("fingerprint"), knownvalue.StringRegexp(regexp.MustCompile(`^SHA256:`))),
				},
			},
			// (Step 1's own post-apply plan is the semantic-equality check: the
			// config has the newline, the API's key does not, and the plan
			// after apply -- after a refresh -- must be empty, or the step fails.)
			{RefreshState: true},
			{
				Config: cfg("desk", `"`+key+`"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)}},
			},
			{ResourceName: res, ImportState: true, ImportStateId: "desk", ImportStateVerify: true},
		},
	})
	if posts := rec.all("POST"); len(posts) != 2 || posts[0]["public_key"] != key {
		t.Errorf("want two creates sending the key trimmed, got %v", posts)
	}
	if n := len(rec.all("DELETE")); n != 2 {
		t.Errorf("want the replace's delete and the destroy's, got %d", n)
	}
}

// A create whose answer was lost: the retry finds the name taken BY THIS KEY
// and adopts it. A different key under the name is refused with the import hint.
func TestSSHKeyResource_conflict(t *testing.T) {
	key := capturedData(t, "ssh-key-create")["public_key"].(string)
	h, _ := sshKeyFake(t, map[string]string{"same": key, "other": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOtherOtherOtherOtherOtherOtherOtherOtherOth x"})
	srv := newTestServer(t, h)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_ssh_key" "k" {
  name       = "other"
  public_key = "` + key + `"
}`, ExpectError: regexp.MustCompile(`terraform import`)},
			{Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_ssh_key" "k" {
  name       = "same"
  public_key = "` + key + `"
}`, ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_ssh_key.k", tfjsonpath.New("id"), knownvalue.StringExact("same"))}},
		},
	})
}

func TestSSHKeyResource_refusedAtPlan(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, testToken) + `resource "vpsgb_ssh_key" "k" {
  name       = " padded"
  public_key = "ssh-ed25519 AAAA"
}`,
			ExpectError: regexp.MustCompile(`no\s+space\s+at\s+either\s+end`),
		}},
	})
}

func TestAccWritesSSHKey(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	key := capturedData(t, "ssh-key-create")["public_key"].(string)
	cfg := func(name string) string {
		return `resource "vpsgb_ssh_key" "acc" {
  name       = "` + name + `"
  public_key = <<-EOT
    ` + key + `
  EOT
}`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("tf acc"), ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("vpsgb_ssh_key.acc", tfjsonpath.New("type"), knownvalue.StringExact("ssh-ed25519"))}},
			{Config: cfg("tf acc 2"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("vpsgb_ssh_key.acc", plancheck.ResourceActionReplace)}}},
			{ResourceName: "vpsgb_ssh_key.acc", ImportState: true, ImportStateId: "tf acc 2", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"public_key"}}, // config spells it with the file's newline
		},
	})
}
