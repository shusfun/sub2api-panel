package platform

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

type Problem struct {
	Status int
	Code   string
	Fields map[string]string
}

func (p *Problem) Error() string { return p.Code }

func Fail(status int, code string) error { return &Problem{Status: status, Code: code} }

func FailField(field, hint string) error {
	return &Problem{Status: http.StatusBadRequest, Code: "invalid_input", Fields: map[string]string{field: hint}}
}

func FailFields(fields map[string]string) error {
	if len(fields) == 0 {
		return Fail(http.StatusBadRequest, "invalid_input")
	}
	return &Problem{Status: http.StatusBadRequest, Code: "invalid_input", Fields: fields}
}

var errorHints = map[string]string{
	"official_confirmation_required": "请刷新管理工作区并完成管理员首次确认。",
	"sign_in_required":               "会话已结束，请重新登录。",
	"login_rejected":                 "登录失败，请检查账号、密码或验证码。",
	"login_expired":                  "验证已失效，请重新输入账号和密码。",
	"operation_rejected":             "操作未能完成，请检查填写的内容。",
	"conflict":                       "名称或编码已被占用，或当前记录状态已变化，请刷新确认。",
	"not_allowed":                    "你没有此操作的权限，或当前站点未启用该功能。",
	"forbidden":                      "你没有执行此操作的权限。",
	"gate_offline":                   "目标站点 Gate 当前离线，请检查站点连接状态。",
	"gate_timeout":                   "目标站点 Gate 响应超时，请稍后重试。",
	"not_implemented":                "该功能尚未在当前版本开放。",
	"rate_limited":                   "操作过于频繁，请稍后再试。",
	"grant_exhausted":                "发码权限或剩余额度不足。",
	"issue_unknown":                  "发码结果待核对，请到发码记录查看。",
	"issue_service_unavailable":      "发码服务暂不可用，请先检查发码记录。",
	"duplicate_operation":            "这次发码已提交，请查看发码记录。",
	"invalid_grant":                  "请检查发码额度和允许的面额。",
	"code_mismatch":                  "官方码的类型或面额与发码记录不符。",
	"csrf_rejected":                  "请求校验失败，请刷新页面后重试。",
	"not_found":                      "找不到该记录。",
	"invalid_input":                  "请检查标红或提示的输入项。",
	"invalid_usage_range":            "请选择有效日期，单次最多查询 90 天。",
	"invalid_hour_range":             "按小时最多可查询 7 天。",
	"usage_sync_pending":             "这个小时的逐笔记录正在同步。",
	"issue_rejected":                 "Sub2API 拒绝了本次发码，已退回预扣额度。",
	"operation_unavailable":          "当前记录无法核对，请刷新列表。",
	"totp_required":                  "此敏感操作需要有效的 6 位验证器动态码。",
	"totp_setup_required":            "账号尚未绑定验证器，请联系站长完成 TOTP 绑定。",
	"init_token_invalid":             "初始化凭证无效或已被使用。",
	"init_token_expired":             "初始化凭证已过期，请重启安装流程获取新凭证。",
	"already_initialized":            "中控台已完成初始化，请直接登录。",
	"panel_update_unavailable":       "面板更新执行器暂不可用，请检查部署服务。",
	"panel_update_conflict":          "已有更新请求正在处理，或该版本已过期。",
	"panel_update_check_failed":      "检查面板发布失败，请稍后重试。",
	"schedule_changed":               "调度状态已变化，请刷新确认。",
	"agreement_required":             "请阅读并同意站点登录协议。",
	"json_required":                  "此操作需要 JSON 请求。",
	"setup_required":                 "请先完成 Sub2API 连接向导。",
	"balance_unavailable":            "无法从上游获取余额数据，请检查上游地址与网络连通性。",
	"balance_auth_failed":            "上游拒绝了当前密钥或访问令牌，请核对凭据是否有效。",
	"balance_not_supported":          "上游地址不支持所选余额接口，请点「探测上游」核对站点类型。",
	"balance_upstream_disabled":      "上游站点暂时关闭了余额查询接口，请稍后再试或确认上游设置。",
	"invalid_upstream":               "上游服务返回数据异常，请稍后重试或检查上游版本。",
	"upstream_unavailable":           "上游服务暂时不可用或响应超时，请稍后再试。",
	"service_unavailable":            "服务暂不可用，请稍后再试。",
	"invalid_credentials":            "邮箱或密码不正确。",
	"captcha_required":               "请先完成人机验证。",
	"captcha_invalid":                "人机验证未通过，请重试。",
	"totp_invalid":                   "动态验证码不正确或已过期。",
	"challenge_expired":              "验证会话已过期，请重新发起登录。",
	"account_disabled":               "该账号已被停用，请联系站点管理员。",
	"email_not_verified":             "请先完成邮箱验证后再登录。",
	"registration_disabled":          "站点当前已关闭注册。",
	"email_taken":                    "该邮箱已被注册。",
	"verify_code_invalid":            "邮箱验证码不正确或已过期。",
	"invitation_code_invalid":        "邀请码无效或已使用。",
	"promo_code_invalid":             "优惠码无效或已过期。",
	"password_reset_disabled":        "站点当前已关闭密码重置。",
	"reset_token_invalid":            "重置链接无效或已过期。",
	"passkey_disabled":               "站点未启用通行密钥登录。",
	"passkey_failed":                 "通行密钥验证失败，请重试。",
	"oauth_disabled":                 "该第三方登录方式未启用。",
	"oauth_failed":                   "第三方登录失败，请重试。",
	"official_unavailable":           "站点后端服务暂不可用，请稍后再试。",
	"csrf_invalid":                   "请求校验失败，请刷新页面后重试。",
	"invalid_request":                "请求参数不正确，请检查后重试。",
	"site_step_up_required":          "该站点开启了官方敏感操作二次验证，中控台无法代为执行，请在该站点的单站面板中操作。",
	"channel_monitor_disabled":       "当前站点尚未启用官方渠道监控功能，请在系统设置中开启后再使用。",
	"stage_consumed":                 "暂存的插件包已被读取，请重新上传。",
	"plugin_stage_unavailable":       "无法拉取暂存的插件包，请重新上传。",
	"plugin_stage_hash_mismatch":     "插件包校验和不一致，已拒绝安装。",
}

