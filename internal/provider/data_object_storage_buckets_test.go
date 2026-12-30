package provider

import (
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// The list carries no visibility (the API reads it per bucket only), so each
// bucket is read once for public and public_url.
func TestObjectStorageBucketsDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                             tokenOK,
		"GET /object-storage/buckets":            pagedList(t, "object_storage_buckets"),
		"GET /object-storage/buckets/it-photos":  jsonBody(200, lbosFixture(t, "object_storage_bucket_public")),
		"GET /object-storage/buckets/it-backups": jsonBody(200, lbosFixture(t, "object_storage_bucket_private")),
	})
	ds := "data.vpsgb_object_storage_buckets.all"
	b := func(i int, k string) tfjsonpath.Path { return tfjsonpath.New("buckets").AtSliceIndex(i).AtMapKey(k) }
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage_buckets" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("buckets"), knownvalue.ListSizeExact(2)),
				statecheck.ExpectKnownValue(ds, b(0, "name"), knownvalue.StringExact("it-backups")),
				statecheck.ExpectKnownValue(ds, b(0, "public"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(ds, b(0, "public_url"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, b(1, "name"), knownvalue.StringExact("it-photos")),
				statecheck.ExpectKnownValue(ds, b(1, "public"), knownvalue.Bool(true)),
				statecheck.ExpectKnownValue(ds, b(1, "public_url"), knownvalue.StringExact("http://storage.fakekit.invalid/object-storage/it-photos")),
				statecheck.ExpectKnownValue(ds, b(1, "object_count"), knownvalue.Int64Exact(1)),
				statecheck.ExpectKnownValue(ds, b(1, "bytes"), knownvalue.Int64Exact(19)),
				statecheck.ExpectKnownValue(ds, b(1, "object_storage_id"), knownvalue.StringExact(fxOS)),
			},
		}},
	})
}

// A bucket deleted between the list and its own read is left out, not an error.
func TestObjectStorageBucketsDataSource_deletedMeanwhile(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                             tokenOK,
		"GET /object-storage/buckets":            jsonBody(200, lbosFixture(t, "object_storage_buckets")),
		"GET /object-storage/buckets/it-photos":  notFound("bucket"),
		"GET /object-storage/buckets/it-backups": jsonBody(200, lbosFixture(t, "object_storage_bucket_private")),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage_buckets" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_buckets.all", tfjsonpath.New("buckets"), knownvalue.ListSizeExact(1)),
			},
		}},
	})
}

func TestAccObjectStorageBucketsDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_object_storage_buckets" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_buckets.all", tfjsonpath.New("buckets").AtSliceIndex(0).AtMapKey("name"),
					knownvalue.StringExact("it-backups")),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_buckets.all", tfjsonpath.New("buckets").AtSliceIndex(0).AtMapKey("public"),
					knownvalue.Bool(false)),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_buckets.all", tfjsonpath.New("buckets").AtSliceIndex(1).AtMapKey("public"),
					knownvalue.Bool(true)),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_buckets.all", tfjsonpath.New("buckets").AtSliceIndex(1).AtMapKey("public_url"),
					knownvalue.NotNull()),
			},
		}},
	})
}
