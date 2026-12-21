package userproxy

import (
	"math"
	"net/http"
	"testing"
)

func TestUserProxyRejectsLegacyAndFloatMoneyRequests(t *testing.T) {
	env := newTestEnv(t, true, mockOfficialAll(t, true, true, nil))

	bad := []struct {
		method, path, body string
	}{
		{http.MethodPut, "/api/user/profile", `{"balance_notify_threshold":10}`},
		{http.MethodPut, "/api/user/profile", `{"balance_notify_threshold_micros":1.5}`},
		{http.MethodPut, "/api/user/profile", `{"balance_notify_threshold_micros":-1}`},
		{http.MethodPut, "/api/user/profile", `{"balance_notify_threshold_micros":"10"}`},
		{http.MethodPost, "/api/user/keys", `{"name":"k1","quota":10}`},
		{http.MethodPost, "/api/user/keys", `{"name":"k1","rate_limit_5h":5}`},
		{http.MethodPost, "/api/user/keys", `{"name":"k1","quota_micros":1.5}`},
		{http.MethodPost, "/api/user/keys", `{"name":"k1","quota_micros":-1}`},
		{http.MethodPut, "/api/user/keys/101", `{"name":"k1","rate_limit_1d":10}`},
		{http.MethodPut, "/api/user/keys/101", `{"name":"k1","rate_limit_7d_micros":2.5}`},
	}
	for _, tc := range bad {
		rr := env.do(tc.method, tc.path, tc.body, true)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s %s body=%s expected 400, got %d (%s)", tc.method, tc.path, tc.body, rr.Code, rr.Body.String())
		}
	}
}

func TestMoneyToMicrosRejectsDirtyValues(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e18, -1e18} {
		if _, err := moneyToMicros(v); err == nil {
			t.Fatalf("expected error for v=%v", v)
		}
	}
	if _, err := moneyPtrToMicros(nil); err != nil {
		t.Fatalf("nil pointer should succeed: %v", err)
	}
	bad := math.NaN()
	if _, err := moneyPtrToMicros(&bad); err == nil {
		t.Fatalf("expected error for NaN pointer")
	}
}
