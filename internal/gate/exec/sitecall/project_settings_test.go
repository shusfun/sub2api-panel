package sitecall

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/fleetproto"
)

func TestPublicSettingsProjectionHandlesOversizedLogo(t *testing.T) {
	largeLogo := strings.Repeat("A", 400<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/settings/public" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-api-key") != "" {
			t.Errorf("NoAuth endpoint must not send x-api-key")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"site_name":"Big","site_logo":"data:image/png;base64,` + largeLogo + `","channel_monitor_enabled":true,"channel_monitor_mode":"v2","custom_menu_items":[{"label":"x"}],"nested":{"arr":[1,2,3]}}}`))
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"pool.settings.public"}`))
	if err != nil {
		t.Fatalf("expected projected public settings to succeed, got %v", err)
	}
	if len(res) > 256 {
		t.Fatalf("expected tiny projected payload, got %d bytes: %s", len(res), string(res))
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Enabled bool   `json:"channel_monitor_enabled"`
			Mode    string `json:"channel_monitor_mode"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res, &env); err != nil {
		t.Fatalf("unmarshal projected payload: %v (%s)", err, string(res))
	}
	if env.Code != 0 || !env.Data.Enabled || env.Data.Mode != "v2" {
		t.Fatalf("unexpected projected payload: %s", string(res))
	}
}

func TestPublicSettingsProjectionRejectsOversizedRawAndMalformedJSON(t *testing.T) {
	// Exceeds 4 MiB raw cap.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"site_logo":"` + strings.Repeat("B", (4<<20)+1024) + `"}}`))
	}))
	defer srv.Close()
	client, err := NewClient(Config{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteQuery, json.RawMessage(`{"endpoint_id":"pool.settings.public"}`))
	var scErr *Error
	if !errors.As(err, &scErr) || scErr.Code != ErrCodeResponseTooLarge {
		t.Fatalf("expected %s for oversized raw stream, got %v", ErrCodeResponseTooLarge, err)
	}

	// Empty, truncated, invalid, trailing token, deep nesting.
	badInputs := []string{
		`[]`,
		`{"code":0,"data":`,
		`{"code":0,"data":{"channel_monitor_enabled":"not-bool"}}`,
		`{"code":0,"data":{}} trailing`,
		`{"code":0,"data":{"x":` + strings.Repeat("{", 40) + strings.Repeat("}", 40) + `}}`,
	}
	for _, raw := range badInputs {
		if _, err := projectPublicMonitorSettings(strings.NewReader(raw)); err == nil {
			t.Errorf("expected error for malformed input %q", raw)
		}
	}
	// Empty stream resolves to {} cleanly without looping.
	got, err := projectPublicMonitorSettings(strings.NewReader(""))
	if err != nil || string(got) != "{}" {
		t.Fatalf("expected {} for empty input, got %q err=%v", string(got), err)
	}
}

func TestSystemSettingsUpdateProjectsAckWithOversizedLogo(t *testing.T) {
	largeLogo := strings.Repeat("C", 400<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"updated","data":{"site_logo":"` + largeLogo + `"}}`))
	}))
	defer srv.Close()
	client, err := NewClient(Config{BaseURL: srv.URL, AdminAPIKey: "sk-admin"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{"endpoint_id":"system.settings.update","body":{"site_name":"New"}}`))
	if err != nil {
		t.Fatalf("expected ack projection to succeed, got %v", err)
	}
	if string(res) != `{"code":0}` {
		t.Fatalf("expected compact ack {\"code\":0}, got %s", string(res))
	}
}

func TestMonitorEndpointsAndDisabledErrorMapping(t *testing.T) {
	ep, ok := DefaultRegistry().Lookup("pool.monitor.matrix")
	if !ok || ep.PathTemplate != "/api/v1/admin/channel-monitor-v2/matrix" {
		t.Fatalf("expected admin matrix endpoint, got ok=%v ep=%+v", ok, ep)
	}
	got := mapUpstreamError(403, []byte(`{"code":403,"message":"channel monitor feature is disabled","reason":"CHANNEL_MONITOR_DISABLED"}`))
	if got != ErrCodeChannelMonitorDisabled {
		t.Fatalf("expected %s, got %s", ErrCodeChannelMonitorDisabled, got)
	}
	if mapUpstreamError(403, []byte(`{"code":403,"message":"forbidden"}`)) != ErrCodeForbidden {
		t.Fatalf("generic 403 must remain %s", ErrCodeForbidden)
	}
}
