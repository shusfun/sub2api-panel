package system

import (
	"net/http"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *handler) dmListSourceProfiles(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	sourceType, err := validateDMSourceType(r.PathValue("source_type"))
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.DataManagementSourceProfilesListView](
		h.s, r.Context(), siteID, "system.dm.sources.list",
		map[string]string{"source_type": sourceType}, nil,
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmCreateSourceProfile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	sourceType, err := validateDMSourceType(r.PathValue("source_type"))
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		ProfileID string              `json:"profile_id"`
		Name      string              `json:"name"`
		Config    dmSourceConfigInput `json:"config"`
		SetActive bool                `json:"set_active"`
		TOTP      string              `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", input.ProfileID)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 {
		return platform.FailField("name", "名称须为 1 到 120 个字符")
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, input.TOTP)); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.DataManagementSourceProfileView](
		h.s, r.Context(), siteID, "system.dm.sources.create",
		map[string]string{"source_type": sourceType}, nil,
		struct {
			ProfileID string              `json:"profile_id"`
			Name      string              `json:"name"`
			Config    dmSourceConfigInput `json:"config"`
			SetActive bool                `json:"set_active"`
		}{ProfileID: profileID, Name: name, Config: input.Config, SetActive: input.SetActive},
		"",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmUpdateSourceProfile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	sourceType, err := validateDMSourceType(r.PathValue("source_type"))
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Name   string              `json:"name"`
		Config dmSourceConfigInput `json:"config"`
		TOTP   string              `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 {
		return platform.FailField("name", "名称须为 1 到 120 个字符")
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, input.TOTP)); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.DataManagementSourceProfileView](
		h.s, r.Context(), siteID, "system.dm.sources.update",
		map[string]string{"source_type": sourceType, "profile_id": profileID}, nil,
		struct {
			Name   string              `json:"name"`
			Config dmSourceConfigInput `json:"config"`
		}{Name: name, Config: input.Config},
		"",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmDeleteSourceProfile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	sourceType, err := validateDMSourceType(r.PathValue("source_type"))
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, "")); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.DataManagementDeletedView](
		h.s, r.Context(), siteID, "system.dm.sources.delete",
		map[string]string{"source_type": sourceType, "profile_id": profileID}, nil, nil, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmActivateSourceProfile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	sourceType, err := validateDMSourceType(r.PathValue("source_type"))
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	bodyTOTP := ""
	if r.ContentLength > 0 {
		input, err := platform.DecodeBody[backupAuthorization](r)
		if err != nil {
			return err
		}
		bodyTOTP = input.TOTP
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, bodyTOTP)); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.DataManagementSourceProfileView](
		h.s, r.Context(), siteID, "system.dm.sources.activate",
		map[string]string{"source_type": sourceType, "profile_id": profileID}, nil, nil, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmTestS3(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Endpoint        string `json:"endpoint"`
		Region          string `json:"region"`
		Bucket          string `json:"bucket"`
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key"`
		Prefix          string `json:"prefix"`
		ForcePathStyle  bool   `json:"force_path_style"`
		UseSSL          bool   `json:"use_ssl"`
	}](r)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.Region) == "" || strings.TrimSpace(input.Bucket) == "" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	data, err := siteMutateAs[sitecall.DataManagementTestS3View](
		h.s, r.Context(), siteID, "system.dm.s3.test", nil, nil, input, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmListS3Profiles(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.DataManagementS3ProfilesListView](
		h.s, r.Context(), siteID, "system.dm.s3.list", nil, nil,
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmCreateS3Profile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		ProfileID       string `json:"profile_id"`
		Name            string `json:"name"`
		Enabled         bool   `json:"enabled"`
		Endpoint        string `json:"endpoint"`
		Region          string `json:"region"`
		Bucket          string `json:"bucket"`
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key"`
		Prefix          string `json:"prefix"`
		ForcePathStyle  bool   `json:"force_path_style"`
		UseSSL          bool   `json:"use_ssl"`
		SetActive       bool   `json:"set_active"`
		TOTP            string `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", input.ProfileID)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 {
		return platform.FailField("name", "名称须为 1 到 120 个字符")
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, input.TOTP)); err != nil {
		return err
	}
	payload := struct {
		ProfileID       string `json:"profile_id"`
		Name            string `json:"name"`
		Enabled         bool   `json:"enabled"`
		Endpoint        string `json:"endpoint"`
		Region          string `json:"region"`
		Bucket          string `json:"bucket"`
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key,omitempty"`
		Prefix          string `json:"prefix"`
		ForcePathStyle  bool   `json:"force_path_style"`
		UseSSL          bool   `json:"use_ssl"`
		SetActive       bool   `json:"set_active"`
	}{
		ProfileID:       profileID,
		Name:            name,
		Enabled:         input.Enabled,
		Endpoint:        strings.TrimSpace(input.Endpoint),
		Region:          strings.TrimSpace(input.Region),
		Bucket:          strings.TrimSpace(input.Bucket),
		AccessKeyID:     strings.TrimSpace(input.AccessKeyID),
		SecretAccessKey: input.SecretAccessKey,
		Prefix:          strings.TrimSpace(input.Prefix),
		ForcePathStyle:  input.ForcePathStyle,
		UseSSL:          input.UseSSL,
		SetActive:       input.SetActive,
	}
	data, err := siteMutateAs[sitecall.DataManagementS3ProfileView](
		h.s, r.Context(), siteID, "system.dm.s3.create", nil, nil, payload, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmUpdateS3Profile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Name            string `json:"name"`
		Enabled         bool   `json:"enabled"`
		Endpoint        string `json:"endpoint"`
		Region          string `json:"region"`
		Bucket          string `json:"bucket"`
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key"`
		Prefix          string `json:"prefix"`
		ForcePathStyle  bool   `json:"force_path_style"`
		UseSSL          bool   `json:"use_ssl"`
		TOTP            string `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 {
		return platform.FailField("name", "名称须为 1 到 120 个字符")
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, input.TOTP)); err != nil {
		return err
	}
	payload := struct {
		Name            string `json:"name"`
		Enabled         bool   `json:"enabled"`
		Endpoint        string `json:"endpoint"`
		Region          string `json:"region"`
		Bucket          string `json:"bucket"`
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key,omitempty"`
		Prefix          string `json:"prefix"`
		ForcePathStyle  bool   `json:"force_path_style"`
		UseSSL          bool   `json:"use_ssl"`
	}{
		Name:            name,
		Enabled:         input.Enabled,
		Endpoint:        strings.TrimSpace(input.Endpoint),
		Region:          strings.TrimSpace(input.Region),
		Bucket:          strings.TrimSpace(input.Bucket),
		AccessKeyID:     strings.TrimSpace(input.AccessKeyID),
		SecretAccessKey: input.SecretAccessKey,
		Prefix:          strings.TrimSpace(input.Prefix),
		ForcePathStyle:  input.ForcePathStyle,
		UseSSL:          input.UseSSL,
	}
	data, err := siteMutateAs[sitecall.DataManagementS3ProfileView](
		h.s, r.Context(), siteID, "system.dm.s3.update",
		map[string]string{"profile_id": profileID}, nil, payload, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmDeleteS3Profile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, "")); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.DataManagementDeletedView](
		h.s, r.Context(), siteID, "system.dm.s3.delete",
		map[string]string{"profile_id": profileID}, nil, nil, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmActivateS3Profile(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	profileID, err := validateDMSlug("profile_id", r.PathValue("profile_id"))
	if err != nil {
		return err
	}
	bodyTOTP := ""
	if r.ContentLength > 0 {
		input, err := platform.DecodeBody[backupAuthorization](r)
		if err != nil {
			return err
		}
		bodyTOTP = input.TOTP
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, bodyTOTP)); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.DataManagementS3ProfileView](
		h.s, r.Context(), siteID, "system.dm.s3.activate",
		map[string]string{"profile_id": profileID}, nil, nil, "",
	)
	return platform.Send(w, http.StatusOK, data, err)
}
