package provider

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

func ptrF(f float64) *float64 { return &f }
func ptrI(i int64) *int64     { return &i }

// The selection rules, on the captured catalogue.
func TestSelectServerPlan(t *testing.T) {
	open := capturedServerPlans(t, "open")
	closed := capturedServerPlans(t, "closed")
	for _, tc := range []struct {
		name    string
		plans   []client.ServerPlan
		f       serverPlanFilter
		want    string
		wantErr string
	}{
		{"exactly one match needs no cheapest", open, serverPlanFilter{MinVCPU: ptrF(16)}, "AG-16.64", ""},
		{"by code", open, serverPlanFilter{Code: "AG-2.8"}, "AG-2.8", ""},
		{"code is case-sensitive", open, serverPlanFilter{Code: "ag-2.8"}, "", "no server plan matches code = \"ag-2.8\""},
		{"cheapest with 2 vCPU on aarch64", open, serverPlanFilter{MinVCPU: ptrF(2), Architecture: "aarch64", Cheapest: true}, "AB-2.2", ""},
		{"cheapest with 8 GB", open, serverPlanFilter{MinMemoryMB: ptrI(8192), Cheapest: true}, "AG-2.8", ""},
		{"cheapest with 100 GB of disk", open, serverPlanFilter{MinDiskGB: ptrI(100), Cheapest: true}, "AG-8.32", ""},
		{"a price tie is broken by code (AB-1.1 and AB-1.2 are both 5.00)", open, serverPlanFilter{Cheapest: true}, "AB-1.1", ""},
		{"two matches without cheapest is an error naming them", open, serverPlanFilter{MinVCPU: ptrF(12)}, "", "2 server plans match min_vcpu = 12: AG-16.64, AC-12.32"},
		{"ambiguous", open, serverPlanFilter{MinVCPU: ptrF(8)}, "", "5 server plans match min_vcpu = 8: AG-8.32, AG-16.64, AC-8.16, AC-12.32, AM-8.64"},
		{"nothing that big", open, serverPlanFilter{MinVCPU: ptrF(64)}, "", "no server plan matches min_vcpu = 64 (14 plans in the catalogue)"},
		{"another architecture", open, serverPlanFilter{Architecture: "x86_64", Cheapest: true}, "", "no server plan matches architecture = \"x86_64\""},
		{"orderable_only with the live gates: nothing", closed, serverPlanFilter{OrderableOnly: true, Cheapest: true}, "", "no server plan matches orderable_only = true"},
		{"orderable_only with the gates open", open, serverPlanFilter{OrderableOnly: true, MinMemoryMB: ptrI(65536), MinVCPU: ptrF(16)}, "AG-16.64", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectServerPlan(tc.plans, tc.f)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got.Code != tc.want {
				t.Fatalf("got %q, %v; want %q", got.Code, err, tc.want)
			}
		})
	}
	unpriced := []client.ServerPlan{{Code: "X-1", VCPU: 1}, {Code: "X-2", VCPU: 2}}
	if _, err := selectServerPlan(unpriced, serverPlanFilter{Cheapest: true}); err == nil || !strings.Contains(err.Error(), "none has a price yet") {
		t.Errorf("cheapest among unpriced plans: %v", err)
	}
	mixed := []client.ServerPlan{{Code: "X-1"}, {Code: "X-2", Price: &client.Money{Amount: "9.00", Currency: "GBP"}}}
	if p, err := selectServerPlan(mixed, serverPlanFilter{Cheapest: true}); err != nil || p.Code != "X-2" {
		t.Errorf("an unpriced plan is never the cheapest: %q %v", p.Code, err)
	}
}

func TestServerPlanDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":        tokenOK,
		"GET /server-plans": captured(t, "open/server-plans.json"),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL, testToken) + `
data "vpsgb_server_plan" "small" {
  min_vcpu     = 2
  architecture = "aarch64"
  cheapest     = true
}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("code"), knownvalue.StringExact("AB-2.2")),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("vcpu"), knownvalue.Float64Exact(2)),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("memory_mb"), knownvalue.Int64Exact(2048)),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("min_vcpu"), knownvalue.Float64Exact(2)),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("min_memory_mb"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("price").AtMapKey("amount"), knownvalue.StringExact("6.00")),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("options"), knownvalue.ListSizeExact(5)),
				},
			},
			{
				Config: providerBlock(srv.URL, testToken) + `data "vpsgb_server_plan" "exact" { code = "AM-2.16" }`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.exact", tfjsonpath.New("architecture"), knownvalue.StringExact("aarch64")),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.exact", tfjsonpath.New("family"), knownvalue.StringExact("memory")),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.exact", tfjsonpath.New("memory_mb"), knownvalue.Int64Exact(16384)),
				},
			},
			{
				Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_server_plan" "many" { min_vcpu = 8 }`,
				ExpectError: regexp.MustCompile(`5 server plans match min_vcpu = 8`),
			},
			{
				Config:      providerBlock(srv.URL, testToken) + `data "vpsgb_server_plan" "none" { min_memory_mb = 1048576 }`,
				ExpectError: regexp.MustCompile(`no server plan matches min_memory_mb = 1048576`),
			},
		},
	})
}

func TestAccCatalogueServerPlan(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "vpsgb_server_plan" "small" {
  min_vcpu     = 2
  architecture = "aarch64"
  cheapest     = true
}`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("code"), knownvalue.StringExact("AB-2.2")),
					statecheck.ExpectKnownValue("data.vpsgb_server_plan.small", tfjsonpath.New("price").AtMapKey("amount"), knownvalue.StringExact("6.00")),
				},
			},
			{
				Config:      `data "vpsgb_server_plan" "many" { min_vcpu = 8 }`,
				ExpectError: regexp.MustCompile(`server plans match min_vcpu = 8`),
			},
		},
	})
}
