package sitecall

import (
	"net/http"

	"sub2api-panel/internal/fleetproto"
)

func init() {
	RegisterDataManagement(DefaultRegistry())
}

// RegisterDataManagement registers the allowlisted official Sub2API
// /api/v1/admin/data-management/* endpoints (v0.2.22+).
// Host paths such as backup_root and sqlite_path are intentionally excluded
// from AllowedBody so center operators cannot overwrite host filesystem paths.
func RegisterDataManagement(r *Registry) {
	s3Fields := []string{
		"endpoint", "region", "bucket", "access_key_id",
		"secret_access_key", "prefix", "force_path_style", "use_ssl",
	}
	s3CreateFields := append([]string{"profile_id", "name", "enabled", "set_active"}, s3Fields...)
	s3UpdateFields := append([]string{"name", "enabled"}, s3Fields...)

	r.MustRegister(Endpoint{
		ID:                "system.dm.agent.health",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/data-management/agent/health",
		RedactResponseLog: true,
		MaxResponseBytes:  16 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.config.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/data-management/config",
		RedactResponseLog: true,
		MaxResponseBytes:  64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:           "system.dm.config.update",
		Kind:         fleetproto.CommandSiteMutate,
		Method:       http.MethodPut,
		PathTemplate: "/api/v1/admin/data-management/config",
		AllowedBody: []string{
			"source_mode", "retention_days", "keep_last",
			"active_postgres_profile_id", "active_redis_profile_id", "active_s3_profile_id",
			"postgres", "redis", "s3",
		},
		RedactResponseLog: true,
		MaxResponseBytes:  64 << 10,
	})

	// Source profiles (postgres | redis).
	r.MustRegister(Endpoint{
		ID:                "system.dm.sources.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/data-management/sources/:source_type/profiles",
		PathParams:        map[string]ParamRule{"source_type": ParamSlug},
		RedactResponseLog: true,
		MaxResponseBytes:  128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.sources.create",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/data-management/sources/:source_type/profiles",
		PathParams:        map[string]ParamRule{"source_type": ParamSlug},
		AllowedBody:       []string{"profile_id", "name", "config", "set_active"},
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.sources.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/data-management/sources/:source_type/profiles/:profile_id",
		PathParams:        map[string]ParamRule{"source_type": ParamSlug, "profile_id": ParamSlug},
		AllowedBody:       []string{"name", "config"},
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.sources.delete",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodDelete,
		PathTemplate:      "/api/v1/admin/data-management/sources/:source_type/profiles/:profile_id",
		PathParams:        map[string]ParamRule{"source_type": ParamSlug, "profile_id": ParamSlug},
		RedactResponseLog: true,
		MaxResponseBytes:  16 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.sources.activate",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/data-management/sources/:source_type/profiles/:profile_id/activate",
		PathParams:        map[string]ParamRule{"source_type": ParamSlug, "profile_id": ParamSlug},
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})

	// S3 profiles & connection test.
	r.MustRegister(Endpoint{
		ID:                "system.dm.s3.test",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/data-management/s3/test",
		AllowedBody:       s3Fields,
		RedactResponseLog: true,
		MaxResponseBytes:  16 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.s3.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/data-management/s3/profiles",
		RedactResponseLog: true,
		MaxResponseBytes:  128 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.s3.create",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/data-management/s3/profiles",
		AllowedBody:       s3CreateFields,
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.s3.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/data-management/s3/profiles/:profile_id",
		PathParams:        map[string]ParamRule{"profile_id": ParamSlug},
		AllowedBody:       s3UpdateFields,
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.s3.delete",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodDelete,
		PathTemplate:      "/api/v1/admin/data-management/s3/profiles/:profile_id",
		PathParams:        map[string]ParamRule{"profile_id": ParamSlug},
		RedactResponseLog: true,
		MaxResponseBytes:  16 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.s3.activate",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/data-management/s3/profiles/:profile_id/activate",
		PathParams:        map[string]ParamRule{"profile_id": ParamSlug},
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})

	// Enhanced backup jobs.
	r.MustRegister(Endpoint{
		ID:                 "system.dm.backups.create",
		Kind:               fleetproto.CommandSiteMutate,
		Method:             http.MethodPost,
		PathTemplate:       "/api/v1/admin/data-management/backups",
		AllowedBody:        []string{"backup_type", "upload_to_s3", "s3_profile_id", "postgres_profile_id", "redis_profile_id", "idempotency_key"},
		SendIdempotencyKey: true,
		RedactResponseLog:  true,
		MaxResponseBytes:   32 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.backups.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/data-management/backups",
		AllowedQuery:      []string{"page_size", "page_token", "status", "backup_type"},
		RedactResponseLog: true,
		MaxResponseBytes:  256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "system.dm.backups.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/data-management/backups/:job_id",
		PathParams:        map[string]ParamRule{"job_id": ParamSlug},
		RedactResponseLog: true,
		MaxResponseBytes:  32 << 10,
	})
}
