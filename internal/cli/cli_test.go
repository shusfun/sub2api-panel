package cli

import (
	"testing"

	"sub2api-panel/internal/server/core"
)

func TestValidateRoleOrigins(t *testing.T) {
	t.Run("standalone allows loopback official and no distinctness constraint", func(t *testing.T) {
		cases := []struct {
			name        string
			origin      string
			official    string
			wantURL     string
			expectError bool
		}{
			{"https origin with http 127.0.0.1", "https://site.example.com", "http://127.0.0.1:8080", "http://127.0.0.1:8080", false},
			{"https origin with trailing slash localhost", "https://site.example.com", "http://localhost:8080/", "http://localhost:8080", false},
			{"https origin with https ipv6 loopback", "https://site.example.com", "https://[::1]:8443", "https://[::1]:8443", false},
			{"identical origin and official allowed when loopback https", "https://127.0.0.1:8443", "https://127.0.0.1:8443", "https://127.0.0.1:8443", false},
			{"http 127.0.0.1 origin allowed for local preview", "http://127.0.0.1:28741", "http://127.0.0.1:8080", "http://127.0.0.1:8080", false},
			{"http localhost origin allowed for local preview", "http://localhost:28741", "http://localhost:8080", "http://localhost:8080", false},
			{"reject empty official", "https://site.example.com", "", "", true},
			{"reject non-loopback official", "https://site.example.com", "https://official.example.com", "", true},
			{"reject official with path", "https://site.example.com", "http://127.0.0.1:8080/api", "", true},
			{"reject non-https panel origin", "http://site.example.com", "http://127.0.0.1:8080", "", true},
			{"reject non-loopback private http origin", "http://192.168.1.10:28741", "http://127.0.0.1:8080", "", true},
			{"reject 0.0.0.0 http origin", "http://0.0.0.0:28741", "http://127.0.0.1:8080", "", true},
			{"reject empty panel origin", "", "http://127.0.0.1:8080", "", true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				role, got, err := validateRoleOrigins("standalone", tc.origin, tc.official)
				if tc.expectError {
					if err == nil {
						t.Fatalf("expected error, got role=%q url=%q", role, got)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if role != core.DeployRoleStandalone || got != tc.wantURL {
					t.Fatalf("got (%q, %q), want (%q, %q)", role, got, core.DeployRoleStandalone, tc.wantURL)
				}
			})
		}
	})

	t.Run("center requires distinct HTTPS origins", func(t *testing.T) {
		role, got, err := validateRoleOrigins("center", "https://panel.example.com", "https://official.example.com")
		if err != nil || role != core.DeployRoleCenter || got != "https://official.example.com" {
			t.Fatalf("unexpected center result: role=%q url=%q err=%v", role, got, err)
		}
		for _, tc := range []struct {
			name     string
			origin   string
			official string
		}{
			{"same origin rejected", "https://same.example.com", "https://same.example.com"},
			{"http official rejected", "https://panel.example.com", "http://127.0.0.1:8080"},
			{"http origin rejected", "http://panel.example.com", "https://official.example.com"},
			{"empty official rejected", "https://panel.example.com", ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, _, err := validateRoleOrigins("center", tc.origin, tc.official); err == nil {
					t.Fatalf("expected error for center (%q, %q)", tc.origin, tc.official)
				}
			})
		}
	})
}
