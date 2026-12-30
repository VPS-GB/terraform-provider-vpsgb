package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// echoFactories adds the echo provider, which copies an ephemeral value into
// echo.test's state -- the only way a test can look at one.
var echoFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"vpsgb": testProviderFactories["vpsgb"],
	"echo":  echoprovider.NewProviderServer(),
}

// echoOf wires an ephemeral value into echo.test.
func echoOf(ref string) string {
	return `
provider "echo" {
  data = ` + ref + `
}
resource "echo" "test" {}
`
}

var ephemeralTF = []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)}

// captureEcho copies echo.test's data object out of the state, for checks in
// Go (later state checks in the same list see it).
type captureEcho struct{ into map[string]any }

func (c captureEcho) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	if req.State == nil || req.State.Values == nil || req.State.Values.RootModule == nil {
		resp.Error = fmt.Errorf("no state")
		return
	}
	for _, r := range req.State.Values.RootModule.Resources {
		if r.Address == "echo.test" {
			if d, ok := r.AttributeValues["data"].(map[string]any); ok {
				for k, v := range d {
					c.into[k] = v
				}
				return
			}
		}
	}
	resp.Error = fmt.Errorf("echo.test has no data object")
}

// secretOnlyInEcho fails when the value captured as key appears anywhere in
// the state outside echo.test -- in particular in anything the vpsgb provider
// keeps.
type secretOnlyInEcho struct {
	from map[string]any
	key  string
}

func (c secretOnlyInEcho) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	secret, _ := c.from[c.key].(string)
	if secret == "" {
		resp.Error = fmt.Errorf("no %s captured", c.key)
		return
	}
	n := 0
	for _, r := range req.State.Values.RootModule.Resources {
		if r.Address == "echo.test" {
			continue
		}
		n++
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), secret) {
			resp.Error = fmt.Errorf("%s holds the %s", r.Address, c.key) // never the value itself
			return
		}
	}
	if n == 0 {
		resp.Error = fmt.Errorf("nothing but echo.test in state: the check proves nothing")
	}
}

// tokenFake is POST /tokens, DELETE /tokens/{id} and GET /token, in the API's
// shapes. lose makes the first POST under each of its first n keys create a
// child but answer 502, so the client's retry under the same key meets 409
// secret_not_replayable (with resource_ref when ref is set).
type tokenFake struct {
	mu       sync.Mutex
	children map[string]bool // id -> live
	created  []string
	deleted  []string
	bodies   []map[string]any
	keys     []string
	byKey    map[string]string
	lose     int
	ref      bool
	refuse   string // a canned error body for every POST, with refuseSt
	refuseSt int
	bearers  []string // Authorization of each GET /regions
}

func newTokenFake() *tokenFake {
	return &tokenFake{children: map[string]bool{}, byKey: map[string]string{}}
}

