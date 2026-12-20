package fleetproto

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSiteCallCommandKindsAndParams(t *testing.T) {
	if !ValidCommandKind(CommandSiteQuery) || CommandSiteQuery != "site.query" {
		t.Fatalf("expected site.query registered as valid command kind")
	}
	if !ValidCommandKind(CommandSiteMutate) || CommandSiteMutate != "site.mutate" {
		t.Fatalf("expected site.mutate registered as valid command kind")
	}

	valid := []SiteCallParams{
		{EndpointID: "settings.get"},
		{EndpointID: "health.get"},
		{EndpointID: "redeem.list", Query: map[string]string{"page": "1", "page_size": "20"}},
		{EndpointID: "users.balance_adjust", PathParams: map[string]string{"id": "42"}, Body: json.RawMessage(`{"amount":100}`)},
	}
	for _, p := range valid {
		if err := p.Validate(); err != nil {
			t.Errorf("expected valid params %+v, got %v", p, err)
		}
	}

	invalidIDs := []string{
		"",
		" settings.get",
		"settings.get ",
		"/api/v1/admin/settings",
		"../etc/passwd",
		"a..b",
		"settings.get?x=1",
		"settings.get#frag",
		"Settings.Get",
		"settings.%2e",
		"settings.",
		".settings",
		strings.Repeat("a", MaxSiteCallEndpointIDLen+1),
	}
	for _, id := range invalidIDs {
		if err := (SiteCallParams{EndpointID: id}).Validate(); err == nil {
			t.Errorf("expected endpoint_id %q rejected", id)
		}
	}

	badBody := SiteCallParams{EndpointID: "settings.get", Body: json.RawMessage(`{invalid`)}
	if err := badBody.Validate(); err == nil {
		t.Fatal("expected invalid JSON body rejected")
	}
}
