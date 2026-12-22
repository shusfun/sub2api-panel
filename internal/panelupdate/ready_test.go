package panelupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCheckServeReadyAcceptsOnlyServeRoles(t *testing.T) {
	const wantVersion = "0.1.0-rc.21"
	cases := []struct {
		name    string
		service string
		version string
		status  int
		body    string
		want    bool
	}{
		{name: "standalone role", service: "standalone", version: wantVersion, status: http.StatusOK, want: true},
		{name: "center role", service: "center", version: wantVersion, status: http.StatusOK, want: true},
		{name: "legacy serve rejected", service: "serve", version: wantVersion, status: http.StatusOK, want: false},
		{name: "gate rejected", service: "gate", version: wantVersion, status: http.StatusOK, want: false},
		{name: "migrate rejected", service: "migrate", version: wantVersion, status: http.StatusOK, want: false},
		{name: "empty service rejected", service: "", version: wantVersion, status: http.StatusOK, want: false},
		{name: "uppercase standalone rejected", service: "STANDALONE", version: wantVersion, status: http.StatusOK, want: false},
		{name: "version mismatch rejected", service: "standalone", version: "0.1.0-rc.20", status: http.StatusOK, want: false},
		{name: "non-200 rejected", service: "standalone", version: wantVersion, status: http.StatusServiceUnavailable, want: false},
		{name: "malformed json rejected", status: http.StatusOK, body: "{", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/internal/panel-ready" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if tc.body != "" {
					_, _ = w.Write([]byte(tc.body))
					return
				}
				_, _ = w.Write([]byte(`{"version":"` + tc.version + `","service":"` + tc.service + `"}`))
			}))
			defer srv.Close()

			u, err := url.Parse(srv.URL)
			if err != nil {
				t.Fatalf("parse server url: %v", err)
			}
			got := checkReady(context.Background(), srv.Client(), u.Host, wantVersion)
			if got != tc.want {
				t.Fatalf("checkReady(service=%q, version=%q, status=%d) = %v, want %v", tc.service, tc.version, tc.status, got, tc.want)
			}
		})
	}
}
