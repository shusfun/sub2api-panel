package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
)

const (
	// DefaultSiteOfficialPort is the default loopback port of a local Sub2API instance.
	DefaultSiteOfficialPort = 8080

	envSiteAdminKeyFile        = "GATE_SITE_ADMIN_KEY_FILE"
	envSiteOfficialURL         = "GATE_SITE_OFFICIAL_URL"
	envSiteOfficialPort        = "GATE_SITE_OFFICIAL_PORT"
	envOfficialDatabaseURL     = "GATE_OFFICIAL_DATABASE_URL"
	envOfficialDatabaseURLFile = "GATE_OFFICIAL_DATABASE_URL_FILE"
	envSiteOnePanelDB          = "GATE_SITE_ONEPANEL_DB"
	envSiteOnePanelAppsDir     = "GATE_SITE_ONEPANEL_APPS_DIR"
	envSiteComposeDirs         = "GATE_SITE_COMPOSE_DIRS"
	envSiteSystemdUnits        = "GATE_SITE_SYSTEMD_UNITS"
	maxAdminKeyFileBytes       = 4096
	maxDSNFileBytes            = 4096
)

var (
	// ErrInsecureKeyFileMode indicates the admin key file is readable/writable by group or others.
	ErrInsecureKeyFileMode = errors.New("gate: site admin key file must have 0600 permissions")
	// ErrInvalidOfficialURL indicates the configured official site URL is invalid or non-loopback.
	ErrInvalidOfficialURL = errors.New("gate: site official url must be a loopback http(s) origin")
	// ErrInvalidAdminKey indicates the admin key file is empty, not a regular file, or malformed.
	ErrInvalidAdminKey = errors.New("gate: invalid site admin key file")
	// ErrInvalidDatabaseURLFile indicates the official database DSN file is empty, not a regular file, or malformed.
	ErrInvalidDatabaseURLFile = errors.New("gate: invalid official database url file")
)

// SecretString wraps a sensitive credential so it is never emitted into logs,
// reports, fmt output, or JSON payloads.
type SecretString struct {
	value string
}

// NewSecretString wraps raw as a redacted SecretString.
func NewSecretString(raw string) SecretString {
	return SecretString{value: strings.TrimSpace(raw)}
}

// Reveal returns the underlying secret value for direct local authentication only.
func (s SecretString) Reveal() string { return s.value }

// IsEmpty reports whether the secret contains no value.
func (s SecretString) IsEmpty() bool { return s.value == "" }

// String prevents accidental logging of the secret.
func (s SecretString) String() string {
	if s.value == "" {
		return ""
	}
	return "[REDACTED]"
}

// GoString prevents accidental %#v formatting leaks.
func (s SecretString) GoString() string { return s.String() }

// MarshalJSON ensures secrets are never serialized into JSON responses or reports.
func (s SecretString) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// LocalConfig holds host-local credentials and connection endpoints used by Gate
// collectors and command executors. None of these fields are ever sent to center.
type LocalConfig struct {
	SiteOfficialURL         string
	SiteAdminKeyFile        string
	AdminKey                SecretString
	OfficialDatabaseURLFile string
	OfficialDatabaseURL     SecretString
	SiteOnePanelDB          string
	SiteOnePanelAppsDir     string
	SiteComposeDirs         []string
	SiteSystemdUnits        []string
}

// LoadLocalConfig resolves host-local official API URL, read-only database DSN,
// and site admin key from Gate config and environment variables.
// Precedence: environment variable > config file > default loopback URL.
func LoadLocalConfig(cfg Config) (LocalConfig, error) {
	return loadLocalConfig(cfg, os.Getenv, runtime.GOOS != "windows")
}

