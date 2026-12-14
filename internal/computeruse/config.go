package computeruse

import (
	"os"
	"strings"

	"omni/internal/store"
)

// CoreProtectedApps are unbypassable sensitive macOS apps/bundle IDs that Computer Use
// is NEVER permitted to capture or interact with, regardless of user mode or configuration.
var CoreProtectedApps = []string{
	"1Password",
	"com.agilebits.onepassword7",
	"com.1password.1password",
	"Keychain Access",
	"com.apple.keychainaccess",
	"SecurityAgent",
	"com.apple.SecurityAgent",
	"CoreServicesUIAgent",
}

// Config is the persisted Computer Use configuration stored in ~/.omni/computer_use.json.
type Config struct {
	Enabled               bool     `json:"enabled"`
	RequireApprovalForAct bool     `json:"requireApprovalForAct"`
	MaxImageDim           int      `json:"maxImageDim"`
	BlockedApps           []string `json:"blockedApps"`
}

// DefaultConfig returns safe defaults (disabled until opted in, sensitive apps blocked).
func DefaultConfig() Config {
	return Config{
		Enabled:               false,
		RequireApprovalForAct: false,
		MaxImageDim:           1280,
		BlockedApps: []string{
			"System Settings",
			"com.apple.systempreferences",
			"Passwords",
			"com.apple.Passwords",
		},
	}
}

// LoadConfig loads ~/.omni/computer_use.json or falls back to DefaultConfig.
func LoadConfig() Config {
	cfg := DefaultConfig()
	if err := store.ReadJSON(store.ComputerUsePath(), &cfg); err != nil {
		if os.IsNotExist(err) {
			return cfg
		}
		return cfg
	}
	if cfg.MaxImageDim < 640 || cfg.MaxImageDim > 2560 {
		cfg.MaxImageDim = 1280
	}
	return cfg
}

// SaveConfig atomically writes cfg to ~/.omni/computer_use.json.
func SaveConfig(cfg Config) error {
	if cfg.MaxImageDim < 640 || cfg.MaxImageDim > 2560 {
		cfg.MaxImageDim = 1280
	}
	return store.WriteJSONAtomic(store.ComputerUsePath(), cfg)
}

// IsAppBlocked checks whether appName or bundleID matches either the immutable
// CoreProtectedApps list or the user-configured BlockedApps list.
func (c Config) IsAppBlocked(appName, bundleID string) (blocked bool, matchedRule string) {
	nameLow := strings.ToLower(strings.TrimSpace(appName))
	bundleLow := strings.ToLower(strings.TrimSpace(bundleID))
	if nameLow == "" && bundleLow == "" {
		return false, ""
	}
	checkList := func(rules []string) (bool, string) {
		for _, r := range rules {
			rule := strings.TrimSpace(r)
			if rule == "" {
				continue
			}
			rl := strings.ToLower(rule)
			if nameLow != "" && (nameLow == rl || strings.Contains(nameLow, rl)) {
				return true, rule
			}
			if bundleLow != "" && (bundleLow == rl || strings.Contains(bundleLow, rl)) {
				return true, rule
			}
		}
		return false, ""
	}
	if ok, rule := checkList(CoreProtectedApps); ok {
		return true, rule
	}
	return checkList(c.BlockedApps)
}
