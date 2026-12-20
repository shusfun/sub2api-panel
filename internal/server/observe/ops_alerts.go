package observe

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type opsAlertRule = sitecall.OpsAlertRuleView
type opsAlertEvent = sitecall.OpsAlertEventView
type opsMetricThresholds = sitecall.OpsMetricThresholdsView
type opsEmailNotification = sitecall.OpsEmailNotificationView
type opsRuntimeLogConfig = sitecall.OpsRuntimeLogConfigView
type opsAdvancedConfig = sitecall.OpsAdvancedConfigView

type opsSettingsBundle struct {
	Thresholds opsMetricThresholds  `json:"thresholds"`
	Email      opsEmailNotification `json:"email"`
	Logging    opsRuntimeLogConfig  `json:"logging"`
	Advanced   opsAdvancedConfig    `json:"advanced"`
}

func validOpsAlertRule(input opsAlertRule) bool {
	if math.IsNaN(input.Threshold) || math.IsInf(input.Threshold, 0) || input.Threshold < 0 {
		return false
	}
	if strings.HasSuffix(input.MetricType, "_rate") && input.Threshold > 100 {
		return false
	}
	return strings.TrimSpace(input.Name) != "" && len(input.Name) <= 100 &&
		input.MetricType != "" && len(input.MetricType) <= 64 &&
		(input.Operator == ">" || input.Operator == ">=" || input.Operator == "<" || input.Operator == "<=" || input.Operator == "==" || input.Operator == "!=") &&
		input.WindowMinutes >= 1 && input.WindowMinutes <= 1440 &&
		input.SustainedMinutes >= 0 && input.SustainedMinutes <= 1440 &&
		input.CooldownMinutes >= 0 && input.CooldownMinutes <= 10080 &&
		(input.Severity == "critical" || input.Severity == "warning" || input.Severity == "info")
}

func listOpsAlertRules(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		rules, err := siteQueryAs[[]opsAlertRule](s, r.Context(), siteID, "observe.ops.alert_rules.list", nil, nil)
		return platform.Send(w, http.StatusOK, rules, err)
	}
}

func createOpsAlertRule(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[opsAlertRule](r)
		if err != nil || !validOpsAlertRule(input) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		created, err := siteMutateAs[opsAlertRule](s, r.Context(), siteID, "observe.ops.alert_rules.create", nil, nil, input, "")
		return platform.Send(w, http.StatusCreated, created, err)
	}
}

func updateOpsAlertRule(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[opsAlertRule](r)
		if err != nil || !validOpsAlertRule(input) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		updated, err := siteMutateAs[opsAlertRule](s, r.Context(), siteID, "observe.ops.alert_rules.update", map[string]string{"id": strconv.FormatInt(id, 10)}, nil, input, "")
		return platform.Send(w, http.StatusOK, updated, err)
	}
}

func deleteOpsAlertRule(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		_, err = siteMutateAs[sitecall.AckView](s, r.Context(), siteID, "observe.ops.alert_rules.delete", map[string]string{"id": strconv.FormatInt(id, 10)}, nil, nil, "")
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}

func listOpsAlertEvents(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		_, params, err := platform.ListQuery(r, "status", "severity", "time_range", "platform", "group_id")
		if err != nil {
			return err
		}
		params.Set("limit", "50")
		events, err := siteQueryAs[[]opsAlertEvent](s, r.Context(), siteID, "observe.ops.alert_events.list", nil, params)
		return platform.Send(w, http.StatusOK, events, err)
	}
}

func updateOpsAlertEventStatus(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			Status string `json:"status"`
		}](r)
		if err != nil || input.Status != "resolved" && input.Status != "manual_resolved" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		_, err = siteMutateAs[sitecall.AckView](s, r.Context(), siteID, "observe.ops.alert_events.status", map[string]string{"id": strconv.FormatInt(id, 10)}, nil, input, "")
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}

func createOpsAlertSilence(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			RuleID   int64  `json:"rule_id"`
			Platform string `json:"platform"`
			GroupID  *int64 `json:"group_id,omitempty"`
			Until    string `json:"until"`
			Reason   string `json:"reason,omitempty"`
		}](r)
		if err != nil || input.RuleID < 1 || input.Until == "" || len(input.Reason) > 200 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if _, err := time.Parse(time.RFC3339, input.Until); err != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		_, err = siteMutateAs[sitecall.AckView](s, r.Context(), siteID, "observe.ops.alert_silences.create", nil, nil, input, "")
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}

func getOpsSettings(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		var bundle opsSettingsBundle
		thresholds, err := siteQueryAs[opsMetricThresholds](s, r.Context(), siteID, "observe.ops.thresholds.get", nil, nil)
		if err != nil {
			return err
		}
		bundle.Thresholds = thresholds
		if emailCfg, emailErr := siteQueryAs[opsEmailNotification](s, r.Context(), siteID, "observe.ops.email.get", nil, nil); emailErr == nil {
			bundle.Email = emailCfg
		}
		if logCfg, logErr := siteQueryAs[opsRuntimeLogConfig](s, r.Context(), siteID, "observe.ops.logging.get", nil, nil); logErr == nil {
			bundle.Logging = logCfg
		}
		if advCfg, advErr := siteQueryAs[opsAdvancedConfig](s, r.Context(), siteID, "observe.ops.advanced.get", nil, nil); advErr == nil {
			bundle.Advanced = advCfg
		}
		platform.WriteJSON(w, http.StatusOK, bundle)
		return nil
	}
}

func updateOpsSettings(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			Thresholds *opsMetricThresholds  `json:"thresholds,omitempty"`
			Email      *opsEmailNotification `json:"email,omitempty"`
			Logging    *opsRuntimeLogConfig  `json:"logging,omitempty"`
			Advanced   *opsAdvancedConfig    `json:"advanced,omitempty"`
		}](r)
		if err != nil || input.Thresholds == nil && input.Email == nil && input.Logging == nil && input.Advanced == nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if input.Logging != nil && input.Logging.Level != "debug" && input.Logging.Level != "info" && input.Logging.Level != "warn" && input.Logging.Level != "error" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if input.Thresholds != nil {
			if _, err := siteMutateAs[sitecall.AckView](s, r.Context(), siteID, "observe.ops.thresholds.update", nil, nil, input.Thresholds, ""); err != nil {
				return err
			}
		}
		if input.Email != nil {
			if _, err := siteMutateAs[opsEmailNotification](s, r.Context(), siteID, "observe.ops.email.update", nil, nil, input.Email, ""); err != nil {
				return err
			}
		}
		if input.Logging != nil {
			if _, err := siteMutateAs[opsRuntimeLogConfig](s, r.Context(), siteID, "observe.ops.logging.update", nil, nil, input.Logging, ""); err != nil {
				return err
			}
		}
		if input.Advanced != nil {
			if _, err := siteMutateAs[opsAdvancedConfig](s, r.Context(), siteID, "observe.ops.advanced.update", nil, nil, input.Advanced, ""); err != nil {
				return err
			}
		}
		platform.WriteJSON(w, http.StatusOK, struct{}{})
		return nil
	}
}

func resetOpsLogging(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		cfg, err := siteMutateAs[opsRuntimeLogConfig](s, r.Context(), siteID, "observe.ops.logging.reset", nil, nil, struct{}{}, "")
		return platform.Send(w, http.StatusOK, cfg, err)
	}
}
