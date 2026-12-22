package panelupdate

import (
	"context"
	"net/http"
)

type readyReply struct {
	Version string `json:"version"`
	Service string `json:"service"`
}

func isServeRole(service string) bool {
	return service == "standalone" || service == "center"
}

func checkReady(ctx context.Context, client *http.Client, address, version string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/internal/panel-ready", nil)
	if err != nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var result readyReply
	return res.StatusCode == http.StatusOK && readStrict(res.Body, 1024, &result) == nil &&
		result.Version == version && isServeRole(result.Service)
}
