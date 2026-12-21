package sitecall

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PluginSecretMask is the sentinel string replacing secret configuration values
// across Gate -> Center -> Browser boundaries. Submitting this sentinel on PUT
// preserves the existing site-local secret value without overwriting it.
const PluginSecretMask = "••••••••"

// MaxPluginUploadBytes bounds a staged .s2plugin archive fetched by Gate.
const MaxPluginUploadBytes int64 = 64 << 20

// PluginStageBlob carries a one-time downloaded .s2plugin package fetched by Gate
// from the center staging area using the device bearer token.
type PluginStageBlob struct {
	Filename string
	Data     []byte
	SHA256   string
}

// PluginStageFetcher downloads a staged plugin package bound to (stageID, opID).
type PluginStageFetcher func(ctx context.Context, stageID, opID string) (PluginStageBlob, error)

type pathParamsCtxKey struct{}

func withPathParams(ctx context.Context, params map[string]string) context.Context {
	if len(params) == 0 {
		return ctx
	}
	cp := make(map[string]string, len(params))
	for k, v := range params {
		cp[k] = v
	}
	return context.WithValue(ctx, pathParamsCtxKey{}, cp)
}

func pathParamFromCtx(ctx context.Context, name string) string {
	m, _ := ctx.Value(pathParamsCtxKey{}).(map[string]string)
	if m == nil {
		return ""
	}
	return m[name]
}

// RedactedPluginConfig wraps a sanitized plugin config JSON object with the
// sorted JSON paths recognized as sensitive and those currently populated.
type RedactedPluginConfig struct {
	Config           map[string]any `json:"config"`
	SensitiveFields  []string       `json:"sensitive_fields"`
	ConfiguredFields []string       `json:"configured_fields"`
}

var (
	reNonAlphaNum = regexp.MustCompile(`[^a-z0-9]+`)
	// Exact lowercased token matches that indicate a secret-bearing config key.
	secretKeyTokens = map[string]bool{
		"secret":        true,
		"secrets":       true,
		"token":         true,
		"tokens":        true,
		"password":      true,
		"passwd":        true,
		"pwd":           true,
		"credential":    true,
		"credentials":   true,
		"apikey":        true,
		"passphrase":    true,
		"cookie":        true,
		"cookies":       true,
		"bearer":        true,
		"authorization": true,
		"dsn":           true,
		"privatekey":    true,
		"accesskey":     true,
		"clientsecret":  true,
		"signingkey":    true,
		"encryptionkey": true,
	}
	// Non-secret suffixes override heuristic matching for metadata fields.
	nonSecretSuffixes = []string{
		"_enabled", "_configured", "_required", "_count", "_ttl", "_seconds",
		"_ms", "_timeout", "_mode", "_type", "_header", "_name", "_label",
		"_url", "_uri", "_endpoint", "_host", "_port", "_path", "_prefix",
		"_version", "_format", "_algorithm", "_expires_at", "_updated_at",
	}
)

// extractSensitiveSchemaPaths collects JSON paths flagged as sensitive in an
// optional JSON-schema-like object embedded in a plugin config (e.g.
// schema.properties.<k>.format == "password" / x-sensitive / sensitive / secret / writeOnly).
func extractSensitiveSchemaPaths(root map[string]any) map[string]bool {
	out := map[string]bool{}
	rawSchema, ok := root["config_schema"].(map[string]any)
	if !ok {
		rawSchema, ok = root["schema"].(map[string]any)
	}
	if !ok {
		return out
	}
	walkSchemaProperties(rawSchema, "", out)
	return out
}

func walkSchemaProperties(node map[string]any, prefix string, out map[string]bool) {
	props, ok := node["properties"].(map[string]any)
	if !ok {
		return
	}
	for k, v := range props {
		prop, ok := v.(map[string]any)
		if !ok {
			continue
		}
		path := joinJSONPath(prefix, k)
		if isSchemaPropSensitive(prop) {
			out[path] = true
		}
		if _, hasNested := prop["properties"].(map[string]any); hasNested {
			walkSchemaProperties(prop, path, out)
		}
		if items, ok := prop["items"].(map[string]any); ok {
			if _, hasNested := items["properties"].(map[string]any); hasNested {
				walkSchemaProperties(items, path+"[*]", out)
			} else if isSchemaPropSensitive(items) {
				out[path+"[*]"] = true
			}
		}
	}
}

