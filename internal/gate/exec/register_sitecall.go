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

// SiteCallDeps carries the local Sub2API target and credentials used by sitecall executors.
type SiteCallDeps struct {
	OfficialBaseURL  string
	AdminAPIKey      string
	HTTPClient       *http.Client
	Registry         *sitecall.Registry
	Logger           *slog.Logger
	FetchPluginStage sitecall.PluginStageFetcher
}

// RegisterSiteCall registers the allowlisted "site.query" and "site.mutate"
// executors on reg. It never panics; misconfigured base URLs fail closed at call time.
func RegisterSiteCall(reg *gate.ExecutorRegistry, deps SiteCallDeps) {
	if reg == nil {
		return
	}
	client, err := sitecall.NewClient(sitecall.Config{
		BaseURL:          deps.OfficialBaseURL,
		AdminAPIKey:      deps.AdminAPIKey,
		HTTPClient:       deps.HTTPClient,
		Registry:         deps.Registry,
		Logger:           deps.Logger,
		FetchPluginStage: deps.FetchPluginStage,
	})
	if err != nil {
		failExec := func(context.Context, fleetproto.CommandEnvelope) (json.RawMessage, error) {
			return nil, newCmdError(errCodeCapabilityUnavailable, "sitecall client is not configured: "+err.Error(), false)
		}
		reg.Register(fleetproto.CommandSiteQuery, failExec)
		reg.Register(fleetproto.CommandSiteMutate, failExec)
		return
	}
	if deps.AdminAPIKey == "" {
		failExec := func(context.Context, fleetproto.CommandEnvelope) (json.RawMessage, error) {
			return nil, newCmdError(errCodeCapabilityUnavailable, "site admin api key is not configured", false)
		}
		reg.Register(fleetproto.CommandSiteQuery, failExec)
		reg.Register(fleetproto.CommandSiteMutate, failExec)
		return
	}
	reg.Register(fleetproto.CommandSiteQuery, client.ExecuteQuery)
	reg.Register(fleetproto.CommandSiteMutate, client.ExecuteMutate)
}
