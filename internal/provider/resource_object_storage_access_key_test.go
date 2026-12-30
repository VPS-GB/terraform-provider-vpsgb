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

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// accessKeyFake is the access key store in the API's shapes
// (ObjectStorageAccessKeyCreated on POST, ObjectStorageAccessKey -- never a
// secret -- on GET). lose/ref work as in tokenFake; deleteGone makes DELETE
// answer 404 while GET still finds the key.
type accessKeyFake struct {
	mu         sync.Mutex
	keys       map[string]*string // id -> description
	created    []string
	deleted    []string
	byKey      map[string]string
	idemKeys   []string
	lose       int
	ref        bool
	deleteGone bool
	refuse     string
	refuseSt   int
}

func newAccessKeyFake() *accessKeyFake {
	return &accessKeyFake{keys: map[string]*string{}, byKey: map[string]string{}}
}

func fakeSecret(id string) string { return "unit-secret-" + id[24:] }

func (f *accessKeyFake) handler(t *testing.T) http.Handler {
	nf := `{"error":{"code":"not_found","message":"There is no such access key.","details":null,"request_id":"t"}}`
	view := func(id string) map[string]any {
		return map[string]any{"access_key_id": id, "object_storage_id": fxOS, "created_at": "2026-10-16T08:00:00Z", "description": f.keys[id]}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1")
		switch {
		case r.Method == "GET" && p == "/token":
			tokenOK(w, r)
		case r.Method == "POST" && p == "/object-storage/access-keys":
			if f.refuse != "" {
				jsonBody(f.refuseSt, f.refuse)(w, r)
				return
			}
			key := r.Header.Get("Idempotency-Key")
			if id, seen := f.byKey[key]; seen {
				ref := "null"
				if f.ref {
					ref = `"` + id + `"`
				}
				jsonBody(409, `{"error":{"code":"idempotency_conflict","message":"That request succeeded, but its response contained a secret that is shown only once and was not kept. It cannot be replayed.","details":{"reason":"secret_not_replayable","resource_ref":`+ref+`},"request_id":"t"}}`)(w, r)
				return
			}
			var b struct {
				Description *string `json:"description"`
			}
			raw := map[string]any{}
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Errorf("POST body: %v", err)
			}
			if _, ok := raw["description"]; !ok {
				t.Errorf("POST body has no description member (want it, null when unset)")
			}
			if d, ok := raw["description"].(string); ok {
				b.Description = &d
			}
			id := fmt.Sprintf("%032x", 0xaab3a520+len(f.created))
			f.keys[id] = b.Description
			f.created = append(f.created, id)
			f.byKey[key] = id
			f.idemKeys = append(f.idemKeys, key)
			if f.lose > 0 {
				f.lose--
				jsonBody(502, `<html>bad gateway</html>`)(w, r)
				return
			}
			out := view(id)
			out["secret_access_key"] = fakeSecret(id)
			writeData(w, 201, out)
		case strings.HasPrefix(p, "/object-storage/access-keys/"):
			id := strings.TrimPrefix(p, "/object-storage/access-keys/")
			if _, ok := f.keys[id]; !ok || (r.Method == "DELETE" && f.deleteGone) {
				if r.Method == "DELETE" {
					f.deleted = append(f.deleted, id)
				}
				jsonBody(404, nf)(w, r)
				return
			}
			if r.Method == "DELETE" {
				delete(f.keys, id)
				f.deleted = append(f.deleted, id)
				w.WriteHeader(204)
				return
			}
			writeData(w, 200, view(id))
		default:
			t.Errorf("accessKeyFake: unexpected %s %s", r.Method, p)
			w.WriteHeader(404)
		}
	})
}

func accessKeyConfig(url, desc string) string {
	attr := ""
	if desc != "" {
		attr = `description = "` + desc + `"`
	}
	return providerBlock(url, testToken) + `resource "vpsgb_object_storage_access_key" "ci" {
  ` + attr + `
}`
}

