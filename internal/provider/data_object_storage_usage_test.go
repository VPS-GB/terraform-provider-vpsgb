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

func TestObjectStorageUsageDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                tokenOK,
		"GET /object-storage/usage": jsonBody(200, lbosFixture(t, "object_storage_usage")),
	})
	ds := "data.vpsgb_object_storage_usage.now"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage_usage" "now" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("object_storage_id"), knownvalue.StringExact(fxOS)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("bytes_used"), knownvalue.Int64Exact(19)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("bucket_count"), knownvalue.Int64Exact(2)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("object_count"), knownvalue.Int64Exact(1)),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("percent_of_allowance"), knownvalue.Int64Exact(0)),
			},
		}},
	})
}

// Not active yet: the API's 409 wrong_state is an error, not zeros.
func TestObjectStorageUsageDataSource_notActive(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /object-storage/usage": jsonBody(409, `{"error":{"code":"wrong_state","message":"The object storage subscription is not active.",`+
			`"details":{"current_status":"pending","current_state":null},"request_id":"0123456789abcdef0123456789abcdef"}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage_usage" "now" {}`,
			ExpectError: regexp.MustCompile(`wrong_state`),
		}},
	})
}

func TestAccObjectStorageUsageDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_object_storage_usage" "now" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_usage.now", tfjsonpath.New("bucket_count"), knownvalue.Int64Exact(2)),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_usage.now", tfjsonpath.New("object_count"), knownvalue.Int64Exact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_usage.now", tfjsonpath.New("percent_of_allowance"), knownvalue.NotNull()),
			},
		}},
	})
}
