package observe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/plugins/probelmfpd"
)

type probeRequest struct {
	Engine       string `json:"engine"`                  // official | custom | lmfpd
	Model        string `json:"model,omitempty"`         // target model id
	Protocol     string `json:"protocol,omitempty"`      // responses | chat_completions | messages
	SystemPrompt string `json:"system_prompt,omitempty"` // custom system prompt
	Prompt       string `json:"prompt,omitempty"`        // custom user prompt
	Effort       string `json:"effort,omitempty"`        // low | medium | high | xhigh
	MatchKind    string `json:"match_kind,omitempty"`    // contains | exact_number | regex | status_ok
	Expected     string `json:"expected,omitempty"`
}

type probeReportView struct {
	Verdict         string                 `json:"verdict"` // ok | degraded | failed
	Engine          string                 `json:"engine"`
	Model           string                 `json:"model"`
	Effort          string                 `json:"effort,omitempty"`
	DurationMs      int64                  `json:"duration_ms"`
	TTFTMs          int64                  `json:"ttft_ms"`
	InputTokens     int64                  `json:"input_tokens"`
	OutputTokens    int64                  `json:"output_tokens"`
	ReasoningTokens int64                  `json:"reasoning_tokens"`
	CachedTokens    int64                  `json:"cached_tokens"`
	EstimatedMicros int64                  `json:"estimated_micros"`
	Confidence      *float64               `json:"confidence,omitempty"`
	PredictedModel  string                 `json:"predicted_model,omitempty"`
	Summary         string                 `json:"summary"`
	Reply           string                 `json:"reply,omitempty"`
	Candidates      []probelmfpd.Candidate `json:"candidates,omitempty"`
	InspectorScore  *float64               `json:"inspector_score,omitempty"`
	InspectorGrade  string                 `json:"inspector_grade,omitempty"`
}

type probeStreamFrame struct {
	Type    string           `json:"type"` // status | delta | complete | error
	Message string           `json:"message,omitempty"`
	Delta   string           `json:"delta,omitempty"`
	Report  *probeReportView `json:"report,omitempty"`
}

var secretScrubber = regexp.MustCompile(`(?i)(sk-[a-z0-9_-]{8,}|Bearer\s+[a-z0-9._-]{8,})`)

func scrubText(raw string, maxLen int) string {
	clean := secretScrubber.ReplaceAllString(strings.TrimSpace(raw), "[REDACTED]")
	if maxLen > 0 && len(clean) > maxLen {
		return clean[:maxLen] + "…"
	}
	return clean
}

func emitProbeSSE(w http.ResponseWriter, frame probeStreamFrame) {
	raw, err := json.Marshal(frame)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", raw)
	_ = http.NewResponseController(w).Flush()
}

func prepareProbeSSE(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}

func adminMintGroupProbePass(_ *core.Server) core.Task {
	return func(_ http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if !platform.CanAny(a.Operator, platform.ActionPoolWrite) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		if _, err := platform.PathID(r, "id"); err != nil {
			return err
		}
		return platform.Fail(http.StatusNotImplemented, "not_implemented")
	}
}

func adminMintAccountProbePass(_ *core.Server) core.Task {
	return func(_ http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if !platform.CanAny(a.Operator, platform.ActionPoolWrite) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		if _, err := platform.PathID(r, "id"); err != nil {
			return err
		}
		return platform.Fail(http.StatusNotImplemented, "not_implemented")
	}
}

func adminProbeAccount(_ *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if !platform.CanAny(a.Operator, platform.ActionPoolWrite) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		if _, err := platform.PathID(r, "id"); err != nil {
			return err
		}
		if _, err := platform.DecodeBody[probeRequest](r); err != nil {
			return err
		}
		prepareProbeSSE(w)
		emitProbeSSE(w, probeStreamFrame{Type: "error", Message: ErrProbeMovedToGate.Error()})
		return nil
	}
}

func adminProbeGroup(_ *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if !platform.CanAny(a.Operator, platform.ActionPoolWrite) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		if _, err := platform.PathID(r, "id"); err != nil {
			return err
		}
		if _, err := platform.DecodeBody[probeRequest](r); err != nil {
			return err
		}
		prepareProbeSSE(w)
		emitProbeSSE(w, probeStreamFrame{Type: "error", Message: ErrProbeMovedToGate.Error()})
		return nil
	}
}

func defaultModelForPlatform(plat string) string {
	switch plat {
	case "anthropic":
		return "claude-sonnet-4-6"
	case "gemini":
		return "gemini-2.5-pro"
	case "deepseek":
		return "deepseek-chat"
	case "grok":
		return "grok-3"
	default:
		return "gpt-5.4"
	}
}

func defaultProtocolForPlatform(plat string) string {
	switch plat {
	case "anthropic":
		return "messages"
	case "openai", "grok":
		return "responses"
	default:
		return "chat_completions"
	}
}
