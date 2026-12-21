package sitecall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/fleetproto"
)

func TestRedactAndMergePluginConfigNestedAndArrays(t *testing.T) {
	raw := json.RawMessage(`{
		"endpoint": "https://api.example.com",
		"api_key": "sk-live-secret-1",
		"empty_token": "",
		"plugin_key": "my.plugin",
		"auth": {
			"client_secret": "cs-xyz",
			"mode": "oauth"
		},
		"headers": [
			{"name": "Authorization", "value": "Bearer jwt-123"},
			{"name": "X-Custom", "value": "plain-ok"}
		],
		"profiles": [
			{"label": "primary", "webhook_secret": "whsec-1", "custom_pin": "9988"},
			{"label": "backup", "webhook_secret": "whsec-2", "custom_pin": ""}
		],
		"config_schema": {
			"properties": {
				"profiles": {
					"items": {
						"properties": {
							"custom_pin": {"type": "string", "x-sensitive": true}
						}
					}
				}
			}
		}
	}`)

	redacted, err := RedactPluginConfig(raw, nil)
	if err != nil {
		t.Fatalf("RedactPluginConfig error: %v", err)
	}
	encoded, _ := json.Marshal(redacted)
	text := string(encoded)
	for _, leak := range []string{"sk-live-secret-1", "cs-xyz", "jwt-123", "whsec-1", "whsec-2", "9988"} {
		if strings.Contains(text, leak) {
			t.Fatalf("redacted config leaked secret %q: %s", leak, text)
		}
	}
	if redacted.Config["endpoint"] != "https://api.example.com" {
		t.Fatalf("non-secret endpoint mutated: %v", redacted.Config["endpoint"])
	}
	if redacted.Config["plugin_key"] != "my.plugin" {
		t.Fatalf("structural plugin_key should stay readable, got: %v", redacted.Config["plugin_key"])
	}
	if redacted.Config["api_key"] != PluginSecretMask {
		t.Fatalf("expected api_key masked, got: %v", redacted.Config["api_key"])
	}
	if redacted.Config["empty_token"] != "" {
		t.Fatalf("expected empty_token to remain empty, got: %v", redacted.Config["empty_token"])
	}
	headers := redacted.Config["headers"].([]any)
	h0 := headers[0].(map[string]any)
	h1 := headers[1].(map[string]any)
	if h0["value"] != PluginSecretMask {
		t.Fatalf("expected Authorization header masked, got %v", h0["value"])
	}
	if h1["value"] != "plain-ok" {
		t.Fatalf("expected X-Custom header kept, got %v", h1["value"])
	}
	profiles := redacted.Config["profiles"].([]any)
	if profiles[0].(map[string]any)["custom_pin"] != PluginSecretMask {
		t.Fatalf("expected schema-flagged custom_pin masked, got %v", profiles[0].(map[string]any)["custom_pin"])
	}
	if profiles[1].(map[string]any)["custom_pin"] != "" {
		t.Fatalf("expected empty schema-flagged custom_pin kept empty, got %v", profiles[1].(map[string]any)["custom_pin"])
	}

	// Verify configured_fields records only non-empty masked paths.
	configured := strings.Join(redacted.ConfiguredFields, ",")
	for _, want := range []string{"api_key", "auth.client_secret", "headers[0].value", "profiles[0].webhook_secret", "profiles[1].webhook_secret", "profiles[0].custom_pin"} {
		if !strings.Contains(configured, want) {
			t.Fatalf("expected %q in configured_fields %v", want, redacted.ConfiguredFields)
		}
	}
	if strings.Contains(configured, "empty_token") || strings.Contains(configured, "profiles[1].custom_pin") {
		t.Fatalf("empty secrets must not appear in configured_fields: %v", redacted.ConfiguredFields)
	}

	// Merge: keep masked secrets, replace api_key, clear profiles[0].webhook_secret.
	incoming := json.RawMessage(`{
		"endpoint": "https://api2.example.com",
		"api_key": "sk-new-value",
		"empty_token": "",
		"plugin_key": "my.plugin",
		"auth": {
			"client_secret": "` + PluginSecretMask + `",
			"mode": "oauth"
		},
		"headers": [
			{"name": "Authorization", "value": "` + PluginSecretMask + `"},
			{"name": "X-Custom", "value": "plain-updated"}
		],
		"profiles": [
			{"label": "primary", "webhook_secret": "", "custom_pin": "` + PluginSecretMask + `"},
			{"label": "backup", "webhook_secret": "` + PluginSecretMask + `", "custom_pin": "1111"}
		]
	}`)
	mergedRaw, err := MergePluginConfig(raw, incoming)
	if err != nil {
		t.Fatalf("MergePluginConfig error: %v", err)
	}
	var merged map[string]any
	if err := json.Unmarshal(mergedRaw, &merged); err != nil {
		t.Fatalf("unmarshal merged: %v", err)
	}
	if merged["api_key"] != "sk-new-value" {
		t.Fatalf("expected api_key updated, got %v", merged["api_key"])
	}
	if merged["auth"].(map[string]any)["client_secret"] != "cs-xyz" {
		t.Fatalf("expected auth.client_secret preserved, got %v", merged["auth"])
	}
	mh := merged["headers"].([]any)
	if mh[0].(map[string]any)["value"] != "Bearer jwt-123" || mh[1].(map[string]any)["value"] != "plain-updated" {
		t.Fatalf("unexpected merged headers: %v", mh)
	}
	mp := merged["profiles"].([]any)
	if mp[0].(map[string]any)["webhook_secret"] != "" {
		t.Fatalf("expected cleared webhook_secret, got %v", mp[0])
	}
	if mp[0].(map[string]any)["custom_pin"] != "9988" {
		t.Fatalf("expected custom_pin preserved, got %v", mp[0])
	}
	if mp[1].(map[string]any)["webhook_secret"] != "whsec-2" || mp[1].(map[string]any)["custom_pin"] != "1111" {
		t.Fatalf("unexpected backup profile: %v", mp[1])
	}
}

