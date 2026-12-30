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

func TestAccountDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{"GET /token": tokenOK, "GET /account": fixture(t, "account.json")})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, unitToken) + `data "vpsgb_account" "me" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				// Exactly these attributes: nothing personal can be in state.
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("id"), knownvalue.StringExact("acct_uy3pi2mufuiloj5sehx5")),
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("can_order"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("can_order_reason"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("email_verified"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("mfa_enabled"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("created_at"), knownvalue.StringExact("2026-09-16T08:21:08Z")),
			},
		}},
	})
}

func TestAccountDataSource_missingScope(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /account": jsonBody(403, `{"error":{"code":"forbidden","message":"This token does not have the scopes this operation needs: account:read.",`+
			`"details":{"reason":"insufficient_scope","required_scopes":["account:read"]},"request_id":"r"}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, unitToken) + `data "vpsgb_account" "me" {}`,
			ExpectError: regexp.MustCompile(`account:read`),
		}},
	})
}

func TestAccAccountDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_account" "me" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^acct_[a-z2-7]{20}$`))),
				statecheck.ExpectKnownValue("data.vpsgb_account.me", tfjsonpath.New("can_order"), knownvalue.Bool(true)),
			},
		}},
	})
}
