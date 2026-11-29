package platformcfg

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	toml "github.com/pelletier/go-toml/v2"
)

//go:embed defaults.toml
var defaultTOML []byte

var (
	platformIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	hexColorPattern   = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	validAccountTypes = map[string]bool{
		"oauth": true, "setup-token": true, "apikey": true,
		"upstream": true, "bedrock": true, "service_account": true,
	}
)

// Spec 描述单个平台在后端校验与前端展示中的统一元数据。
type Spec struct {
	ID           string   `toml:"id" json:"id"`
	Label        string   `toml:"label" json:"label"`
	Short        string   `toml:"short" json:"short"`
	ColorLight   string   `toml:"color_light" json:"color_light"`
	ColorDark    string   `toml:"color_dark" json:"color_dark"`
	IconURL      string   `toml:"icon_url" json:"icon_url,omitempty"`
	AccountTypes []string `toml:"account_types" json:"account_types,omitempty"`
	AllowAccount bool     `toml:"allow_account" json:"allow_account"`
	AllowGroup   bool     `toml:"allow_group" json:"allow_group"`
}

type fileDoc struct {
	Schema    int    `toml:"schema"`
	Platforms []Spec `toml:"platforms"`
}

type snapshot struct {
	list   []Spec
	byID   map[string]Spec
	mod    time.Time
	exists bool
}

// Registry 读取内置默认平台并按 mtime 热合并 PANEL_DATA_DIR/managed/platforms.toml。
type Registry struct {
	path     string
	defaults []Spec

	mu    sync.RWMutex
	cache snapshot
}

func New(dataDir string) *Registry {
	defs, err := parseDoc(defaultTOML)
	if err != nil {
		panic("invalid embedded platforms defaults.toml: " + err.Error())
	}
	var customPath string
	if dir := strings.TrimSpace(dataDir); dir != "" {
		customPath = filepath.Join(dir, "managed", "platforms.toml")
	}
	r := &Registry{
		path:     customPath,
		defaults: defs,
		cache:    buildSnapshot(defs, time.Time{}, false),
	}
	r.reloadIfNeeded()
	return r
}

// List 返回当前生效的完整平台目录（副本）。
func (r *Registry) List() []Spec {
	r.reloadIfNeeded()
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Spec, len(r.cache.list))
	copy(out, r.cache.list)
	return out
}

// ValidAccountPlatform 判断平台是否允许创建/编辑上游账号。
func (r *Registry) ValidAccountPlatform(id string) bool {
	r.reloadIfNeeded()
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.cache.byID[id]
	return ok && spec.AllowAccount
}

// ValidGroupPlatform 判断平台是否允许用于调度分组。
func (r *Registry) ValidGroupPlatform(id string) bool {
	r.reloadIfNeeded()
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.cache.byID[id]
	return ok && spec.AllowGroup
}

func (r *Registry) reloadIfNeeded() {
	if r.path == "" {
		return
	}
	info, err := os.Stat(r.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			r.mu.RLock()
			wasPresent := r.cache.exists
			r.mu.RUnlock()
			if wasPresent {
				r.mu.Lock()
				r.cache = buildSnapshot(r.defaults, time.Time{}, false)
				r.mu.Unlock()
			}
		}
		return
	}
	mod := info.ModTime()
	r.mu.RLock()
	unchanged := r.cache.exists && r.cache.mod.Equal(mod)
	r.mu.RUnlock()
	if unchanged {
		return
	}
	raw, readErr := os.ReadFile(r.path)
	if readErr != nil {
		slog.Warn("read managed platforms.toml failed", "path", r.path, "err", readErr)
		return
	}
	overrides, parseErr := parseDoc(raw)
	if parseErr != nil {
		slog.Warn("invalid managed platforms.toml, keeping previous platform registry", "path", r.path, "err", parseErr)
		return
	}
	merged := mergeSpecs(r.defaults, overrides)
	r.mu.Lock()
	r.cache = buildSnapshot(merged, mod, true)
	r.mu.Unlock()
}

func parseDoc(raw []byte) ([]Spec, error) {
	var doc fileDoc
	dec := toml.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if doc.Schema != 1 {
		return nil, fmt.Errorf("unsupported schema %d (want 1)", doc.Schema)
	}
	seen := make(map[string]bool, len(doc.Platforms))
	out := make([]Spec, 0, len(doc.Platforms))
	for i, s := range doc.Platforms {
		s.ID = strings.TrimSpace(s.ID)
		s.Label = strings.TrimSpace(s.Label)
		s.Short = strings.TrimSpace(s.Short)
		s.ColorLight = strings.TrimSpace(s.ColorLight)
		s.ColorDark = strings.TrimSpace(s.ColorDark)
		s.IconURL = strings.TrimSpace(s.IconURL)
		if !platformIDPattern.MatchString(s.ID) {
			return nil, fmt.Errorf("platforms[%d]: invalid id %q", i, s.ID)
		}
		if seen[s.ID] {
			return nil, fmt.Errorf("platforms[%d]: duplicate id %q", i, s.ID)
		}
		seen[s.ID] = true
		if s.Label == "" || len(s.Label) > 64 {
			return nil, fmt.Errorf("platforms[%d]: invalid label for %q", i, s.ID)
		}
		if s.Short == "" {
			s.Short = strings.ToUpper(s.ID[:1])
		}
		if !hexColorPattern.MatchString(s.ColorLight) || !hexColorPattern.MatchString(s.ColorDark) {
			return nil, fmt.Errorf("platforms[%d]: invalid hex color for %q", i, s.ID)
		}
		if !validIconURL(s.IconURL) {
			return nil, fmt.Errorf("platforms[%d]: invalid icon_url for %q", i, s.ID)
		}
		for _, t := range s.AccountTypes {
			if !validAccountTypes[t] {
				return nil, fmt.Errorf("platforms[%d]: unsupported account_type %q", i, t)
			}
		}
		if len(s.AccountTypes) == 0 && s.AllowAccount {
			s.AccountTypes = []string{"apikey", "upstream"}
		}
		out = append(out, s)
	}
	return out, nil
}

func validIconURL(raw string) bool {
	if raw == "" {
		return true
	}
	if len(raw) > 16384 || strings.ContainsAny(raw, "\r\n\t") {
		return false
	}
	if strings.HasPrefix(raw, "/") {
		return !strings.HasPrefix(raw, "//") && !strings.Contains(raw, "\\")
	}
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return len(raw) > 10
	}
	return strings.HasPrefix(raw, "data:image/svg+xml") ||
		strings.HasPrefix(raw, "data:image/png") ||
		strings.HasPrefix(raw, "data:image/webp")
}

func mergeSpecs(base, overrides []Spec) []Spec {
	out := make([]Spec, len(base))
	copy(out, base)
	indexByID := make(map[string]int, len(out))
	for i, s := range out {
		indexByID[s.ID] = i
	}
	for _, ov := range overrides {
		if idx, ok := indexByID[ov.ID]; ok {
			out[idx] = ov
		} else {
			indexByID[ov.ID] = len(out)
			out = append(out, ov)
		}
	}
	return out
}

func buildSnapshot(list []Spec, mod time.Time, exists bool) snapshot {
	byID := make(map[string]Spec, len(list))
	for _, s := range list {
		byID[s.ID] = s
	}
	return snapshot{list: list, byID: byID, mod: mod, exists: exists}
}