func TestPluginConfigRawJSONAndMultipartUpload(t *testing.T) {
	storedConfig := []byte(`{"endpoint":"https://ok.test","api_key":"secret-original","timeout_ms":5000}`)
	var gotMultipartFilename string
	var gotMultipartBytes []byte
	var gotMethod string
	var gotPUTBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "local-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch {
		case r.URL.Path == "/api/v1/admin/plugins/7/config" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(storedConfig)
		case r.URL.Path == "/api/v1/admin/plugins/7/config" && r.Method == http.MethodPut:
			gotMethod = r.Method
			gotPUTBody, _ = io.ReadAll(r.Body)
			storedConfig = gotPUTBody
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(storedConfig)
		case r.URL.Path == "/api/v1/admin/plugins/upload" && r.Method == http.MethodPost:
			file, header, err := r.FormFile("plugin")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer file.Close()
			gotMultipartFilename = header.Filename
			gotMultipartBytes, _ = io.ReadAll(file)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"id":9,"plugin_key":"demo.upload","name":"Demo","version":"1.0.0","state":"disabled","signature_status":"unsigned","manifest":{"schema_version":1,"id":"demo.upload","name":"Demo","version":"1.0.0","requires":{"sub2api":">=0.2.22","plugin_protocol":1,"transport_api":1,"ui_bridge":1},"capabilities":[],"ui":{"entrypoint":""}},"bindings":[],"compatibility":{"compatible":true,"tested":true,"status":"compatible","message":"ok","current_sub2api_version":"0.2.30","required_sub2api_version":">=0.2.22","recommended_sub2api_version":"","plugin_protocol":1,"transport_api":1,"ui_bridge":1},"runtime_healthy":false,"runtime_message":""}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	archiveData := []byte("PK\x03\x04dummy-s2plugin-archive")
	sum := sha256.Sum256(archiveData)
	sumHex := hex.EncodeToString(sum[:])

	reg := NewRegistry()
	RegisterPlugins(reg)
	client, err := NewClient(Config{
		BaseURL:     srv.URL,
		AdminAPIKey: "local-key",
		Registry:    reg,
		FetchPluginStage: func(_ context.Context, stageID, opID string) (PluginStageBlob, error) {
			if stageID == "stage_bad" {
				return PluginStageBlob{Filename: "bad.s2plugin", Data: []byte("PK\x03\x04tampered"), SHA256: sumHex}, nil
			}
			return PluginStageBlob{Filename: "demo.s2plugin", Data: archiveData, SHA256: sumHex}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewClient error: %v", err)
	}

	// GET raw JSON config (no {code,data} envelope) -> redacted.
	getRaw, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, mustMarshal(t, fleetproto.SiteCallParams{
		EndpointID: "plugins.config.get",
		PathParams: map[string]string{"id": "7"},
	}))
	if err != nil {
		t.Fatalf("plugins.config.get failed: %v", err)
	}
	if strings.Contains(string(getRaw), "secret-original") {
		t.Fatalf("plugins.config.get leaked secret: %s", getRaw)
	}
	if !strings.Contains(string(getRaw), PluginSecretMask) {
		t.Fatalf("plugins.config.get missing mask: %s", getRaw)
	}

	// PUT keeps masked api_key intact on official backend and returns redacted view.
	putRaw, err := client.Execute(context.Background(), fleetproto.CommandSiteMutate, mustMarshal(t, fleetproto.SiteCallParams{
		EndpointID: "plugins.config.update",
		PathParams: map[string]string{"id": "7"},
		Body:       json.RawMessage(`{"config":{"endpoint":"https://updated.test","api_key":"` + PluginSecretMask + `","timeout_ms":9000}}`),
	}))
	if err != nil {
		t.Fatalf("plugins.config.update failed: %v", err)
	}
	if gotMethod != http.MethodPut || !strings.Contains(string(gotPUTBody), "secret-original") {
		t.Fatalf("expected PUT to preserve secret-original, got %s %s", gotMethod, gotPUTBody)
	}
	if strings.Contains(string(putRaw), "secret-original") {
		t.Fatalf("plugins.config.update response leaked secret: %s", putRaw)
	}

	// Multipart upload success.
	upRaw, err := client.Execute(context.Background(), fleetproto.CommandSiteMutate, mustMarshal(t, fleetproto.SiteCallParams{
		EndpointID: "plugins.upload",
		Body:       mustMarshal(t, pluginUploadCmdPayload{StageID: "stage_ok", SHA256: sumHex, Size: int64(len(archiveData)), Filename: "demo.s2plugin"}),
	}))
	if err != nil {
		t.Fatalf("plugins.upload failed: %v", err)
	}
	if gotMultipartFilename != "demo.s2plugin" || string(gotMultipartBytes) != string(archiveData) {
		t.Fatalf("unexpected multipart upload: name=%q len=%d", gotMultipartFilename, len(gotMultipartBytes))
	}
	if !strings.Contains(string(upRaw), `"demo.upload"`) {
		t.Fatalf("unexpected upload response: %s", upRaw)
	}

	// Tampered download rejected by sha256 verification.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteMutate, mustMarshal(t, fleetproto.SiteCallParams{
		EndpointID: "plugins.upload",
		Body:       mustMarshal(t, pluginUploadCmdPayload{StageID: "stage_bad", SHA256: sumHex, Size: int64(len(archiveData)), Filename: "bad.s2plugin"}),
	}))
	if err == nil || !strings.Contains(err.Error(), ErrCodeStageHashMismatch) {
		t.Fatalf("expected hash mismatch error, got %v", err)
	}
}

func mustMarshal(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
