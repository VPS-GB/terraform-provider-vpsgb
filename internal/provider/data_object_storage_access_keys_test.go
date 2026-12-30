package provider

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestObjectStorageAccessKeysDataSource_unit(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token":                      tokenOK,
		"GET /object-storage/access-keys": jsonBody(200, lbosFixture(t, "object_storage_access_keys")),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage_access_keys" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_access_keys.all", tfjsonpath.New("access_keys"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectExact(map[string]knownvalue.Check{
						"access_key_id":     knownvalue.StringExact("aab3a520219a3f018f5f30cc43f24f2a"),
						"object_storage_id": knownvalue.StringExact(fxOS),
						"created_at":        knownvalue.Null(),
						"description":       knownvalue.Null(),
					}),
				})),
			},
		}},
	})
}

// Even if a response carried a secret,
// the data source has nowhere to put it: exactly four attributes per key.
func TestObjectStorageAccessKeysDataSource_secretHasNowhereToGo(t *testing.T) {
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /token": tokenOK,
		"GET /object-storage/access-keys": jsonBody(200, `{"data":[{"access_key_id":"AK1","object_storage_id":"`+fxOS+
			`","created_at":null,"description":null,"secret":"SHOULD-NEVER-BE-IN-STATE","secret_access_key":"NOR-THIS"}],`+
			`"meta":{"pagination":{"next_cursor":null,"total":1}}}`),
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.URL, fxToken) + `data "vpsgb_object_storage_access_keys" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_access_keys.all", tfjsonpath.New("access_keys").AtSliceIndex(0), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"access_key_id": knownvalue.StringExact("AK1"), "object_storage_id": knownvalue.StringExact(fxOS),
					"created_at": knownvalue.Null(), "description": knownvalue.Null(),
				})),
			},
		}},
	})
}

func TestObjectStorageAccessKeysDataSource_schemaHasNoSecret(t *testing.T) {
	var resp datasource.SchemaResponse
	NewObjectStorageAccessKeysDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	list, ok := resp.Schema.Attributes["access_keys"].(schema.ListNestedAttribute)
	if !ok {
		t.Fatalf("access_keys is %T, want a list of objects", resp.Schema.Attributes["access_keys"])
	}
	for name := range list.NestedObject.Attributes {
		if strings.Contains(name, "secret") {
			t.Errorf("access key attribute %q must not exist", name)
		}
	}
}

func TestAccObjectStorageAccessKeysDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "vpsgb_object_storage_access_keys" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_access_keys.all", tfjsonpath.New("access_keys"), knownvalue.ListSizeExact(1)),
				statecheck.ExpectKnownValue("data.vpsgb_object_storage_access_keys.all", tfjsonpath.New("access_keys").AtSliceIndex(0), knownvalue.ObjectExact(map[string]knownvalue.Check{
					"access_key_id": knownvalue.NotNull(), "object_storage_id": knownvalue.NotNull(),
					"created_at": knownvalue.Null(), "description": knownvalue.Null(),
				})),
			},
		}},
	})
}
