package sitecall

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/internal/fleetproto"
)

func TestUsersBalanceMicrosTransform(t *testing.T) {
	var lastPath string
	var lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":0,"data":{"id":7,"email":"u@example.com","balance":12.345678}}`))
	}))
	defer srv.Close()

	client, _ := newTestClient(t, srv.URL, "secret-key", DefaultRegistry())

	// users.balance.adjust converts exact int64 balance_micros -> official decimal balance.
	_, err := client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{
		"endpoint_id": "users.balance.adjust",
		"path_params": {"id": "7"},
		"body": {"balance_micros": 12345678, "operation": "add", "notes": "topup"}
	}`))
	if err != nil {
		t.Fatalf("adjust failed: %v", err)
	}
	if lastPath != "/api/v1/admin/users/7/balance" {
		t.Fatalf("unexpected path %q", lastPath)
	}
	if !strings.Contains(lastBody, `"balance":12.345678`) || strings.Contains(lastBody, "balance_micros") {
		t.Fatalf("unexpected transformed body: %s", lastBody)
	}

	// users.balance.adjust allows 0 for operation=set.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{
		"endpoint_id": "users.balance.adjust",
		"path_params": {"id": "7"},
		"body": {"balance_micros": 0, "operation": "set"}
	}`))
	if err != nil {
		t.Fatalf("set 0 failed: %v", err)
	}
	if !strings.Contains(lastBody, `"balance":0`) {
		t.Fatalf("unexpected set-zero body: %s", lastBody)
	}

	// Invalid bodies rejected before hitting upstream.
	badBodies := []string{
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance":12.5,"operation":"add"}}`,
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance_micros":12.5,"operation":"add"}}`,
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance_micros":"123","operation":"add"}}`,
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance_micros":0,"operation":"add"}}`,
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance_micros":-1,"operation":"set"}}`,
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance_micros":1000000000001,"operation":"add"}}`,
		`{"endpoint_id":"users.balance.adjust","path_params":{"id":"7"},"body":{"balance_micros":100,"operation":"bogus"}}`,
		`{"endpoint_id":"users.create","body":{"email":"a@b.com","password":"secret","balance_micros":1.5}}`,
		`{"endpoint_id":"users.create","body":{"email":"a@b.com","password":"secret","balance_micros":-10}}`,
		`{"endpoint_id":"users.create","body":{"email":"a@b.com","password":"secret","balance_micros":1000000000001}}`,
	}
	for _, raw := range badBodies {
		_, err := client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(raw))
		var se *Error
		if !errors.As(err, &se) || se.Code != ErrCodeInvalidBody {
			t.Errorf("expected %s for %s, got %v", ErrCodeInvalidBody, raw, err)
		}
	}

	// users.create converts optional balance_micros -> balance and strips legacy balance.
	_, err = client.Execute(context.Background(), fleetproto.CommandSiteMutate, json.RawMessage(`{
		"endpoint_id": "users.create",
		"body": {"email": "a@b.com", "password": "secret", "balance_micros": 5000000}
	}`))
	if err != nil {
		t.Fatalf("users.create failed: %v", err)
	}
	if !strings.Contains(lastBody, `"balance":5`) || strings.Contains(lastBody, "balance_micros") {
		t.Fatalf("unexpected users.create body: %s", lastBody)
	}
}
