package sitecall

import (
	"encoding/json"
	"strings"
	"time"
)

func init() {
	RegisterSystemObserve(DefaultRegistry())
}

// OfficialPageView is the allowlisted pagination wrapper returned by list mappers.
type OfficialPageView[T any] struct {
	Items []T    `json:"items"`
	Total *int64 `json:"total,omitempty"`
	Pages *int   `json:"pages,omitempty"`
}

// MailTemplatesListView is the allowlisted view for "system.mail.templates.list".
type MailTemplatesListView struct {
	Events []struct {
		Value    string `json:"value"`
		Label    string `json:"label"`
		Category string `json:"category"`
	} `json:"events"`
	Locales   []string `json:"locales"`
	Templates []struct {
		Event   string `json:"event"`
		Locale  string `json:"locale"`
		Subject string `json:"subject"`
	} `json:"templates"`
}

// MailTemplateView is the allowlisted view for "system.mail.templates.get".
type MailTemplateView struct {
	Subject      string   `json:"subject"`
	HTML         string   `json:"html"`
	Placeholders []string `json:"placeholders"`
}

// MailTemplatePreviewView is the allowlisted view for "system.mail.templates.preview".
type MailTemplatePreviewView struct {
	Subject string `json:"subject"`
	HTML    string `json:"html"`
}

// AdminKeyStatusView is the allowlisted view for "system.admin_key.get".
type AdminKeyStatusView struct {
	Exists bool   `json:"exists"`
	Masked string `json:"masked_key"`
}

// PlainKeyView is returned ONLY on creation/rotation responses for admin keys.
type PlainKeyView struct {
	Key string `json:"key"`
}

// SystemVersionCheckView is the allowlisted view for "system.check_updates".
type SystemVersionCheckView struct {
	Current   string `json:"current_version"`
	Latest    string `json:"latest_version"`
	HasUpdate bool   `json:"has_update"`
	BuildType string `json:"build_type"`
}

// SystemActionResultView is the allowlisted view for system update/rollback/restart.
type SystemActionResultView struct {
	NeedRestart bool `json:"need_restart"`
}

// ScopedAccessRuleView is the allowlisted policy rule inside ScopedAdminKeyView.
type ScopedAccessRuleView struct {
	Permissions      []string `json:"permissions"`
	GroupIDs         []int64  `json:"group_ids"`
	AllGroups        bool     `json:"all_groups"`
	IncludeUngrouped bool     `json:"include_ungrouped"`
	AccountTypes     []string `json:"account_types"`
	Platforms        []string `json:"platforms"`
}

// ScopedAccessPolicyView is the allowlisted policy inside ScopedAdminKeyView.
type ScopedAccessPolicyView struct {
	FullAccess        bool                   `json:"full_access,omitempty"`
	Rules             []ScopedAccessRuleView `json:"rules"`
	GlobalPermissions []string               `json:"global_permissions"`
}

