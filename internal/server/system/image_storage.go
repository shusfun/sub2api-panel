package system

import (
	"net/http"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const imageStoragePath = backupPath + "/image-storage"

type imageStorageView = sitecall.ImageStorageView
type imageStorageState = sitecall.ImageStorageStateView

type imageStorageInput struct {
	imageStorageView
	Secret string `json:"secret_access_key,omitempty"`
}

func (h *handler) imageStorageRoutes(mux *http.ServeMux) {
	base := "/api" + imageStoragePath
	h.s.Route(mux, "GET "+base, false, h.imageStorage)
	h.s.Route(mux, "PUT "+base, false, h.imageStorage)
	h.s.Route(mux, "POST "+base+"/test", false, h.imageStorageTest)
}

func validImageStorage(in imageStorageInput) bool {
	return len(in.Bucket) <= 200 && len(in.Prefix) <= 200 && len(in.PublicBaseURL) <= 500 && len(in.Endpoint) <= 500 &&
		len(in.Region) <= 100 && len(in.AccessKeyID) <= 200 && len(in.Secret) <= 2000 &&
		in.PresignExpiry >= 0 && in.MaxDownloadBytes >= 0 &&
		(in.ReuseBackupS3 || !in.Enabled || strings.TrimSpace(in.Bucket) != "")
}

func (h *handler) imageStorage(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if r.Method == http.MethodGet {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		row, err := siteQueryAs[imageStorageState](h.s, r.Context(), siteID, "system.backups.image_storage.get", nil, nil)
		return platform.Send(w, http.StatusOK, row, err)
	}
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		imageStorageInput
		backupAuthorization
	}](r)
	if err != nil {
		return err
	}
	if !validImageStorage(input.imageStorageInput) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.backupStepUp(r, a, input.backupAuthorization); err != nil {
		return err
	}
	row, err := siteMutateAs[imageStorageView](h.s, r.Context(), siteID, "system.backups.image_storage.update", nil, nil, input.imageStorageInput, "")
	return platform.Send(w, http.StatusOK, row, err)
}

func (h *handler) imageStorageTest(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[imageStorageInput](r)
	if err != nil || !validImageStorage(input) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	row, err := siteMutateAs[sitecall.TestOKMessageView](h.s, r.Context(), siteID, "system.backups.image_storage.test", nil, nil, input, "")
	if err == nil && len(row.Message) > 200 {
		row.Message = row.Message[:200]
	}
	return platform.Send(w, http.StatusOK, row, err)
}