func (f *tokenFake) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1")
		switch {
		case r.Method == "GET" && p == "/token":
			tokenOK(w, r)
		case r.Method == "GET" && p == "/regions":
			f.bearers = append(f.bearers, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			jsonBody(200, `{"data":[],"meta":{"pagination":{"next_cursor":null,"total":0}}}`)(w, r)
		case r.Method == "POST" && p == "/tokens":
			key := r.Header.Get("Idempotency-Key")
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if f.refuse != "" {
				jsonBody(f.refuseSt, f.refuse)(w, r)
				return
			}
			if id, seen := f.byKey[key]; seen {
				ref := "null"
				if f.ref {
					ref = `"` + id + `"`
				}
				jsonBody(409, `{"error":{"code":"idempotency_conflict","message":"That request succeeded, but its response contained a secret that is shown only once and was not kept. It cannot be replayed.","details":{"reason":"secret_not_replayable","resource_ref":`+ref+`},"request_id":"t"}}`)(w, r)
				return
			}
			f.keys = append(f.keys, key)
			f.bodies = append(f.bodies, b)
			id := fmt.Sprintf("childtokenaaaa%c%c", 'a'+len(f.created)/26, 'a'+len(f.created)%26)
			f.children[id] = true
			f.created = append(f.created, id)
			f.byKey[key] = id
			if f.lose > 0 {
				f.lose--
				jsonBody(502, `<html>bad gateway</html>`)(w, r)
				return
			}
			name, _ := b["name"].(string)
			if name == "" {
				name = "child of test"
			}
			writeData(w, 201, map[string]any{
				"id": id, "token": "vgb_" + id + "_SECRET" + id + strings.Repeat("x", 21), "name": name,
				"scopes": b["scopes"], "parent_id": "abcdefghijklmnop",
				"created_at": "2026-10-16T08:00:00Z", "expires_at": "2026-10-16T09:00:00Z",
			})
		case r.Method == "DELETE" && strings.HasPrefix(p, "/tokens/"):
			id := strings.TrimPrefix(p, "/tokens/")
			if _, ok := f.children[id]; !ok {
				jsonBody(404, `{"error":{"code":"not_found","message":"There is no such token.","details":null,"request_id":"t"}}`)(w, r)
				return
			}
			f.children[id] = false
			f.deleted = append(f.deleted, id)
			w.WriteHeader(204)
		default:
			t.Errorf("tokenFake: unexpected %s %s", r.Method, p)
			w.WriteHeader(404)
		}
	})
}

// tokenConfig derives a child and uses it twice: echoed into echo.test, and
// as the token of a second, aliased vpsgb provider that reads with it.
func tokenConfig(url, body string) string {
	return providerBlock(url, testToken) + `
ephemeral "vpsgb_token" "ci" {
` + body + `
}
provider "vpsgb" {
  alias    = "child"
  endpoint = "` + url + `/api/v1"
  token    = ephemeral.vpsgb_token.ci.token
}
data "vpsgb_regions" "child" {
  provider = vpsgb.child
}
` + echoOf("ephemeral.vpsgb_token.ci")
}

func TestTokenEphemeral_unit(t *testing.T) {
	f := newTokenFake()
	srv := newTestServer(t, f.handler(t))
	got := map[string]any{}
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: tokenConfig(srv.URL, `  scopes      = ["servers:read"]
  ttl_seconds = 600
  name        = "ci"`),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("id"), knownvalue.StringRegexp(regexp.MustCompile(`^[a-z2-7]{16}$`))),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("token"), knownvalue.StringRegexp(regexp.MustCompile(`^vgb_[a-z2-7]{16}_[A-Za-z0-9_-]{43}$`))),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("parent_id"), knownvalue.StringExact("abcdefghijklmnop")),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("expires_at"), knownvalue.StringExact("2026-10-16T09:00:00Z")),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("name"), knownvalue.StringExact("ci")),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("ttl_seconds"), knownvalue.Int64Exact(600)),
				captureEcho{got},
				secretOnlyInEcho{got, "token"},
			},
		}},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	// Every Open (plan, apply, the post-apply plan, destroy) derived one child
	// and every Close revoked it again.
	if len(f.created) < 2 || len(f.deleted) != len(f.created) {
		t.Fatalf("created %d children, revoked %d: every one opened must be closed", len(f.created), len(f.deleted))
	}
	for id, live := range f.children {
		if live {
			t.Errorf("child %s was never revoked", id)
		}
	}
	if id, _ := got["id"].(string); f.children[id] {
		t.Errorf("the echoed child %s is still live", id)
	}
	usedChild := false
	for _, b := range f.bearers {
		usedChild = usedChild || strings.HasPrefix(b, "vgb_childtoken")
	}
	if !usedChild {
		t.Errorf("the aliased provider never read with a child token")
	}
	for i, b := range f.bodies {
		if fmt.Sprint(b["scopes"]) != "[servers:read]" || b["ttl_seconds"] != float64(600) || b["name"] != "ci" {
			t.Errorf("POST %d body %v", i, b)
		}
		if f.keys[i] == "" {
			t.Errorf("POST %d carried no Idempotency-Key", i)
		}
	}
}

