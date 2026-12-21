package gatehub

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestPluginStageStoreSecurityAndBounds(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	store := newPluginStageStore(t.TempDir(), func() time.Time { return now })
	zipBytes := []byte("PK\x03\x04valid-plugin-payload")

	// Reject non-ZIP and invalid extension.
	if _, err := store.Put("dev-a", "op_12345678", "bad.zip", bytes.NewReader(zipBytes)); err == nil {
		t.Fatal("expected non-.s2plugin extension rejected")
	}
	if _, err := store.Put("dev-a", "op_12345678", "bad.s2plugin", bytes.NewReader([]byte("not-a-zip"))); err == nil {
		t.Fatal("expected non-ZIP magic rejected")
	}

	// Valid stage.
	rec, err := store.Put("dev-a", "op_12345678", "demo.s2plugin", bytes.NewReader(zipBytes))
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	if store.Len() != 1 {
		t.Fatalf("expected 1 staged item, got %d", store.Len())
	}

	hub := &Hub{pluginStages: store}
	callDownload := func(deviceID, stageID, opID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/gate/plugin-stages/"+stageID+"?op_id="+opID, nil)
		req.SetPathValue("id", stageID)
		ctx := context.WithValue(req.Context(), deviceCtxKey{}, &DeviceRecord{DeviceID: deviceID})
		w := httptest.NewRecorder()
		hub.HandlePluginStageDownload(w, req.WithContext(ctx))
		return w
	}

	// Wrong device -> 403.
	if w := callDownload("dev-b", rec.StageID, "op_12345678"); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong device, got %d", w.Code)
	}
	// Wrong op_id -> 403.
	if w := callDownload("dev-a", rec.StageID, "op_other999"); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong op_id, got %d", w.Code)
	}
	// Correct device + op_id -> 200 and file deleted on completion.
	w := callDownload("dev-a", rec.StageID, "op_12345678")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
	}
	body, _ := io.ReadAll(w.Result().Body)
	if !bytes.Equal(body, zipBytes) {
		t.Fatalf("downloaded bytes mismatch: %q", body)
	}
	if w.Header().Get("X-Plugin-SHA256") != rec.SHA256 {
		t.Fatalf("missing/wrong sha256 header: %q", w.Header().Get("X-Plugin-SHA256"))
	}
	if store.Len() != 0 {
		t.Fatalf("expected staged entry deleted after download, got %d", store.Len())
	}
	if _, err := os.Stat(rec.Path); !os.IsNotExist(err) {
		t.Fatalf("expected staged file removed from disk, got %v", err)
	}
	// Second download -> 404 (removed immediately after first consume).
	if w2 := callDownload("dev-a", rec.StageID, "op_12345678"); w2.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on replay after deletion, got %d", w2.Code)
	}

	// TTL expiry sweep.
	rec2, err := store.Put("dev-a", "op_expiring1", "exp.s2plugin", bytes.NewReader(zipBytes))
	if err != nil {
		t.Fatalf("Put rec2 failed: %v", err)
	}
	now = now.Add(PluginStageTTL + time.Second)
	if swept := store.SweepExpired(now); swept != 1 {
		t.Fatalf("expected 1 swept entry, got %d", swept)
	}
	if _, err := os.Stat(rec2.Path); !os.IsNotExist(err) {
		t.Fatalf("expected expired file deleted from disk, got %v", err)
	}
	// Empty sweep is a no-op.
	if swept := store.SweepExpired(now); swept != 0 {
		t.Fatalf("expected 0 swept on empty store, got %d", swept)
	}

	// Max entries bound.
	small := newPluginStageStore(t.TempDir(), func() time.Time { return now })
	small.maxEntries = 1
	if _, err := small.Put("dev-a", "op_limit_001", "a.s2plugin", bytes.NewReader(zipBytes)); err != nil {
		t.Fatalf("first put failed: %v", err)
	}
	if _, err := small.Put("dev-a", "op_limit_002", "b.s2plugin", bytes.NewReader(zipBytes)); err != ErrPluginStageLimit {
		t.Fatalf("expected ErrPluginStageLimit, got %v", err)
	}
}
