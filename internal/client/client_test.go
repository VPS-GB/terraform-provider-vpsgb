package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func noSleep(context.Context, time.Duration) error { return nil }

func TestDecodesDataAndPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer vgb_test" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Query().Get("token") != "" {
			t.Error("token must never be in the query string")
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a"},{"id":"b"}],"meta":{"pagination":{"next_cursor":"c2","total":3}}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "vgb_test", WithSleep(noSleep))
	var out []struct{ ID string }
	pg, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[1].ID != "b" {
		t.Fatalf("out = %+v", out)
	}
	if pg == nil || pg.NextCursor == nil || *pg.NextCursor != "c2" || pg.Total == nil || *pg.Total != 3 {
		t.Fatalf("pagination = %+v", pg)
	}
}

func TestErrorEnvelopeBecomesAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"code":"validation_failed","message":"bad","details":{"fields":[{"pointer":"/plan","code":"unknown","message":"unknown plan"}]},"request_id":"r1"}}`))
	}))
	defer srv.Close()

	_, err := New(srv.URL, "t", WithSleep(noSleep)).Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}, nil)
	ae, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err = %T %v", err, err)
	}
	if ae.Status != 422 || ae.Code != "validation_failed" || ae.RequestID != "r1" {
		t.Fatalf("ae = %+v", ae)
	}
	if fe := ae.FieldErrors(); len(fe) != 1 || fe[0].Pointer != "/plan" {
		t.Fatalf("fields = %+v", fe)
	}
	if !HasCode(err, "validation_failed") || IsNotFound(err) {
		t.Fatal("HasCode/IsNotFound wrong")
	}
}

func TestGetIsRetriedOn503ButPostWithoutKeyIsNot(t *testing.T) {
	var gets, posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if gets.Add(1) < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":"upstream_unavailable","message":"x"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
			return
		}
		posts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"upstream_unavailable","message":"x"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "t", WithSleep(noSleep))

	var out map[string]bool
	if _, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}, &out); err != nil || !out["ok"] {
		t.Fatalf("GET: %v %v", err, out)
	}
	if gets.Load() != 3 {
		t.Fatalf("gets = %d", gets.Load())
	}

	// A POST with no Idempotency-Key must never be retried: a retry after the
	// server already acted could place a second order.
	_, err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/x", Body: map[string]int{"a": 1}}, nil)
	if err == nil || posts.Load() != 1 {
		t.Fatalf("POST without key: err=%v posts=%d", err, posts.Load())
	}
}

func TestPostWithKeyIsRetriedWithTheSameKeyAndBody(t *testing.T) {
	var n atomic.Int32
	var keys []string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		raw, _ := json.Marshal(b)
		bodies = append(bodies, string(raw))
		if n.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"data":{"id":"VPSGB-VPS-1"}}`))
	}))
	defer srv.Close()

	var out struct{ ID string }
	_, err := New(srv.URL, "t", WithSleep(noSleep)).Do(context.Background(),
		Request{Method: http.MethodPost, Path: "/servers", Body: map[string]string{"plan": "x"}, IdempotencyKey: "k1"}, &out)
	if err != nil || out.ID != "VPSGB-VPS-1" {
		t.Fatalf("%v %+v", err, out)
	}
	if len(keys) != 2 || keys[0] != "k1" || keys[1] != "k1" || bodies[0] != bodies[1] {
		t.Fatalf("keys=%v bodies=%v", keys, bodies)
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	var waited []time.Duration
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"slow down"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "t", WithSleep(func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }))
	if _, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}, nil); err != nil {
		t.Fatal(err)
	}
	if len(waited) != 1 || waited[0] != 7*time.Second {
		t.Fatalf("waited = %v", waited)
	}
}

func TestNonJSONErrorIsStillAnAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<html>not found</html>`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "t", WithSleep(noSleep)).Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}, nil)
	if !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func Test524AndInProgressAreRetriedWithAKey(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 1:
			w.WriteHeader(524)
			_, _ = w.Write([]byte(`<html>A timeout occurred</html>`))
		case 2:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"request_in_progress","message":"still working"}}`))
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"data":{"id":"VPSGB-VPS-2"}}`))
		}
	}))
	defer srv.Close()
	var out struct{ ID string }
	_, err := New(srv.URL, "t", WithSleep(noSleep)).Do(context.Background(),
		Request{Method: http.MethodPost, Path: "/servers", Body: map[string]string{}, IdempotencyKey: "k"}, &out)
	if err != nil || out.ID != "VPSGB-VPS-2" || n.Load() != 3 {
		t.Fatalf("err=%v out=%+v n=%d", err, out, n.Load())
	}
}

func TestOtherConflictIsNotRetried(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"price_changed","message":"the price moved"}}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "t", WithSleep(noSleep)).Do(context.Background(),
		Request{Method: http.MethodPost, Path: "/servers", Body: map[string]string{}, IdempotencyKey: "k"}, nil)
	if !HasCode(err, "price_changed") || n.Load() != 1 {
		t.Fatalf("err=%v n=%d", err, n.Load())
	}
}

func TestListAllFollowsCursors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("limit = %q", r.URL.Query().Get("limit"))
		}
		switch r.URL.Query().Get("cursor") {
		case "":
			_, _ = w.Write([]byte(`{"data":[{"id":"a"}],"meta":{"pagination":{"next_cursor":"Y3Vy","total":null}}}`))
		case "Y3Vy":
			_, _ = w.Write([]byte(`{"data":[{"id":"b"}],"meta":{"pagination":{"next_cursor":null,"total":null}}}`))
		default:
			t.Errorf("cursor = %q", r.URL.Query().Get("cursor"))
		}
	}))
	defer srv.Close()
	var ids []string
	err := ListAll(context.Background(), New(srv.URL, "t", WithSleep(noSleep)), "/x", nil, func(p []struct{ ID string }) {
		for _, i := range p {
			ids = append(ids, i.ID)
		}
	})
	if err != nil || len(ids) != 2 || ids[1] != "b" {
		t.Fatalf("err=%v ids=%v", err, ids)
	}
}
