package system

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/ent"
	gatesitecall "sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestDataManagementAuthAndValidation(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeSystemSiteDriver{sites: map[string]int64{"site-alpha": 1}}))
	h := &handler{s: &core.Server{Origin: "http://127.0.0.1:28741", DataDir: t.TempDir(), Database: db}}

	viewer := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       10,
			Email:    "viewer@example.com",
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}
	owner := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@example.com",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}

	// All 17 data-management endpoints must be registered on Gate allowlist.
	reg := gatesitecall.DefaultRegistry()
	for _, id := range []string{
		"system.dm.agent.health",
		"system.dm.config.get",
		"system.dm.config.update",
		"system.dm.sources.list",
		"system.dm.sources.create",
		"system.dm.sources.update",
		"system.dm.sources.delete",
		"system.dm.sources.activate",
		"system.dm.s3.test",
		"system.dm.s3.list",
		"system.dm.s3.create",
		"system.dm.s3.update",
		"system.dm.s3.delete",
		"system.dm.s3.activate",
		"system.dm.backups.create",
		"system.dm.backups.list",
		"system.dm.backups.get",
	} {
		if _, ok := reg.Lookup(id); !ok {
			t.Errorf("missing gate sitecall endpoint %q", id)
		}
	}

	// Viewer must receive exact 403 forbidden on every write endpoint.
	writeReq := func(method, target, body string) *http.Request {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	assertHTTPProblem(t, h.dmUpdateConfig(httptest.NewRecorder(), writeReq(http.MethodPut, "/api/admin/data-management/config?site_key=site-alpha", `{}`), viewer), http.StatusForbidden, "not_allowed")
	rSrc := writeReq(http.MethodPost, "/api/admin/data-management/sources/postgres/profiles?site_key=site-alpha", `{}`)
	rSrc.SetPathValue("source_type", "postgres")
	assertHTTPProblem(t, h.dmCreateSourceProfile(httptest.NewRecorder(), rSrc, viewer), http.StatusForbidden, "not_allowed")
	assertHTTPProblem(t, h.dmCreateS3Profile(httptest.NewRecorder(), writeReq(http.MethodPost, "/api/admin/data-management/s3/profiles?site_key=site-alpha", `{}`), viewer), http.StatusForbidden, "not_allowed")
	assertHTTPProblem(t, h.dmTestS3(httptest.NewRecorder(), writeReq(http.MethodPost, "/api/admin/data-management/s3/test?site_key=site-alpha", `{}`), viewer), http.StatusForbidden, "not_allowed")
	assertHTTPProblem(t, h.dmCreateBackupJob(httptest.NewRecorder(), writeReq(http.MethodPost, "/api/admin/data-management/backups?site_key=site-alpha", `{}`), viewer), http.StatusForbidden, "not_allowed")

	// Owner validation rejects invalid source_type, profile_id traversal, and bad backup_type.
	badSrc := httptest.NewRequest(http.MethodGet, "/api/admin/data-management/sources/mysql/profiles?site_key=site-alpha", nil)
	badSrc.SetPathValue("source_type", "mysql")
	assertHTTPProblem(t, h.dmListSourceProfiles(httptest.NewRecorder(), badSrc, owner), http.StatusBadRequest, "invalid_input")

	badProf := writeReq(http.MethodDelete, "/api/admin/data-management/s3/profiles/bad?site_key=site-alpha", "")
	badProf.SetPathValue("profile_id", "../etc")
	assertHTTPProblem(t, h.dmDeleteS3Profile(httptest.NewRecorder(), badProf, owner), http.StatusBadRequest, "invalid_input")

	badJob := writeReq(http.MethodPost, "/api/admin/data-management/backups?site_key=site-alpha", `{"backup_type":"mysql"}`)
	assertHTTPProblem(t, h.dmCreateBackupJob(httptest.NewRecorder(), badJob, owner), http.StatusBadRequest, "invalid_input")

	badList := httptest.NewRequest(http.MethodGet, "/api/admin/data-management/backups?site_key=site-alpha&page_size=500", nil)
	assertHTTPProblem(t, h.dmListBackupJobs(httptest.NewRecorder(), badList, owner), http.StatusBadRequest, "invalid_input")

	badListType := httptest.NewRequest(http.MethodGet, "/api/admin/data-management/backups?site_key=site-alpha&backup_type=invalid", nil)
	assertHTTPProblem(t, h.dmListBackupJobs(httptest.NewRecorder(), badListType, owner), http.StatusBadRequest, "invalid_input")

	badOpID := writeReq(http.MethodPost, "/api/admin/data-management/backups?site_key=site-alpha", `{"backup_type":"full","operation_id":"short"}`)
	assertHTTPProblem(t, h.dmCreateBackupJob(httptest.NewRecorder(), badOpID, owner), http.StatusBadRequest, "invalid_input")
}