func loadLocalConfig(cfg Config, getenv func(string) string, enforceUnixPerm bool) (LocalConfig, error) {
	officialURL, err := resolveOfficialURL(cfg, getenv)
	if err != nil {
		return LocalConfig{}, err
	}

	keyFile := strings.TrimSpace(getenv(envSiteAdminKeyFile))
	if keyFile == "" {
		keyFile = strings.TrimSpace(cfg.SiteAdminKeyFile)
	}
	var adminKey SecretString
	if keyFile != "" {
		rawKey, err := ReadAdminKeyFile(keyFile, enforceUnixPerm)
		if err != nil {
			return LocalConfig{}, err
		}
		adminKey = rawKey
	}

	dbURLFile := strings.TrimSpace(getenv(envOfficialDatabaseURLFile))
	if dbURLFile == "" {
		dbURLFile = strings.TrimSpace(cfg.OfficialDatabaseURLFile)
	}
	var dbURL SecretString
	if rawEnv := strings.TrimSpace(getenv(envOfficialDatabaseURL)); rawEnv != "" {
		dbURL = NewSecretString(rawEnv)
	} else if dbURLFile != "" {
		loaded, err := ReadSecretFile(dbURLFile, enforceUnixPerm, maxDSNFileBytes, ErrInvalidDatabaseURLFile)
		if err != nil {
			return LocalConfig{}, err
		}
		dbURL = loaded
	} else if rawCfg := strings.TrimSpace(cfg.OfficialDatabaseURL); rawCfg != "" {
		dbURL = NewSecretString(rawCfg)
	}
	onePanelDB := strings.TrimSpace(getenv(envSiteOnePanelDB))
	if onePanelDB == "" {
		onePanelDB = strings.TrimSpace(cfg.SiteOnePanelDB)
	}
	onePanelAppsDir := strings.TrimSpace(getenv(envSiteOnePanelAppsDir))
	if onePanelAppsDir == "" {
		onePanelAppsDir = strings.TrimSpace(cfg.SiteOnePanelAppsDir)
	}
	composeDirs := splitCSVEnv(getenv(envSiteComposeDirs))
	if len(composeDirs) == 0 {
		composeDirs = cleanNonEmptyStrings(cfg.SiteComposeDirs)
	}
	systemdUnits := splitCSVEnv(getenv(envSiteSystemdUnits))
	if len(systemdUnits) == 0 {
		systemdUnits = cleanNonEmptyStrings(cfg.SiteSystemdUnits)
	}
	return LocalConfig{
		SiteOfficialURL:         officialURL,
		SiteAdminKeyFile:        keyFile,
		AdminKey:                adminKey,
		OfficialDatabaseURLFile: dbURLFile,
		OfficialDatabaseURL:     dbURL,
		SiteOnePanelDB:          onePanelDB,
		SiteOnePanelAppsDir:     onePanelAppsDir,
		SiteComposeDirs:         composeDirs,
		SiteSystemdUnits:        systemdUnits,
	}, nil
}

func splitCSVEnv(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return cleanNonEmptyStrings(strings.Split(raw, ","))
}

func cleanNonEmptyStrings(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveOfficialURL(cfg Config, getenv func(string) string) (string, error) {
	raw := strings.TrimSpace(getenv(envSiteOfficialURL))
	if raw == "" {
		raw = strings.TrimSpace(cfg.SiteOfficialURL)
	}
	if raw == "" {
		port := cfg.SiteOfficialPort
		if rawPort := strings.TrimSpace(getenv(envSiteOfficialPort)); rawPort != "" {
			parsed, err := strconv.Atoi(rawPort)
			if err != nil || parsed < 1 || parsed > 65535 {
				return "", ErrInvalidOfficialURL
			}
			port = parsed
		}
		if port == 0 {
			port = DefaultSiteOfficialPort
		}
		if port < 1 || port > 65535 {
			return "", ErrInvalidOfficialURL
		}
		raw = fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	return ValidateLocalOfficialURL(raw)
}

// ValidateLocalOfficialURL verifies raw is a clean loopback http/https origin.
func ValidateLocalOfficialURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", ErrInvalidOfficialURL
	}
	if !fleetprotoIsLoopback(u.String()) {
		return "", ErrInvalidOfficialURL
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// fleetprotoIsLoopback is a local wrapper matching fleetproto.IsLoopbackURL semantics
// without duplicating IP parsing subtleties.
func fleetprotoIsLoopback(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	return false
}

// ReadAdminKeyFile loads a site admin API key from a regular file.
// When enforceUnixPerm is true (non-Windows hosts), any group/world permission bits
// (mode & 0o077 != 0) are rejected to require strict 0600 (or 0400) protection.
func ReadAdminKeyFile(path string, enforceUnixPerm bool) (SecretString, error) {
	return ReadSecretFile(path, enforceUnixPerm, maxAdminKeyFileBytes, ErrInvalidAdminKey)
}

// ReadSecretFile loads a single-line secret (such as an admin API key or read-only
// database DSN) from a regular file with optional strict 0600/0400 permission checks.
func ReadSecretFile(path string, enforceUnixPerm bool, maxBytes int64, invalidErr error) (SecretString, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return SecretString{}, invalidErr
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return SecretString{}, fmt.Errorf("gate: stat secret file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return SecretString{}, invalidErr
	}
	if err := checkSecretFileMode(info.Mode().Perm(), enforceUnixPerm); err != nil {
		return SecretString{}, err
	}
	if info.Size() <= 0 || info.Size() > maxBytes {
		return SecretString{}, invalidErr
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		return SecretString{}, fmt.Errorf("gate: read secret file: %w", err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t ") {
		return SecretString{}, invalidErr
	}
	return NewSecretString(trimmed), nil
}

func checkSecretFileMode(perm os.FileMode, enforceUnixPerm bool) error {
	if !enforceUnixPerm {
		return nil
	}
	if perm&0o077 != 0 {
		return ErrInsecureKeyFileMode
	}
	return nil
}

// RedactSecret scrubs all occurrences of secret from s before logging or returning messages.
func RedactSecret(s, secret string) string {
	if s == "" || secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[REDACTED]")
}