func TestObjectStorageAccessKeyResource_unit(t *testing.T) {
	f := newAccessKeyFake()
	srv := newTestServer(t, f.handler(t))
	res := "vpsgb_object_storage_access_key.ci"
	first := fmt.Sprintf("%032x", 0xaab3a520)
	second := fmt.Sprintf("%032x", 0xaab3a521)
	third := fmt.Sprintf("%032x", 0xaab3a522)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: accessKeyConfig(srv.URL, "ci runner"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact(first)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("access_key_id"), knownvalue.StringExact(first)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("secret_access_key"), knownvalue.StringExact(fakeSecret(first))),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("object_storage_id"), knownvalue.StringExact(fxOS)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("created_at"), knownvalue.StringExact("2026-10-16T08:00:00Z")),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("description"), knownvalue.StringExact("ci runner")),
				},
			},
			// A refresh (Read: no secret in the GET) keeps the secret, and plans empty.
			{
				Config:            accessKeyConfig(srv.URL, "ci runner"),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(res, tfjsonpath.New("secret_access_key"), knownvalue.StringExact(fakeSecret(first)))},
			},
			// Import: everything but the secret, which no read returns.
			{
				ResourceName: res, ImportState: true, ImportStateIdFunc: stateID(res), ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"secret_access_key"},
				ImportStateCheck: func(is []*terraform.InstanceState) error {
					if len(is) != 1 {
						return fmt.Errorf("imported %d instances", len(is))
					}
					if v, ok := is[0].Attributes["secret_access_key"]; ok && v != "" {
						return fmt.Errorf("an imported key has a secret_access_key") // never the value
					}
					return nil
				},
			},
			// A new description is a new key (and a new secret).
			{
				Config: accessKeyConfig(srv.URL, "ci runner 2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact(second)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("secret_access_key"), knownvalue.StringExact(fakeSecret(second))),
				},
			},
			// Removing the description (null = absent) is a replacement too.
			{
				Config: accessKeyConfig(srv.URL, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(res, tfjsonpath.New("id"), knownvalue.StringExact(third)),
					statecheck.ExpectKnownValue(res, tfjsonpath.New("description"), knownvalue.Null()),
				},
			},
			// Revoked elsewhere: Read's 404 drops it, and the plan issues a new one.
			{
				PreConfig: func() { f.mu.Lock(); delete(f.keys, third); f.mu.Unlock() },
				Config:    accessKeyConfig(srv.URL, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionCreate)}},
			},
			// Destroy then meets a 404 on DELETE: already gone is done.
			{
				PreConfig: func() { f.mu.Lock(); f.deleteGone = true; f.mu.Unlock() },
				Config:    accessKeyConfig(srv.URL, ""),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			last := f.created[len(f.created)-1]
			if len(f.deleted) == 0 || f.deleted[len(f.deleted)-1] != last {
				return fmt.Errorf("destroy did not try to revoke %s: %v", last, f.deleted)
			}
			return nil
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.created) != 4 {
		t.Errorf("issued %d keys, want 4 (create, two replaces, re-create)", len(f.created))
	}
	for i, k := range f.idemKeys {
		if k == "" {
			t.Errorf("POST %d carried no Idempotency-Key", i)
		}
	}
}

// The first answer is lost; the client's retry meets secret_not_replayable.
// Named by the API: the stray key is revoked and a new one issued under a new
// key. Not named: the apply fails, saying a key may exist.
func TestObjectStorageAccessKeyResource_lostAnswer(t *testing.T) {
	t.Run("resource_ref named", func(t *testing.T) {
		f := newAccessKeyFake()
		f.lose, f.ref = 1, true
		srv := newTestServer(t, f.handler(t))
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config: accessKeyConfig(srv.URL, "ci"),
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue("vpsgb_object_storage_access_key.ci",
					tfjsonpath.New("secret_access_key"), knownvalue.NotNull())},
			}},
		})
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.created) != 2 || len(f.deleted) == 0 || f.deleted[0] != f.created[0] {
			t.Errorf("want the stray key revoked first: created %v, deleted %v", f.created, f.deleted)
		}
		if f.idemKeys[0] == f.idemKeys[1] {
			t.Errorf("the second key must be asked for under a new Idempotency-Key")
		}
	})
	t.Run("not named", func(t *testing.T) {
		f := newAccessKeyFake()
		f.lose = 1
		srv := newTestServer(t, f.handler(t))
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config:      accessKeyConfig(srv.URL, "ci"),
				ExpectError: regexp.MustCompile(`may have been issued without its secret`),
			}},
		})
	})
}

