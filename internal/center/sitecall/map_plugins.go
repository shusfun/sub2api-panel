package sitecall

import (
	"encoding/json"
	"strconv"
	"strings"
)

func init() {
	RegisterPlugins(DefaultRegistry())
}

// GatewayPluginManifestView is the allowlisted manifest summary exposed to the panel.
// Internal packaging fields (runtimes, files) are intentionally omitted.
type GatewayPluginManifestView struct {
	SchemaVersion int                       `json:"schema_version"`
	ID            string                    `json:"id"`
	Name          string                    `json:"name"`
	Version       string                    `json:"version"`
	Description   string                    `json:"description,omitempty"`
	Author        string                    `json:"author,omitempty"`
	Requires      GatewayPluginRequiresView `json:"requires"`
	Capabilities  []GatewayPluginCapView    `json:"capabilities"`
	HasUI         bool                      `json:"has_ui"`
}

// GatewayPluginRequiresView summarizes plugin compatibility declarations.
type GatewayPluginRequiresView struct {
	Sub2API                   string   `json:"sub2api"`
	RecommendedSub2APIVersion string   `json:"recommended_sub2api_version,omitempty"`
	TestedSub2APIVersions     []string `json:"tested_sub2api_versions,omitempty"`
	PluginProtocol            int      `json:"plugin_protocol"`
	TransportAPI              int      `json:"transport_api"`
	UIBridge                  int      `json:"ui_bridge"`
}

// GatewayPluginCapView describes one capability declared by a plugin.
type GatewayPluginCapView struct {
	ID          string `json:"id"`
	Platform    string `json:"platform"`
	AccountType string `json:"account_type"`
}

// GatewayPluginBindingView represents one plugin capability binding.
type GatewayPluginBindingView struct {
	ID             string `json:"id"`
	Capability     string `json:"capability"`
	Platform       string `json:"platform"`
	AccountType    string `json:"account_type"`
	Enabled        bool   `json:"enabled"`
	RolloutPercent int    `json:"rollout_percent"`
}

// GatewayPluginCompatView holds the compatibility assessment reported by official Sub2API.
type GatewayPluginCompatView struct {
	Compatible         bool   `json:"compatible"`
	Tested             bool   `json:"tested"`
	Status             string `json:"status"`
	Message            string `json:"message"`
	CurrentSub2API     string `json:"current_sub2api_version"`
	RequiredSub2API    string `json:"required_sub2api_version"`
	RecommendedSub2API string `json:"recommended_sub2api_version"`
	PluginProtocol     int    `json:"plugin_protocol"`
	TransportAPI       int    `json:"transport_api"`
	UIBridge           int    `json:"ui_bridge"`
}

// GatewayPluginView is the strictly whitelisted panel representation of an official PluginInstallation.
// All site-local numeric identifiers are mapped to strings.
type GatewayPluginView struct {
	ID              string                     `json:"id"`
	PluginKey       string                     `json:"plugin_key"`
	Name            string                     `json:"name"`
	Version         string                     `json:"version"`
	Description     string                     `json:"description"`
	Author          string                     `json:"author"`
	BinarySHA256    string                     `json:"binary_sha256,omitempty"`
	SignatureStatus string                     `json:"signature_status"`
	State           string                     `json:"state"`
	LastError       string                     `json:"last_error,omitempty"`
	InstalledAt     string                     `json:"installed_at,omitempty"`
	EnabledAt       *string                    `json:"enabled_at,omitempty"`
	UpdatedAt       string                     `json:"updated_at,omitempty"`
	Manifest        GatewayPluginManifestView  `json:"manifest"`
	Bindings        []GatewayPluginBindingView `json:"bindings"`
	Compatibility   GatewayPluginCompatView    `json:"compatibility"`
	RuntimeHealthy  bool                       `json:"runtime_healthy"`
	RuntimeMessage  string                     `json:"runtime_message,omitempty"`
}

// GatewayPluginListView wraps a list of GatewayPluginView items.
type GatewayPluginListView struct {
	Items []GatewayPluginView `json:"items"`
}

// GatewayPluginConfigView carries Gate-redacted plugin configuration JSON and sensitive path metadata.
type GatewayPluginConfigView struct {
	Config           json.RawMessage `json:"config"`
	SensitiveFields  []string        `json:"sensitive_fields"`
	ConfiguredFields []string        `json:"configured_fields"`
}

