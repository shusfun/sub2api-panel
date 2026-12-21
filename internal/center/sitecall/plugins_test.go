package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPluginsMappersWhitelistAndValidation(t *testing.T) {
	reg := NewRegistry()
	RegisterPlugins(reg)

	rawList := json.RawMessage(`{
		"code": 0,
		"message": "ok",
		"data": [{
			"id": 42,
			"plugin_key": "openai.custom-transport",
			"name": "Custom Transport",
			"version": "1.2.3",
			"description": "demo",
			"author": "ops",
			"binary_sha256": "abc123",
			"signature_status": "trusted",
			"state": "enabled",
			"last_error": "",
			"installed_by": 99,
			"installed_at": "2026-12-01T00:00:00Z",
			"enabled_at": "2026-12-02T00:00:00Z",
			"updated_at": "2026-12-03T00:00:00Z",
			"manifest": {
				"schema_version": 1,
				"id": "openai.custom-transport",
				"name": "Custom Transport",
				"version": "1.2.3",
				"requires": {"sub2api": ">=0.2.22", "plugin_protocol": 1, "transport_api": 1, "ui_bridge": 1},
				"capabilities": [{"id": "openai.oauth.outbound_transport.v1", "platform": "openai", "account_type": "oauth"}],
				"runtimes": {"linux-amd64": {"path": "bin/plugin"}},
				"files": {"bin/plugin": "deadbeef"},
				"ui": {"entrypoint": "ui/index.html"}
			},
			"bindings": [{"id": 7, "plugin_id": 42, "capability": "openai.oauth.outbound_transport.v1", "platform": "openai", "account_type": "oauth", "enabled": true, "rollout_percent": 50}],
			"compatibility": {"compatible": true, "tested": true, "status": "compatible", "message": "ok", "current_sub2api_version": "0.2.30", "required_sub2api_version": ">=0.2.22", "recommended_sub2api_version": "0.2.30", "plugin_protocol": 1, "transport_api": 1, "ui_bridge": 1},
			"runtime_healthy": true,
			"runtime_message": "ready"
		}]
	}`)

	list, err := MapAs[GatewayPluginListView](reg, "plugins.list", rawList)
	if err != nil {
		t.Fatalf("plugins.list map error: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != "42" || list.Items[0].Bindings[0].ID != "7" || !list.Items[0].Manifest.HasUI {
		t.Fatalf("unexpected mapped list: %+v", list)
	}
	encoded, _ := json.Marshal(list)
	for _, forbidden := range []string{"installed_by", "runtimes", "deadbeef", `"files"`, "plugin_id"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("mapped plugin leaked forbidden field %q: %s", forbidden, encoded)
		}
	}

	// Test result strips status_json.
	testRes, err := MapAs[GatewayPluginTestView](reg, "plugins.test", json.RawMessage(`{"code":0,"data":{"success":true,"message":"connected","latency_ms":38,"status_json":"{\"secret\":\"leak\"}"}}`))
	if err != nil {
		t.Fatalf("plugins.test map error: %v", err)
	}
	tEncoded, _ := json.Marshal(testRes)
	if strings.Contains(string(tEncoded), "secret") || testRes.LatencyMS != 38 {
		t.Fatalf("unexpected test view: %s", tEncoded)
	}

	// UI session rejects non-plugin-ui paths.
	if _, err := reg.Map("plugins.ui_session", json.RawMessage(`{"code":0,"data":{"url":"https://evil.example/x","bridge_token":"t","ui_bridge_version":1,"expires_at":"2026-12-21T00:00:00Z"}}`)); err == nil {
		t.Fatal("expected external ui-session URL to be rejected")
	}
}