// ScopedAdminKeyView is the allowlisted view for scoped admin API keys (no plaintext secret).
type ScopedAdminKeyView struct {
	ID          string                 `json:"id"`
	Prefix      string                 `json:"key_prefix"`
	RevokedAt   *time.Time             `json:"revoked_at"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Enabled     bool                   `json:"enabled"`
	Expires     *time.Time             `json:"expires_at"`
	AllowedIPs  []string               `json:"allowed_ips"`
	Policy      ScopedAccessPolicyView `json:"policy"`
}

// ScopedAdminKeysListView is the allowlisted view for "system.access_keys.list".
type ScopedAdminKeysListView struct {
	Items       []ScopedAdminKeyView `json:"items"`
	Permissions []struct {
		ID       string `json:"id"`
		Label    string `json:"label"`
		Category string `json:"category"`
		Scope    string `json:"scope"`
	} `json:"permissions"`
}

// ScopedAdminKeyCreatedView is returned only on creation/rotation of a scoped admin key.
type ScopedAdminKeyCreatedView struct {
	Key  string             `json:"key"`
	Item ScopedAdminKeyView `json:"item"`
}

// ComplianceView is the allowlisted view for "system.compliance.*".
type ComplianceView struct {
	Required bool   `json:"required"`
	Version  string `json:"version"`
	Document string `json:"document_url_zh"`
	Phrase   string `json:"ack_phrase_zh"`
}

// BackupRowView is the allowlisted view for backup list/create/restore items.
type BackupRowView struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	File          string `json:"file_name"`
	Size          int64  `json:"size_bytes"`
	Started       string `json:"started_at"`
	Expires       string `json:"expires_at"`
	Progress      string `json:"progress"`
	RestoreStatus string `json:"restore_status"`
}

// BackupListView wraps allowlisted backup rows.
type BackupListView struct {
	Items []BackupRowView `json:"items"`
}

// BackupDownloadView is the allowlisted view for "system.backups.download_url".
type BackupDownloadView struct {
	URL   string `json:"url,omitempty"`
	Parts []struct {
		Index int    `json:"index"`
		Size  int64  `json:"size_bytes"`
		URL   string `json:"url"`
	} `json:"parts,omitempty"`
}

// BackupStorageView is the allowlisted non-secret S3 config view.
type BackupStorageView struct {
	Endpoint       string `json:"endpoint"`
	Region         string `json:"region"`
	Bucket         string `json:"bucket"`
	AccessKeyID    string `json:"access_key_id"`
	Prefix         string `json:"prefix"`
	ForcePathStyle bool   `json:"force_path_style"`
}

// TestOKView is a minimal boolean probe result.
type TestOKView struct {
	OK bool `json:"ok"`
}

// TestOKMessageView is a minimal probe result with a bounded message.
type TestOKMessageView struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// BackupScheduleView is the allowlisted view for backup schedule.
type BackupScheduleView struct {
	Enabled    bool   `json:"enabled"`
	Cron       string `json:"cron_expr"`
	RetainDays int    `json:"retain_days"`
	Retain     int    `json:"retain_count"`
	Archive    *struct {
		Enabled  bool  `json:"enabled"`
		Days     []int `json:"days"`
		MonthEnd bool  `json:"include_month_end"`
		Retain   int   `json:"retain_count"`
	} `json:"monthly_archive,omitempty"`
}

// ImageStorageView is the allowlisted non-secret image storage config.
type ImageStorageView struct {
	Enabled          bool   `json:"enabled"`
	ReuseBackupS3    bool   `json:"reuse_backup_s3"`
	Bucket           string `json:"bucket"`
	Prefix           string `json:"prefix"`
	PublicBaseURL    string `json:"public_base_url"`
	PresignExpiry    int    `json:"presign_expiry_hours"`
	MaxDownloadBytes int64  `json:"max_download_bytes"`
	Endpoint         string `json:"endpoint"`
	Region           string `json:"region"`
	AccessKeyID      string `json:"access_key_id"`
	ForcePathStyle   bool   `json:"force_path_style"`
}

// ImageStorageStateView wraps image storage config with a configured flag only.
type ImageStorageStateView struct {
	Config           ImageStorageView `json:"config"`
	SecretConfigured bool             `json:"secret_configured"`
}

// AnnouncementSummaryView is the allowlisted announcement list row.
type AnnouncementSummaryView struct {
	ID         int64      `json:"id"`
	Title      string     `json:"title"`
	Status     string     `json:"status"`
	NotifyMode string     `json:"notify_mode"`
	StartsAt   *time.Time `json:"starts_at,omitempty"`
	EndsAt     *time.Time `json:"ends_at,omitempty"`
}

// AnnouncementConditionView is one targeting condition.
type AnnouncementConditionView struct {
	Type     string  `json:"type"`
	Operator string  `json:"operator"`
	GroupIDs []int64 `json:"group_ids,omitempty"`
	Value    float64 `json:"value,omitempty"`
}

// AnnouncementTargetingView describes announcement targeting rules.
type AnnouncementTargetingView struct {
	AnyOf []struct {
		AllOf []AnnouncementConditionView `json:"all_of"`
	} `json:"any_of,omitempty"`
}

// AnnouncementDetailView is the allowlisted detail view for an announcement.
type AnnouncementDetailView struct {
	AnnouncementSummaryView
	Content   string                    `json:"content"`
	Targeting AnnouncementTargetingView `json:"targeting"`
}

// AnnouncementReadStatusView is the allowlisted read-status row.
type AnnouncementReadStatusView struct {
	UserID   int64      `json:"user_id"`
	Email    string     `json:"email"`
	Username string     `json:"username"`
	Eligible bool       `json:"eligible"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
}