type ProblemResponse struct {
	Code   string            `json:"code"`
	Hint   string            `json:"hint"`
	ID     string            `json:"request_id"`
	Fields map[string]string `json:"fields,omitempty"`
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	p := &Problem{Status: 502, Code: "service_unavailable"}
	var known *Problem
	if errors.As(err, &known) {
		p = known
	}
	id := Meta(r.Context()).Trace
	slog.Info("operation rejected", "trace_id", id, "status", p.Status, "code", p.Code)
	hint := errorHints[p.Code]
	if hint == "" {
		hint = "服务暂不可用，请稍后再试。"
	}
	WriteJSON(w, p.Status, ProblemResponse{Code: p.Code, Hint: hint, ID: id, Fields: p.Fields})
}

func WriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

func Send[T any](w http.ResponseWriter, status int, data T, err error) error {
	if err == nil {
		WriteJSON(w, status, data)
	}
	return err
}

func DecodeBody[T any](r *http.Request) (T, error) {
	var out T
	if strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0] != "application/json" {
		return out, Fail(415, "json_required")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, MaxBody+1))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF {
		return out, Fail(400, "invalid_input")
	}
	return out, nil
}

func DecodeBodyInto[T any](r *http.Request, output *T) error {
	value, err := DecodeBody[T](r)
	if err == nil {
		*output = value
	}
	return err
}

type UpstreamStatus struct{ Status int }

func (e UpstreamStatus) Error() string { return "upstream request failed" }

func TranslateUpstream(err error) error {
	var e UpstreamStatus
	if errors.As(err, &e) {
		switch e.Status {
		case 400, 422:
			return Fail(e.Status, "operation_rejected")
		case 409:
			return Fail(409, "conflict")
		case 401:
			return Fail(401, "sign_in_required")
		case 403:
			return Fail(e.Status, "not_allowed")
		case 423:
			return Fail(423, "official_confirmation_required")
		case 404:
			return Fail(404, "not_found")
		case 429:
			return Fail(429, "rate_limited")
		case 502, 503, 504:
			return Fail(http.StatusBadGateway, "upstream_unavailable")
		}
	}
	return err
}
