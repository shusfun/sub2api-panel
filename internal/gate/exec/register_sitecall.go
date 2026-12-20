package exec

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/gate/exec/sitecall"
)

// Deps carries the local Sub2API target and credentials used by sitecall executors.
// No other executor files exist on this branch; reconcile with any shared Deps struct
// when integrating alongside other Gate executor tasks.
type Deps struct {
	OfficialBaseURL string
	AdminAPIKey     string
	HTTPClient      *http.Client
	Registry        *sitecall.Registry
	Logger          *slog.Logger
}

// RegisterSiteCall registers the allowlisted "site.query" and "site.mutate"
// executors on reg. It never panics; misconfigured base URLs fail closed at call time.
func RegisterSiteCall(reg *gate.ExecutorRegistry, deps Deps) {
	if reg == nil {
		return
	}
	client, err := sitecall.NewClient(sitecall.Config{
		BaseURL:     deps.OfficialBaseURL,
		AdminAPIKey: deps.AdminAPIKey,
		HTTPClient:  deps.HTTPClient,
		Registry:    deps.Registry,
		Logger:      deps.Logger,
	})
	if err != nil {
		failExec := func(context.Context, fleetproto.CommandEnvelope) (json.RawMessage, error) {
			return nil, err
		}
		reg.Register(fleetproto.CommandSiteQuery, failExec)
		reg.Register(fleetproto.CommandSiteMutate, failExec)
		return
	}
	reg.Register(fleetproto.CommandSiteQuery, client.ExecuteQuery)
	reg.Register(fleetproto.CommandSiteMutate, client.ExecuteMutate)
}
