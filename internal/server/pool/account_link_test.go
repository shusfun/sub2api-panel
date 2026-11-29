package pool

import "testing"

func TestNormalizeAccountLink(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"/console", "/console"},
		{" /panel/token?tab=1 ", "/panel/token?tab=1"},
		{"https://routex.best/console", "https://routex.best/console"},
		{"http://127.0.0.1:8080/admin", "http://127.0.0.1:8080/admin"},
	}
	for _, tc := range valid {
		got, err := normalizeAccountLink(tc.in)
		if err != nil {
			t.Fatalf("normalizeAccountLink(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("normalizeAccountLink(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"javascript:alert(1)",
		"data:text/html,hi",
		"//evil.example.com/phish",
		"/foo\\bar",
		"routex.best/console",
		"https://",
		"https://routex.best/\nfoo",
	}
	for _, in := range invalid {
		if got, err := normalizeAccountLink(in); err == nil {
			t.Fatalf("normalizeAccountLink(%q) = %q, want error", in, got)
		}
	}
}