// PromoSummaryView holds non-secret promo code metadata.
type PromoSummaryView struct {
	ID                int64      `json:"id"`
	BonusAmountMicros int64      `json:"bonus_amount_micros"`
	MaxUses           int        `json:"max_uses"`
	UsedCount         int        `json:"used_count"`
	Status            string     `json:"status"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	Notes             string     `json:"notes"`
}

// PromoListRowView always stores a masked promo code.
type PromoListRowView struct {
	PromoSummaryView
	Code string `json:"code"`
}

// PromoCreatedView exposes plaintext code strictly on creation response.
type PromoCreatedView struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
}

// PromoUsageRowView is the allowlisted promo usage row.
type PromoUsageRowView struct {
	ID                int64     `json:"id"`
	UserID            int64     `json:"user_id"`
	UserEmail         string    `json:"user_email,omitempty"`
	BonusAmountMicros int64     `json:"bonus_amount_micros"`
	UsedAt            time.Time `json:"used_at"`
}

func maskPromoCode(raw string) string {
	runes := []rune(strings.TrimSpace(raw))
	if len(runes) > 8 {
		return "••••••••" + string(runes[len(runes)-4:])
	}
	return "••••••••"
}

func mapOfficialData[T any](raw json.RawMessage) (any, error) {
	return DecodeOfficialData[T](raw)
}

func mapOfficialPage[T any](raw json.RawMessage) (any, error) {
	page, err := DecodeOfficialData[OfficialPageView[T]](raw)
	if err != nil {
		return nil, err
	}
	if page.Items == nil {
		page.Items = []T{}
	}
	return page, nil
}

// RegisterSystemObserve installs response mappers for all system & observe endpoints.
func RegisterSystemObserve(r *Registry) {
	if r == nil {
		return
	}
	registerSystemSettings(r)

	// Mail probe & templates.
	r.MustRegister("system.mail.test_smtp", mapAck)
	r.MustRegister("system.mail.send_test", mapAck)
	r.MustRegister("system.mail.templates.list", mapOfficialData[MailTemplatesListView])
	r.MustRegister("system.mail.templates.get", mapOfficialData[MailTemplateView])
	r.MustRegister("system.mail.templates.save", mapAck)
	r.MustRegister("system.mail.templates.preview", mapOfficialData[MailTemplatePreviewView])
	r.MustRegister("system.mail.templates.restore", mapAck)

	// Legacy admin key & official system lifecycle.
	r.MustRegister("system.admin_key.get", mapOfficialData[AdminKeyStatusView])
	r.MustRegister("system.admin_key.rotate", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[PlainKeyView](raw)
		if err != nil || v.Key == "" {
			return nil, ErrInvalidPayload
		}
		return v, nil
	})
	r.MustRegister("system.admin_key.delete", mapAck)
	r.MustRegister("system.check_updates", mapOfficialData[SystemVersionCheckView])
	for _, action := range []string{"update", "rollback", "restart"} {
		r.MustRegister("system.action."+action, mapOfficialData[SystemActionResultView])
	}

	// Scoped admin access keys.
	r.MustRegister("system.access_keys.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[ScopedAdminKeysListView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []ScopedAdminKeyView{}
		}
		return v, nil
	})
	r.MustRegister("system.access_keys.create", mapOfficialData[ScopedAdminKeyCreatedView])
	r.MustRegister("system.access_keys.update", mapOfficialData[ScopedAdminKeyView])
	r.MustRegister("system.access_keys.delete", mapAck)
	r.MustRegister("system.access_keys.rotate", mapOfficialData[ScopedAdminKeyCreatedView])
	r.MustRegister("system.access_keys.delete_record", mapAck)

	// Compliance.
	r.MustRegister("system.compliance.get", mapOfficialData[ComplianceView])
	r.MustRegister("system.compliance.accept", mapOfficialData[ComplianceView])

	// Backups & image storage.
	r.MustRegister("system.backups.list", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[BackupListView](raw)
		if err != nil {
			return nil, err
		}
		if v.Items == nil {
			v.Items = []BackupRowView{}
		}
		return v, nil
	})
	r.MustRegister("system.backups.create", mapOfficialData[BackupRowView])
	r.MustRegister("system.backups.delete", mapAck)
	r.MustRegister("system.backups.download_url", mapOfficialData[BackupDownloadView])
	r.MustRegister("system.backups.restore", mapOfficialData[BackupRowView])
	r.MustRegister("system.backups.s3.get", mapOfficialData[BackupStorageView])
	r.MustRegister("system.backups.s3.update", mapOfficialData[BackupStorageView])
	r.MustRegister("system.backups.s3.test", mapOfficialData[TestOKView])
	r.MustRegister("system.backups.schedule.get", mapOfficialData[BackupScheduleView])
	r.MustRegister("system.backups.schedule.update", mapOfficialData[BackupScheduleView])
	r.MustRegister("system.backups.image_storage.get", mapOfficialData[ImageStorageStateView])
	r.MustRegister("system.backups.image_storage.update", mapOfficialData[ImageStorageView])
	r.MustRegister("system.backups.image_storage.test", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[TestOKMessageView](raw)
		if err != nil {
			return nil, err
		}
		if len(v.Message) > 200 {
			v.Message = v.Message[:200]
		}
		return v, nil
	})

	// Announcements & promo codes.
	r.MustRegister("system.announcements.list", mapOfficialPage[AnnouncementSummaryView])
	r.MustRegister("system.announcements.get", mapOfficialData[AnnouncementDetailView])
	r.MustRegister("system.announcements.create", mapAck)
	r.MustRegister("system.announcements.update", mapAck)
	r.MustRegister("system.announcements.delete", mapAck)
	r.MustRegister("system.announcements.read_status", mapOfficialPage[AnnouncementReadStatusView])
	r.MustRegister("system.promo_codes.list", func(raw json.RawMessage) (any, error) {
		type promoWire struct {
			ID          int64      `json:"id"`
			Code        string     `json:"code"`
			BonusAmount float64    `json:"bonus_amount"`
			MaxUses     int        `json:"max_uses"`
			UsedCount   int        `json:"used_count"`
			Status      string     `json:"status"`
			ExpiresAt   *time.Time `json:"expires_at,omitempty"`
			Notes       string     `json:"notes"`
		}
		page, err := DecodeOfficialData[OfficialPageView[promoWire]](raw)
		if err != nil {
			return nil, err
		}
		items := make([]PromoListRowView, 0, len(page.Items))
		for _, item := range page.Items {
			bonus, bErr := FloatToMicros(item.BonusAmount)
			if bErr != nil {
				return nil, bErr
			}
			items = append(items, PromoListRowView{
				PromoSummaryView: PromoSummaryView{
					ID:                item.ID,
					BonusAmountMicros: bonus,
					MaxUses:           item.MaxUses,
					UsedCount:         item.UsedCount,
					Status:            item.Status,
					ExpiresAt:         item.ExpiresAt,
					Notes:             item.Notes,
				},
				Code: maskPromoCode(item.Code),
			})
		}
		return OfficialPageView[PromoListRowView]{Items: items, Total: page.Total, Pages: page.Pages}, nil
	})
	r.MustRegister("system.promo_codes.create", func(raw json.RawMessage) (any, error) {
		v, err := DecodeOfficialData[PromoCreatedView](raw)
		if err != nil || v.ID < 1 || v.Code == "" {
			return nil, ErrInvalidPayload
		}
		return v, nil
	})
	r.MustRegister("system.promo_codes.update", mapAck)
	r.MustRegister("system.promo_codes.delete", mapAck)
	r.MustRegister("system.promo_codes.usages", func(raw json.RawMessage) (any, error) {
		type usageWire struct {
			ID          int64     `json:"id"`
			UserID      int64     `json:"user_id"`
			UserEmail   string    `json:"user_email"`
			BonusAmount float64   `json:"bonus_amount"`
			UsedAt      time.Time `json:"used_at"`
			User        *struct {
				Email    string `json:"email"`
				Username string `json:"username"`
			} `json:"user"`
		}
		page, err := DecodeOfficialData[OfficialPageView[usageWire]](raw)
		if err != nil {
			return nil, err
		}
		items := make([]PromoUsageRowView, 0, len(page.Items))
		for _, item := range page.Items {
			email := strings.TrimSpace(item.UserEmail)
			if email == "" && item.User != nil {
				email = strings.TrimSpace(item.User.Email)
				if email == "" {
					email = strings.TrimSpace(item.User.Username)
				}
			}
			bonus, bErr := FloatToMicros(item.BonusAmount)
			if bErr != nil {
				return nil, bErr
			}
			items = append(items, PromoUsageRowView{
				ID:                item.ID,
				UserID:            item.UserID,
				UserEmail:         email,
				BonusAmountMicros: bonus,
				UsedAt:            item.UsedAt,
			})
		}
		return OfficialPageView[PromoUsageRowView]{Items: items, Total: page.Total, Pages: page.Pages}, nil
	})

	registerObserve(r)
}
