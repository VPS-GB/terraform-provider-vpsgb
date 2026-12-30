package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/vps-gb/terraform-provider-vpsgb/internal/client"
)

// The catalogue unit tests answer with JSON captured from a test instance
// of the API.
// open/ is with every product orderable, closed/ with some of them not. Nothing in testdata/catalogue was written by hand.

const testToken = "vgb_abcdefghijklmnop_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func capture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "catalogue", name))
	if err != nil {
		t.Fatalf("missing captured fixture: %v", err)
	}
	return string(b)
}

// captured answers with one captured page; it fails the test if the provider
// sends a query the capture was not taken with (limit=100, no cursor).
func captured(t *testing.T, name string) http.HandlerFunc {
	body := capture(t, name)
	return func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("limit") != "100" || q.Has("cursor") {
			t.Errorf("%s: unexpected query %q", r.URL.Path, r.URL.RawQuery)
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(body))
	}
}

// capturedPages answers a cursor-paged list from captured pages: no cursor is
// the first page, and each page's next_cursor leads to the next one.
func capturedPages(t *testing.T, names ...string) http.HandlerFunc {
	byCursor := map[string]string{}
	cursor := ""
	for _, n := range names {
		body := capture(t, n)
		byCursor[cursor] = body
		var env struct {
			Meta struct {
				Pagination client.Pagination `json:"pagination"`
			} `json:"meta"`
		}
		if err := json.Unmarshal([]byte(body), &env); err != nil {
			t.Fatal(err)
		}
		if env.Meta.Pagination.NextCursor != nil {
			cursor = *env.Meta.Pagination.NextCursor
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := byCursor[r.URL.Query().Get("cursor")]
		if !ok || r.URL.Query().Get("limit") != "100" {
			t.Errorf("%s: no captured page for %q", r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(body))
	}
}

func capturedServerPlans(t *testing.T, gates string) []client.ServerPlan {
	t.Helper()
	var env struct {
		Data []client.ServerPlan `json:"data"`
	}
	if err := json.Unmarshal([]byte(capture(t, gates+"/server-plans.json")), &env); err != nil {
		t.Fatal(err)
	}
	return env.Data
}

func TestMoneyValue(t *testing.T) {
	month := "month"
	v := moneyValue(&client.Money{Amount: "5.00", Currency: "GBP", Period: &month})
	attrs := v.Attributes()
	if v.IsNull() || attrs["amount"].(types.String).ValueString() != "5.00" ||
		attrs["currency"].(types.String).ValueString() != "GBP" || attrs["period"].(types.String).ValueString() != "month" {
		t.Errorf("moneyValue = %v", v)
	}
	once := moneyValue(&client.Money{Amount: "19.99", Currency: "GBP"})
	if !once.Attributes()["period"].(types.String).IsNull() {
		t.Error("a one-off price must have a null period")
	}
	if !moneyValue(nil).IsNull() || !moneyValue(nil).Type(context.Background()).Equal(moneyObjectType()) {
		t.Error("an unpriced item must be a null money object of the money type, not 0.00")
	}
}