func isSchemaPropSensitive(prop map[string]any) bool {
	if f, ok := prop["format"].(string); ok && strings.EqualFold(strings.TrimSpace(f), "password") {
		return true
	}
	for _, flag := range []string{"x-sensitive", "sensitive", "secret", "x-secret", "writeOnly", "write_only"} {
		if b, ok := prop[flag].(bool); ok && b {
			return true
		}
	}
	return false
}

func isSensitiveKeyName(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	for _, suffix := range nonSecretSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return false
		}
	}
	if secretKeyTokens[lower] {
		return true
	}
	// Check exact normalized compound names or underscore/dash/space separated tokens.
	tokens := reNonAlphaNum.Split(lower, -1)
	hasKeyToken := false
	hasPrivateOrAPI := false
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		if secretKeyTokens[tok] {
			return true
		}
		if tok == "key" || tok == "keys" {
			hasKeyToken = true
		}
		if tok == "api" || tok == "private" || tok == "access" || tok == "secret" || tok == "signing" || tok == "encryption" || tok == "auth" || tok == "hmac" || tok == "webhook" || tok == "master" || tok == "admin" || tok == "app" || tok == "client" || tok == "ssh" || tok == "tls" || tok == "ssl" || tok == "cert" {
			hasPrivateOrAPI = true
		}
	}
	if hasKeyToken && (lower == "key" || lower == "keys" || hasPrivateOrAPI || strings.HasSuffix(lower, "_key") || strings.HasSuffix(lower, "-key")) {
		// Keep obviously structural identifiers like "plugin_key", "sort_key", "group_key", "cache_key" unmasked.
		switch lower {
		case "plugin_key", "sort_key", "group_key", "cache_key", "routing_key", "partition_key", "primary_key", "foreign_key", "metric_key", "object_key", "s3_key", "state_key":
			return false
		default:
			return true
		}
	}
	return false
}

func isSchemaSensitivePath(schemaPaths map[string]bool, path string) bool {
	if len(schemaPaths) == 0 || path == "" {
		return false
	}
	if schemaPaths[path] {
		return true
	}
	// Wildcard match for array items: e.g. "headers[0].value" -> "headers[*].value".
	wildcard := normalizeArrayWildcard(path)
	return schemaPaths[wildcard]
}