func TestObjectStorageAccessKeyResource_refused(t *testing.T) {
	for name, c := range map[string]struct {
		status     int
		body, want string
	}{
		"too many": {409, `{"error":{"code":"conflict","message":"This account already has 10 access keys.","details":{"reason":"too_many_keys"},"request_id":"t"}}`,
			`Revoke\s+one\s+first`},
		"not active": {409, `{"error":{"code":"wrong_state","message":"The object storage subscription is not active.","details":{"current_status":"suspended","current_state":null},"request_id":"t"}}`,
			`not active`},
		"no subscription": {404, `{"error":{"code":"not_found","message":"This account has no object storage.","details":null,"request_id":"t"}}`,
			`no object storage`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAccessKeyFake()
			f.refuse, f.refuseSt = c.body, c.status
			srv := newTestServer(t, f.handler(t))
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories,
				Steps:                    []resource.TestStep{{Config: accessKeyConfig(srv.URL, "ci"), ExpectError: regexp.MustCompile(c.want)}},
			})
		})
	}
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    []resource.TestStep{{Config: accessKeyConfig(srv.URL, "ci "), ExpectError: regexp.MustCompile(`No space at either end`)}},
	})
}

// TestAccObjectStorageAccessKey needs an active object storage subscription
// on the token's account and object_storage:credentials + :read. It issues a
// key, replaces it, imports it (no secret), and checks every key it issued
// is revoked afterwards.
func TestAccObjectStorageAccessKey(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	res := "vpsgb_object_storage_access_key.acc"
	tag := client.NewIdempotencyKey()[:8]
	ids := map[string]bool{}
	remember := statecheck.StateCheck(captureID{res, ids})
	cfg := func(d string) string {
		return `resource "vpsgb_object_storage_access_key" "acc" { description = "tf acc ` + tag + ` ` + d + `" }`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("one"), ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(res, tfjsonpath.New("access_key_id"), knownvalue.StringRegexp(regexp.MustCompile(`^[A-Za-z0-9]{16,64}$`))),
				statecheck.ExpectKnownValue(res, tfjsonpath.New("secret_access_key"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(res, tfjsonpath.New("object_storage_id"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(res, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(res, tfjsonpath.New("description"), knownvalue.StringExact("tf acc "+tag+" one")),
				remember,
			}},
			{Config: cfg("one"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(res, tfjsonpath.New("secret_access_key"), knownvalue.NotNull())}},
			{ResourceName: res, ImportState: true, ImportStateIdFunc: stateID(res), ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"secret_access_key"}},
			{Config: cfg("two"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(res, plancheck.ResourceActionReplace)}},
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(res, tfjsonpath.New("secret_access_key"), knownvalue.NotNull()), remember}},
		},
		CheckDestroy: func(*terraform.State) error {
			c := client.New(os.Getenv("VPSGB_ENDPOINT"), os.Getenv("VPSGB_TOKEN"))
			if len(ids) != 2 {
				return fmt.Errorf("captured %d key ids, want 2", len(ids))
			}
			for id := range ids {
				if _, err := c.GetObjectStorageAccessKey(context.Background(), id); !client.IsNotFound(err) {
					return fmt.Errorf("access key %s still readable after destroy (err %v)", id, err)
				}
			}
			return nil
		},
	})
}

// captureID records a resource's id from the state into a set.
type captureID struct {
	res  string
	into map[string]bool
}

func (c captureID) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	for _, r := range req.State.Values.RootModule.Resources {
		if r.Address == c.res {
			if id, ok := r.AttributeValues["id"].(string); ok {
				c.into[id] = true
				return
			}
		}
	}
	resp.Error = fmt.Errorf("%s not in state", c.res)
}
