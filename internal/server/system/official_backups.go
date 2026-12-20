package system

import (
	"net/http"
	"net/url"
	"regexp"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const backupPath = "/admin/backups"

var backupIDPattern = regexp.MustCompile("^[0-9a-f]{8}$")

type BackupRow = sitecall.BackupRowView
type backupDownload = sitecall.BackupDownloadView
type backupStorage = sitecall.BackupStorageView
type backupSchedule = sitecall.BackupScheduleView

type backupStorageInput struct {
	backupStorage
	Secret string `json:"secret_access_key,omitempty"`
}

func (h *handler) backupRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api"+backupPath, false, h.backupList)
	h.s.Route(mux, "POST /api"+backupPath, false, h.backupCreate)
	h.s.Route(mux, "GET /api"+backupPath+"/s3-config", false, h.backupStorage)
	h.s.Route(mux, "PUT /api"+backupPath+"/s3-config", false, h.backupStorage)
	h.s.Route(mux, "POST /api"+backupPath+"/s3-config/test", false, h.backupStorage)
	h.s.Route(mux, "GET /api"+backupPath+"/schedule", false, h.backupSchedule)
	h.s.Route(mux, "PUT /api"+backupPath+"/schedule", false, h.backupSchedule)
	h.s.Route(mux, "DELETE /api"+backupPath+"/{id}", false, h.backupDelete)
	h.s.Route(mux, "POST /api"+backupPath+"/{id}/download-url", false, h.backupDownload)
	h.s.Route(mux, "POST /api"+backupPath+"/{id}/restore", false, h.backupRestore)
	h.imageStorageRoutes(mux)
}

type backupAuthorization struct {
	TOTP string `json:"totp"`
}

func (h *handler) backupStepUp(r *http.Request, a core.SessionAuth, auth backupAuthorization) error {
	return h.s.RequireOptionalStepUp(r, a, auth.TOTP)
}

func (h *handler) backupList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.BackupListView](h.s, r.Context(), siteID, "system.backups.list", nil, nil)
	if err != nil {
		return err
	}
	items, err := platform.ProjectList(data.Items, func(row BackupRow) (BackupRow, error) {
		return row, validateBackupID(row.ID, http.StatusBadGateway, "invalid_upstream")
	})
	return platform.Send(w, http.StatusOK, items, err)
}

func validateBackupID(id string, status int, code string) error {
	if !backupIDPattern.MatchString(id) {
		return platform.Fail(status, code)
	}
	return nil
}

func (h *handler) backupCreate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		backupAuthorization
		ExpireDays *int `json:"expire_days"`
	}](r)
	if err != nil {
		return err
	}
	if input.ExpireDays != nil && (*input.ExpireDays < 0 || *input.ExpireDays > 36500) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.backupStepUp(r, a, input.backupAuthorization); err != nil {
		return err
	}
	data, err := siteMutateAs[BackupRow](h.s, r.Context(), siteID, "system.backups.create", nil, nil, struct {
		ExpireDays *int `json:"expire_days,omitempty"`
	}{input.ExpireDays}, "")
	if err == nil {
		err = validateBackupID(data.ID, http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusAccepted, data, err)
}

func (h *handler) backupStorage(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		data, err := siteQueryAs[backupStorage](h.s, r.Context(), siteID, "system.backups.s3.get", nil, nil)
		return platform.Send(w, http.StatusOK, data, err)
	}
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	config, err := platform.DecodeBody[struct {
		backupStorageInput
		backupAuthorization
	}](r)
	if err != nil {
		return err
	}
	if r.Method == http.MethodPut {
		if err := h.backupStepUp(r, a, config.backupAuthorization); err != nil {
			return err
		}
		data, mErr := siteMutateAs[backupStorage](h.s, r.Context(), siteID, "system.backups.s3.update", nil, nil, config.backupStorageInput, "")
		return platform.Send(w, http.StatusOK, data, mErr)
	}
	data, mErr := siteMutateAs[sitecall.TestOKView](h.s, r.Context(), siteID, "system.backups.s3.test", nil, nil, config.backupStorageInput, "")
	return platform.Send(w, http.StatusOK, data, mErr)
}

func (h *handler) backupSchedule(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		data, err := siteQueryAs[backupSchedule](h.s, r.Context(), siteID, "system.backups.schedule.get", nil, nil)
		return platform.Send(w, http.StatusOK, data, err)
	}
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	config, err := platform.DecodeBody[backupSchedule](r)
	if err != nil {
		return err
	}
	data, err := siteMutateAs[backupSchedule](h.s, r.Context(), siteID, "system.backups.schedule.update", nil, nil, config, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) backupDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if err := validateBackupID(id, http.StatusBadRequest, "invalid_input"); err != nil {
		return err
	}
	var query map[string][]string
	if r.URL.Query().Get("delete_archived") == "true" {
		query = map[string][]string{"delete_archived": {"true"}}
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.backups.delete", map[string]string{"id": id}, query, nil, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) backupDownload(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if err := validateBackupID(id, http.StatusBadRequest, "invalid_input"); err != nil {
		return err
	}
	input, err := platform.DecodeBody[backupAuthorization](r)
	if err != nil {
		return err
	}
	if err := h.backupStepUp(r, a, input); err != nil {
		return err
	}
	data, err := siteQueryAs[backupDownload](h.s, r.Context(), siteID, "system.backups.download_url", map[string]string{"id": id}, nil)
	if err != nil {
		return err
	}
	valid := func(link string) bool {
		u, uErr := url.Parse(link)
		return uErr == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http")
	}
	if data.URL != "" && !valid(data.URL) || data.URL == "" && len(data.Parts) == 0 {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	for _, part := range data.Parts {
		if !valid(part.URL) {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	return platform.Send(w, http.StatusOK, data, nil)
}

func (h *handler) backupRestore(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if err := validateBackupID(id, http.StatusBadRequest, "invalid_input"); err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		backupAuthorization
		Password string `json:"password"`
	}](r)
	if err != nil {
		return err
	}
	if input.Password == "" || len(input.Password) > 1024 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.backupStepUp(r, a, input.backupAuthorization); err != nil {
		return err
	}
	data, err := siteMutateAs[BackupRow](h.s, r.Context(), siteID, "system.backups.restore", map[string]string{"id": id}, nil, struct {
		Password string `json:"password"`
	}{input.Password}, "")
	if err == nil {
		err = validateBackupID(data.ID, http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusAccepted, data, err)
}