func normalizeArrayWildcard(path string) string {
	var b strings.Builder
	inBracket := false
	for i := 0; i < len(path); i++ {
		ch := path[i]
		if ch == '[' {
			inBracket = true
			b.WriteString("[*]")
			continue
		}
		if ch == ']' {
			inBracket = false
			continue
		}
		if !inBracket {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func joinJSONPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

// RedactPluginConfig masks secret values inside a plugin configuration object
// recursively across nested objects and arrays.
func RedactPluginConfig(raw json.RawMessage, extraSensitive map[string]bool) (RedactedPluginConfig, error) {
	var root map[string]any
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return RedactedPluginConfig{
			Config:           map[string]any{},
			SensitiveFields:  []string{},
			ConfiguredFields: []string{},
		}, nil
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil || root == nil {
		return RedactedPluginConfig{}, newErr(ErrCodeInvalidResponse)
	}
	schemaPaths := extractSensitiveSchemaPaths(root)
	for k, v := range extraSensitive {
		if v {
			schemaPaths[k] = true
		}
	}
	sensitiveSet := map[string]bool{}
	configuredSet := map[string]bool{}
	sanitized := redactValue(root, "", "", false, schemaPaths, sensitiveSet, configuredSet).(map[string]any)
	return RedactedPluginConfig{
		Config:           sanitized,
		SensitiveFields:  sortedSetKeys(sensitiveSet),
		ConfiguredFields: sortedSetKeys(configuredSet),
	}, nil
}

func redactValue(
	val any,
	key string,
	path string,
	parentSensitive bool,
	schemaPaths map[string]bool,
	sensitiveSet map[string]bool,
	configuredSet map[string]bool,
) any {
	// Skip mutating schema metadata itself so UI can still inspect schema definitions.
	if key == "config_schema" && path == "config_schema" {
		return val
	}
	keySensitive := parentSensitive || (key != "" && isSensitiveKeyName(key)) || isSchemaSensitivePath(schemaPaths, path)

	switch v := val.(type) {
	case map[string]any:
		// Header/entry pairs like {"name": "Authorization", "value": "Bearer xxx"} or {"key": "X-API-Key", "value": "..."}
		pairSensitive := isHeaderPairSensitive(v)
		out := make(map[string]any, len(v))
		for k, child := range v {
			childPath := joinJSONPath(path, k)
			force := pairSensitive && strings.EqualFold(k, "value")
			if keySensitive && isLeafSensitiveContainer(child) {
				out[k] = redactValue(child, k, childPath, true, schemaPaths, sensitiveSet, configuredSet)
				continue
			}
			out[k] = redactValue(child, k, childPath, force, schemaPaths, sensitiveSet, configuredSet)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, elem := range v {
			elemPath := path + "[" + strconv.Itoa(i) + "]"
			out[i] = redactValue(elem, "", elemPath, keySensitive && isScalarString(elem), schemaPaths, sensitiveSet, configuredSet)
		}
		return out
	case string:
		if keySensitive {
			sensitiveSet[path] = true
			if v != "" {
				configuredSet[path] = true
				return PluginSecretMask
			}
			return ""
		}
		return v
	default:
		if keySensitive && v != nil {
			sensitiveSet[path] = true
		}
		return v
	}
}

func isScalarString(v any) bool {
	_, ok := v.(string)
	return ok
}

func isLeafSensitiveContainer(v any) bool {
	switch v.(type) {
	case string, []any:
		return true
	default:
		return false
	}
}

func isHeaderPairSensitive(obj map[string]any) bool {
	if _, hasVal := obj["value"]; !hasVal {
		return false
	}
	for _, k := range []string{"name", "key", "header"} {
		if raw, ok := obj[k].(string); ok && isSensitiveKeyName(raw) {
			return true
		}
	}
	return false
}

// MergePluginConfig merges an incoming config update onto the current local
// plugin config. Any field carrying PluginSecretMask preserves the existing
// secret value at the matching path (objects and arrays included).
func MergePluginConfig(existingRaw, incomingRaw json.RawMessage) (json.RawMessage, error) {
	var existing map[string]any
	if trimmed := strings.TrimSpace(string(existingRaw)); trimmed != "" && trimmed != "null" {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&existing); err != nil {
			existing = map[string]any{}
		}
	}
	if existing == nil {
		existing = map[string]any{}
	}
	var incoming map[string]any
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(string(incomingRaw))))
	dec.UseNumber()
	if err := dec.Decode(&incoming); err != nil || incoming == nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	merged := mergePluginValue(existing, incoming).(map[string]any)
	out, err := json.Marshal(merged)
	if err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	return out, nil
}

func mergePluginValue(existing, incoming any) any {
	switch inc := incoming.(type) {
	case string:
		if inc == PluginSecretMask {
			if exStr, ok := existing.(string); ok {
				return exStr
			}
			return ""
		}
		return inc
	case map[string]any:
		exMap, _ := existing.(map[string]any)
		out := make(map[string]any, len(inc))
		for k, v := range inc {
			var exChild any
			if exMap != nil {
				exChild = exMap[k]
			}
			out[k] = mergePluginValue(exChild, v)
		}
		return out
	case []any:
		exSlice, _ := existing.([]any)
		out := make([]any, len(inc))
		for i, v := range inc {
			var exChild any
			if i < len(exSlice) {
				exChild = exSlice[i]
			}
			out[i] = mergePluginValue(exChild, v)
		}
		return out
	default:
		return incoming
	}
}

func sortedSetKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