// GatewayPluginTestView holds the sanitized result of POST /api/v1/admin/plugins/:id/test.
type GatewayPluginTestView struct {
	Success        bool   `json:"success"`
	MessageSummary string `json:"message_summary"`
	LatencyMS      int64  `json:"latency_ms"`
}

// GatewayPluginStatusView holds the sanitized result of GET /api/v1/admin/plugins/:id/status.
type GatewayPluginStatusView struct {
	Healthy        bool   `json:"healthy"`
	MessageSummary string `json:"message_summary"`
}

// GatewayPluginUISessionView carries a validated standalone plugin UI session payload.
type GatewayPluginUISessionView struct {
	URL             string `json:"url"`
	BridgeToken     string `json:"bridge_token"`
	UIBridgeVersion int    `json:"ui_bridge_version"`
	ExpiresAt       string `json:"expires_at"`
}

// GatewayPluginAckView represents a successful delete acknowledgement.
type GatewayPluginAckView struct {
	OK bool `json:"ok"`
}

type officialPluginInstallation struct {
	ID              int64                   `json:"id"`
	PluginKey       string                  `json:"plugin_key"`
	Name            string                  `json:"name"`
	Version         string                  `json:"version"`
	Description     string                  `json:"description"`
	Author          string                  `json:"author"`
	BinarySHA256    string                  `json:"binary_sha256"`
	SignatureStatus string                  `json:"signature_status"`
	State           string                  `json:"state"`
	LastError       string                  `json:"last_error"`
	InstalledAt     string                  `json:"installed_at"`
	EnabledAt       *string                 `json:"enabled_at"`
	UpdatedAt       string                  `json:"updated_at"`
	Manifest        officialPluginManifest  `json:"manifest"`
	Bindings        []officialPluginBinding `json:"bindings"`
	Compatibility   GatewayPluginCompatView `json:"compatibility"`
	RuntimeHealthy  bool                    `json:"runtime_healthy"`
	RuntimeMessage  string                  `json:"runtime_message"`
}

type officialPluginManifest struct {
	SchemaVersion int                       `json:"schema_version"`
	ID            string                    `json:"id"`
	Name          string                    `json:"name"`
	Version       string                    `json:"version"`
	Description   string                    `json:"description"`
	Author        string                    `json:"author"`
	Requires      GatewayPluginRequiresView `json:"requires"`
	Capabilities  []GatewayPluginCapView    `json:"capabilities"`
	UI            struct {
		Entrypoint string `json:"entrypoint"`
	} `json:"ui"`
}

type officialPluginBinding struct {
	ID             int64  `json:"id"`
	Capability     string `json:"capability"`
	Platform       string `json:"platform"`
	AccountType    string `json:"account_type"`
	Enabled        bool   `json:"enabled"`
	RolloutPercent int    `json:"rollout_percent"`
}

func mapOfficialPlugin(in officialPluginInstallation) (GatewayPluginView, error) {
	if in.ID <= 0 {
		return GatewayPluginView{}, ErrInvalidPayload
	}
	caps := in.Manifest.Capabilities
	if caps == nil {
		caps = []GatewayPluginCapView{}
	}
	bindings := make([]GatewayPluginBindingView, 0, len(in.Bindings))
	for _, b := range in.Bindings {
		bindings = append(bindings, GatewayPluginBindingView{
			ID:             strconv.FormatInt(b.ID, 10),
			Capability:     b.Capability,
			Platform:       b.Platform,
			AccountType:    b.AccountType,
			Enabled:        b.Enabled,
			RolloutPercent: b.RolloutPercent,
		})
	}
	tested := in.Manifest.Requires.TestedSub2APIVersions
	if tested == nil {
		tested = []string{}
	}
	return GatewayPluginView{
		ID:              strconv.FormatInt(in.ID, 10),
		PluginKey:       in.PluginKey,
		Name:            in.Name,
		Version:         in.Version,
		Description:     in.Description,
		Author:          in.Author,
		BinarySHA256:    in.BinarySHA256,
		SignatureStatus: in.SignatureStatus,
		State:           in.State,
		LastError:       summarizePluginText(in.LastError, 300),
		InstalledAt:     in.InstalledAt,
		EnabledAt:       in.EnabledAt,
		UpdatedAt:       in.UpdatedAt,
		Manifest: GatewayPluginManifestView{
			SchemaVersion: in.Manifest.SchemaVersion,
			ID:            in.Manifest.ID,
			Name:          in.Manifest.Name,
			Version:       in.Manifest.Version,
			Description:   in.Manifest.Description,
			Author:        in.Manifest.Author,
			Requires: GatewayPluginRequiresView{
				Sub2API:                   in.Manifest.Requires.Sub2API,
				RecommendedSub2APIVersion: in.Manifest.Requires.RecommendedSub2APIVersion,
				TestedSub2APIVersions:     tested,
				PluginProtocol:            in.Manifest.Requires.PluginProtocol,
				TransportAPI:              in.Manifest.Requires.TransportAPI,
				UIBridge:                  in.Manifest.Requires.UIBridge,
			},
			Capabilities: caps,
			HasUI:        strings.TrimSpace(in.Manifest.UI.Entrypoint) != "",
		},
		Bindings:       bindings,
		Compatibility:  in.Compatibility,
		RuntimeHealthy: in.RuntimeHealthy,
		RuntimeMessage: summarizePluginText(in.RuntimeMessage, 240),
	}, nil
}

