package provider

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// powerFake: POST /servers/{id}/actions/{verb} answers the captured 202 (or,
// for verbs in refuse, the captured 409 wrong_state); GET /servers/{id} reads
// `running` until a stop has been asked for twice, then `stopped`.
func powerFake(t *testing.T, refuse map[string]bool) (http.Handler, *[]string, string) {
	accepted := string(capturedWrite(t, "server-stop"))
	conflict := string(capturedWrite(t, "server-stop-409"))
	srv := capturedData(t, "server-stop")
	id := srv["id"].(string)
	var mu sync.Mutex
	var calls []string
	reads := 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case p == "/token":
			tokenOK(w, r)
		case r.Method == "POST" && strings.HasPrefix(p, "/servers/"+id+"/actions/"):
			verb := strings.TrimPrefix(p, "/servers/"+id+"/actions/")
			calls = append(calls, verb+" key="+map[bool]string{true: "yes", false: "no"}[r.Header.Get("Idempotency-Key") != ""])
			if refuse[verb] {
				jsonBody(409, conflict)(w, r)
				return
			}
			jsonBody(202, accepted)(w, r)
		case r.Method == "GET" && p == "/servers/"+id:
			reads++
			s := map[string]any{}
			for k, v := range srv {
				s[k] = v
			}
			s["state"] = "running"
			if len(calls) > 0 && strings.HasPrefix(calls[len(calls)-1], "stop") && reads > 1 {
				s["state"] = "stopped"
			}
			writeData(w, 200, s)
		default:
			t.Errorf("powerFake: unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}), &calls, id
}

func powerConfig(url, id, verb string) string {
	return providerBlockFast(url, testToken) + `
action "vpsgb_server_power" "go" {
  config {
    server_id = "` + id + `"
    action    = "` + verb + `"
  }
}
resource "terraform_data" "trigger" {
  input = "` + verb + `"
  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.vpsgb_server_power.go]
    }
  }
}`
}

func TestServerPowerAction_unit(t *testing.T) {
	h, calls, id := powerFake(t, nil)
	srv := newTestServer(t, h)
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviderFactories,
		Steps:                    []resource.TestStep{{Config: powerConfig(srv.URL, id, "stop")}},
	})
	if len(*calls) != 1 || (*calls)[0] != "stop key=yes" {
		t.Errorf("want one stop, sent with an Idempotency-Key; got %v", *calls)
	}
}

// Stopping a stopped server is what was asked for: done. Restarting one is not.
func TestServerPowerAction_wrongState(t *testing.T) {
	h, _, id := powerFake(t, map[string]bool{"stop": true, "reboot": true})
	srv := newTestServer(t, h)
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: powerConfig(srv.URL, id, "stop")},
			{Config: powerConfig(srv.URL, id, "reboot"), ExpectError: regexp.MustCompile(`Could not reboot server`)},
		},
	})
}

func TestServerPowerAction_refusedAtPlan(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK})
	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{Config: powerConfig(srv.URL, "VPSGB-VPS-AAAA0001", "hard_reboot"),
			ExpectError: regexp.MustCompile(`one of: start, stop, reboot`)}},
	})
}

// TestAccWritesServerPower stops alice's server, then starts it, through
// action_trigger, waiting for each state on the test instance.
func TestAccWritesServerPower(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{Config: accChain + `
action "vpsgb_server_power" "stop" {
  config {
    server_id = local.server_id
    action    = "stop"
  }
}
action "vpsgb_server_power" "start" {
  config {
    server_id = local.server_id
    action    = "start"
  }
}
action "vpsgb_server_power" "reboot" {
  config {
    server_id = local.server_id
    action    = "reboot"
  }
}
resource "terraform_data" "cycle" {
  input = local.server_id
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.vpsgb_server_power.stop, action.vpsgb_server_power.start, action.vpsgb_server_power.reboot]
    }
  }
}`}},
	})
}
