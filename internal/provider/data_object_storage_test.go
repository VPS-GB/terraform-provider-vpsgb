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

func TestObjectStorageDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":          tokenOK,
		"GET /object-storage": jsonBody(200, lbosFixture(t, "object_storage")),
	})
	ds := "data.vpsgb_object_storage.this"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage" "this" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.StringExact(fxOS)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("plan"), knownvalue.StringExact("obj-50")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("state"), knownvalue.StringExact("ready")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("storage_gb"), knownvalue.Int64Exact(50)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("allowance_enforced"), knownvalue.Bool(false)),
				// The test instance's storage is named storage.fakekit.invalid; live it is the S3 host.
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("s3_endpoint"), knownvalue.StringExact("http://storage.fakekit.invalid/object-storage")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("s3_region"), knownvalue.StringExact("us-east-1")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("s3_path_style"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("price").AtMapKey("recurring").AtMapKey("amount"), knownvalue.StringExact("1.50")),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("payment"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"required": knownvalue.Bool(true), "status": knownvalue.StringExact("paid"), "method": knownvalue.StringExact("review"),
					"pay_url": knownvalue.Null(), "invoice_id": knownvalue.Null(),
				})),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("cancellation").AtMapKey("notice_days"), knownvalue.Int64Exact(7)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("created_at"), knownvalue.StringExact("2026-10-16T08:33:38Z")),
			},
		}},
	})
}

func TestObjectStorageDataSource_none(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":          tokenOK,
		"GET /object-storage": notFound("object storage subscription"),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage" "this" {}`,
			ExpectError: regexp.MustCompile(`No object storage on this account`),
		}},
	})
}

func TestAccObjectStorageDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_object_storage" "this" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage.this", tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^(VPSGB-)?OBJ-`))),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage.this", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage.this", tfjsonpath.New("state"), knownvalue.StringExact("ready")),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage.this", tfjsonpath.New("s3_endpoint"), knownvalue.StringRegexp(regexp.MustCompile(`^https?://[^/]+(/[^/]*)?$`))),
			},
		}},
	})
}