func summarizePluginText(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return s
}

func mapPluginConfigRaw(raw json.RawMessage) (any, error) {
	var view GatewayPluginConfigView
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, ErrInvalidPayload
	}
	trimmed := strings.TrimSpace(string(view.Config))
	if trimmed == "" || trimmed == "null" {
		view.Config = json.RawMessage(`{}`)
	} else {
		var check map[string]json.RawMessage
		if err := json.Unmarshal(view.Config, &check); err != nil || check == nil {
			return nil, ErrInvalidPayload
		}
	}
	if view.SensitiveFields == nil {
		view.SensitiveFields = []string{}
	}
	if view.ConfiguredFields == nil {
		view.ConfiguredFields = []string{}
	}
	return view, nil
}

func mapPluginInstallation(raw json.RawMessage) (any, error) {
	in, err := DecodeOfficialData[officialPluginInstallation](raw)
	if err != nil {
		return nil, err
	}
	return mapOfficialPlugin(in)
}

// RegisterPlugins registers response mappers for all gateway plugin endpoints.
func RegisterPlugins(r *Registry) {
	if r == nil {
		return
	}
	r.MustRegister("plugins.list", func(raw json.RawMessage) (any, error) {
		list, err := DecodeOfficialData[[]officialPluginInstallation](raw)
		if err != nil {
			return nil, err
		}
		items := make([]GatewayPluginView, 0, len(list))
		for _, item := range list {
			mapped, mErr := mapOfficialPlugin(item)
			if mErr != nil {
				return nil, mErr
			}
			items = append(items, mapped)
		}
		return GatewayPluginListView{Items: items}, nil
	})
	r.MustRegister("plugins.get", mapPluginInstallation)
	r.MustRegister("plugins.enable", mapPluginInstallation)
	r.MustRegister("plugins.disable", mapPluginInstallation)
	r.MustRegister("plugins.upload", mapPluginInstallation)
	r.MustRegister("plugins.delete", func(raw json.RawMessage) (any, error) {
		if _, err := DecodeOfficialData[json.RawMessage](raw); err != nil {
			return nil, err
		}
		return GatewayPluginAckView{OK: true}, nil
	})
	r.MustRegister("plugins.config.get", mapPluginConfigRaw)
	r.MustRegister("plugins.config.update", mapPluginConfigRaw)
	r.MustRegister("plugins.test", func(raw json.RawMessage) (any, error) {
		in, err := DecodeOfficialData[struct {
			Success   bool   `json:"success"`
			Message   string `json:"message"`
			LatencyMS int64  `json:"latency_ms"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return GatewayPluginTestView{
			Success:        in.Success,
			MessageSummary: summarizePluginText(in.Message, 300),
			LatencyMS:      in.LatencyMS,
		}, nil
	})
	r.MustRegister("plugins.status", func(raw json.RawMessage) (any, error) {
		in, err := DecodeOfficialData[struct {
			Healthy bool   `json:"healthy"`
			Message string `json:"message"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return GatewayPluginStatusView{
			Healthy:        in.Healthy,
			MessageSummary: summarizePluginText(in.Message, 240),
		}, nil
	})
	r.MustRegister("plugins.ui_session", func(raw json.RawMessage) (any, error) {
		in, err := DecodeOfficialData[GatewayPluginUISessionView](raw)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(in.URL, "/api/v1/plugin-ui/") || strings.Contains(in.URL, "..") {
			return nil, ErrInvalidPayload
		}
		return in, nil
	})
}
