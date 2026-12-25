package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// #65:按 subscription-service 响应里的 has_active 判定,不再 200 一律当有订阅。
func TestGetUserSubscriptionReadsHasActive(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   bool
		wantSt string
	}{
		{"active", 200, `{"has_active":true,"subscription_id":"s1","status":"active","plan_tier":"residential"}`, true, "active"},
		{"expired_200", 200, `{"has_active":false,"subscription_id":"s1","status":"expired"}`, false, "expired"},
		{"cancelled_200", 200, `{"has_active":false,"subscription_id":"s1","status":"cancelled"}`, false, "cancelled"},
		{"legacy_no_field_keeps_old_behavior", 200, `{"subscription_id":"s1","status":"active"}`, true, "active"},
		{"not_found", 404, `{"has_active":false}`, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Internal-Secret") != "k" {
					t.Errorf("missing internal secret header")
				}
				if r.URL.Path != "/api/internal/users/u1/active/otun/vpn" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			got, err := NewSubscriptionClient(srv.URL, "k").GetUserVPNSubscription(context.Background(), "u1")
			if err != nil {
				t.Fatal(err)
			}
			if got.HasActive != c.want || got.Status != c.wantSt {
				t.Fatalf("got HasActive=%v Status=%q, want %v %q", got.HasActive, got.Status, c.want, c.wantSt)
			}
		})
	}
}
