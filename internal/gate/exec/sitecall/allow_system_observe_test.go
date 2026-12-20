package sitecall

import (
	"testing"

	"sub2api-panel/internal/fleetproto"
)

func TestSystemObserveAllowlistRegistered(t *testing.T) {
	reg := DefaultRegistry()
	cases := []struct {
		id   string
		kind fleetproto.CommandKind
	}{
		{"system.settings.get", fleetproto.CommandSiteQuery},
		{"system.settings.update", fleetproto.CommandSiteMutate},
		{"system.settings.blacklist.get", fleetproto.CommandSiteQuery},
		{"system.settings.web_search.update", fleetproto.CommandSiteMutate},
		{"system.mail.templates.get", fleetproto.CommandSiteQuery},
		{"system.mail.templates.save", fleetproto.CommandSiteMutate},
		{"system.access_keys.list", fleetproto.CommandSiteQuery},
		{"system.access_keys.create", fleetproto.CommandSiteMutate},
		{"system.compliance.get", fleetproto.CommandSiteQuery},
		{"system.compliance.accept", fleetproto.CommandSiteMutate},
		{"system.backups.list", fleetproto.CommandSiteQuery},
		{"system.backups.create", fleetproto.CommandSiteMutate},
		{"system.backups.image_storage.get", fleetproto.CommandSiteQuery},
		{"system.announcements.list", fleetproto.CommandSiteQuery},
		{"system.promo_codes.list", fleetproto.CommandSiteQuery},
		{"system.promo_codes.create", fleetproto.CommandSiteMutate},
		{"system.risk.config.get", fleetproto.CommandSiteQuery},
		{"system.risk.config.update", fleetproto.CommandSiteMutate},
		{"system.prompt_audit.config.get", fleetproto.CommandSiteQuery},
		{"system.prompt_audit.config.update", fleetproto.CommandSiteMutate},
		{"observe.usage.cleanup.list", fleetproto.CommandSiteQuery},
		{"observe.usage.cleanup.create", fleetproto.CommandSiteMutate},
		{"observe.ops.requests.list", fleetproto.CommandSiteQuery},
		{"observe.ops.request_errors.resolve", fleetproto.CommandSiteMutate},
		{"observe.ops.alert_rules.create", fleetproto.CommandSiteMutate},
		{"observe.ops.advanced.update", fleetproto.CommandSiteMutate},
	}
	for _, tc := range cases {
		ep, ok := reg.Lookup(tc.id)
		if !ok {
			t.Fatalf("missing allowlisted endpoint %q", tc.id)
		}
		if ep.Kind != tc.kind {
			t.Fatalf("endpoint %q kind = %q, want %q", tc.id, ep.Kind, tc.kind)
		}
		if ep.NoAuth {
			t.Fatalf("admin endpoint %q must not set NoAuth=true", tc.id)
		}
	}
}