// Defaults: no name or ttl_seconds sent at all, so the API applies its own.
func TestTokenEphemeral_defaults(t *testing.T) {
	f := newTokenFake()
	srv := newTestServer(t, f.handler(t))
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: tokenConfig(srv.URL, `  scopes = ["servers:read", "servers:write"]`),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("name"), knownvalue.StringExact("child of test")),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("ttl_seconds"), knownvalue.Null()),
			},
		}},
	})
	for _, b := range f.bodies {
		if _, ok := b["name"]; ok {
			t.Errorf("name sent: %v", b)
		}
		if _, ok := b["ttl_seconds"]; ok {
			t.Errorf("ttl_seconds sent: %v", b)
		}
	}
}

// The first answer is lost; the client's retry under the same key meets
// secret_not_replayable. The orphan is revoked (the API named it) and a new
// child derived under a NEW key.
func TestTokenEphemeral_lostAnswer(t *testing.T) {
	for _, withRef := range []bool{true, false} {
		t.Run(fmt.Sprintf("resource_ref=%v", withRef), func(t *testing.T) {
			f := newTokenFake()
			f.lose, f.ref = 1, withRef
			srv := newTestServer(t, f.handler(t))
			resource.UnitTest(t, resource.TestCase{
				TerraformVersionChecks:   ephemeralTF,
				ProtoV6ProviderFactories: echoFactories,
				Steps: []resource.TestStep{{
					Config: tokenConfig(srv.URL, `  scopes = ["servers:read"]`),
					ConfigStateChecks: []statecheck.StateCheck{
						statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("token"), knownvalue.NotNull()),
					},
				}},
			})
			f.mu.Lock()
			defer f.mu.Unlock()
			orphan := f.created[0]
			if f.children[orphan] != !withRef {
				t.Errorf("orphan %s live=%v; want revoked only when the API names it", orphan, f.children[orphan])
			}
			if len(f.keys) < 2 || f.keys[0] == f.keys[1] {
				t.Errorf("the second child must be asked for under a new key: %v", f.keys)
			}
			live := 0
			for _, l := range f.children {
				if l {
					live++
				}
			}
			if want := map[bool]int{true: 0, false: 1}[withRef]; live != want {
				t.Errorf("%d children left live, want %d (only an unnamed orphan, which expires)", live, want)
			}
		})
	}
}

func TestTokenEphemeral_refused(t *testing.T) {
	cases := []struct {
		name, body, want string
		status           int
	}{
		{"child cannot derive", `{"error":{"code":"forbidden","message":"A child token cannot derive another. Use its parent.","details":{"reason":"child_cannot_derive"},"request_id":"t"}}`,
			`itself a child token`, 403},
		{"scope not held", `{"error":{"code":"validation_failed","message":"Some fields are not valid.","details":{"fields":[{"pointer":"/scopes/0","code":"scope_not_held","message":"The calling token does not hold this scope."}]},"request_id":"t"}}`,
			`"servers:read": The calling token does not hold this scope`, 422},
		{"ttl past parent", `{"error":{"code":"validation_failed","message":"Some fields are not valid.","details":{"fields":[{"pointer":"/ttl_seconds","code":"ttl_past_parent","message":"Longer than the calling token has left."}]},"request_id":"t"}}`,
			`Longer than the calling token has left`, 422},
		{"too many", `{"error":{"code":"conflict","message":"This token already has 25 live children.","details":{"reason":"too_many_tokens"},"request_id":"t"}}`,
			`most live children`, 409},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newTokenFake()
			f.refuse, f.refuseSt = c.body, c.status
			srv := newTestServer(t, f.handler(t))
			resource.UnitTest(t, resource.TestCase{
				TerraformVersionChecks:   ephemeralTF,
				ProtoV6ProviderFactories: echoFactories,
				Steps: []resource.TestStep{{
					Config:      tokenConfig(srv.URL, `  scopes = ["servers:read"]`),
					ExpectError: regexp.MustCompile(c.want),
				}},
			})
		})
	}
}

