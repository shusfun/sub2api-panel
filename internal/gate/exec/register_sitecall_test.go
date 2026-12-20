package exec

import "testing"

func TestRegisterSiteCallNilRegistry(t *testing.T) {
	// Must safely no-op when registry is nil.
	RegisterSiteCall(nil, SiteCallDeps{OfficialBaseURL: "http://127.0.0.1:8080", AdminAPIKey: "test"})
}