func TestTokenEphemeral_refusedAtPlan(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	for body, want := range map[string]string{
		`  scopes = []`: `List at least one scope`,
		"  scopes = [\"servers:read\"]\n  ttl_seconds = 30": `between 60 and 86400`,
		"  scopes = [\"servers:read\"]\n  name = \" ci\"":   `No space at either end`,
	} {
		resource.UnitTest(t, resource.TestCase{
			TerraformVersionChecks:   ephemeralTF,
			ProtoV6ProviderFactories: echoFactories,
			Steps:                    []resource.TestStep{{Config: tokenConfig(srv.URL, body), ExpectError: regexp.MustCompile(want)}},
		})
	}
}

// TestAccToken derives a child with one scope the acceptance token holds,
// echoes it, and afterwards checks through GET /tokens (with VPSGB_TOKEN,
// never printed) that no child of this run is left active.
func TestAccToken(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	testAccPreCheck(t)
	c := client.New(os.Getenv("VPSGB_ENDPOINT"), os.Getenv("VPSGB_TOKEN"))
	me, err := c.Token(context.Background())
	if err != nil {
		t.Fatalf("GET /token: %v", err)
	}
	if me.ParentID != nil {
		t.Skip("VPSGB_TOKEN is itself a child token; a child cannot derive")
	}
	if len(me.Scopes) == 0 {
		t.Skip("VPSGB_TOKEN holds no scopes to give away")
	}
	name := "tf-acc-" + client.NewIdempotencyKey()[:12]
	got := map[string]any{}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   ephemeralTF,
		ProtoV6ProviderFactories: echoFactories,
		Steps: []resource.TestStep{{
			Config: `
ephemeral "vpsgb_token" "acc" {
  scopes      = ["` + me.Scopes[0] + `"]
  ttl_seconds = 300
  name        = "` + name + `"
}
# Configure checks the child with GET /token: the run fails unless it works.
provider "vpsgb" {
  alias = "child"
  token = ephemeral.vpsgb_token.acc.token
}
data "vpsgb_regions" "child" {
  provider = vpsgb.child
}
` + echoOf("ephemeral.vpsgb_token.acc"),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("id"), knownvalue.StringRegexp(regexp.MustCompile(`^[a-z2-7]{16}$`))),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("parent_id"), knownvalue.StringExact(me.ID)),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("expires_at"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue("echo.test", tfjsonpath.New("data").AtMapKey("name"), knownvalue.StringExact(name)),
				captureEcho{got},
				secretOnlyInEcho{got, "token"},
			},
		}},
	})
	children, err := c.ListTokens(context.Background())
	if err != nil {
		t.Fatalf("GET /tokens: %v", err)
	}
	echoed, _ := got["id"].(string)
	seen, sawEchoed := 0, false
	for _, ch := range children {
		if ch.Name != name {
			continue
		}
		seen++
		sawEchoed = sawEchoed || ch.ID == echoed
		if ch.Status == "active" || ch.RevokedAt == nil {
			t.Errorf("child %s of this run is %s, not revoked", ch.ID, ch.Status)
		}
		if ch.ParentID != me.ID || len(ch.Scopes) != 1 || ch.Scopes[0] != me.Scopes[0] {
			t.Errorf("child %s: parent %s scopes %v", ch.ID, ch.ParentID, ch.Scopes)
		}
	}
	if seen < 2 || !sawEchoed {
		t.Errorf("GET /tokens lists %d children of this run (echoed one listed: %v); want the plan's and the apply's at least", seen, sawEchoed)
	}
}
