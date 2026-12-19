package accounts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"omni/internal/store"
)

// PlatformAccount represents one isolated creator or e-commerce store account
// with its own persistent browser profile directory, optional proxy, and Vault credential ref.
type PlatformAccount struct {
	ID           string    `json:"id"`
	Platform     string    `json:"platform"` // douyin | kuaishou | hongguo | shipinhao | xiaohongshu | tiktok | doudian | taobao | pdd | shopify | amazon | jimeng | kling
	Name         string    `json:"name"`
	AuthMode     string    `json:"authMode"` // "browser_profile" | "api_key" | "oauth"
	ProfileDir   string    `json:"profileDir,omitempty"`
	ProxyURL     string    `json:"proxyUrl,omitempty"`
	VaultKeyRef  string    `json:"vaultKeyRef,omitempty"`
	SessionState string    `json:"sessionState"` // "valid" | "expired" | "captcha" | "unknown"
	RateLimitRPM int       `json:"rateLimitRpm,omitempty"`
	Production   bool      `json:"production"`
	LastChecked  time.Time `json:"lastChecked,omitempty"`
	Notes        string    `json:"notes,omitempty"`
}

// VaultKey returns the canonical Vault key name for an account's API key / token.
func VaultKey(accountID string) string {
	return "account." + strings.TrimSpace(accountID) + ".secret"
}

// AccountsPath returns ~/.omni/accounts.json.
func AccountsPath() string {
	return filepath.Join(store.HomeDir(), "accounts.json")
}

// ProfilesRootDir returns ~/.omni/profiles.
func ProfilesRootDir() string {
	return filepath.Join(store.HomeDir(), "profiles")
}

// Store manages persisted multi-platform accounts and isolated browser profile directories.
type Store struct {
	mu       sync.RWMutex
	path     string
	accounts []*PlatformAccount
}

// NewStore creates a Store backed by path (defaults to ~/.omni/accounts.json).
func NewStore(path string) *Store {
	if strings.TrimSpace(path) == "" {
		path = AccountsPath()
	}
	return &Store{path: path}
}

// Load reads accounts from disk (silently starting empty if file does not exist).
func (st *Store) Load() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	var list []*PlatformAccount
	if err := store.ReadJSON(st.path, &list); err != nil {
		if os.IsNotExist(err) {
			st.accounts = nil
			return nil
		}
		return err
	}
	st.accounts = list
	return nil
}

// Save atomically persists all accounts to disk.
func (st *Store) Save() error {
	st.mu.RLock()
	cp := make([]*PlatformAccount, len(st.accounts))
	for i, a := range st.accounts {
		c := *a
		cp[i] = &c
	}
	path := st.path
	st.mu.RUnlock()
	return store.WriteJSONAtomic(path, cp)
}

// List returns shallow copies of all configured accounts.
func (st *Store) List() []PlatformAccount {
	st.mu.RLock()
	defer st.mu.RUnlock()
	out := make([]PlatformAccount, 0, len(st.accounts))
	for _, a := range st.accounts {
		if a != nil {
			out = append(out, *a)
		}
	}
	return out
}

// ByID looks up an account by ID.
func (st *Store) ByID(id string) (PlatformAccount, bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	for _, a := range st.accounts {
		if a != nil && a.ID == id {
			return *a, true
		}
	}
	return PlatformAccount{}, false
}

// ByPlatform returns all accounts matching platform (case-insensitive).
func (st *Store) ByPlatform(platform string) []PlatformAccount {
	st.mu.RLock()
	defer st.mu.RUnlock()
	var out []PlatformAccount
	for _, a := range st.accounts {
		if a != nil && strings.EqualFold(a.Platform, platform) {
			out = append(out, *a)
		}
	}
	return out
}

// Upsert creates or updates an account, ensuring a unique isolated ProfileDir when AuthMode is browser_profile.
func (st *Store) Upsert(a PlatformAccount) (PlatformAccount, error) {
	a.Platform = strings.ToLower(strings.TrimSpace(a.Platform))
	a.Name = strings.TrimSpace(a.Name)
	if a.Platform == "" || a.Name == "" {
		return PlatformAccount{}, fmt.Errorf("account platform and name are required")
	}
	if a.ID == "" {
		a.ID = fmt.Sprintf("acc_%s_%d", sanitizeID(a.Platform), time.Now().UnixNano()%1_000_000)
	}
	if a.AuthMode == "" {
		a.AuthMode = "browser_profile"
	}
	if a.SessionState == "" {
		a.SessionState = "unknown"
	}
	if a.RateLimitRPM <= 0 {
		a.RateLimitRPM = 20
	}
	if a.AuthMode == "browser_profile" && strings.TrimSpace(a.ProfileDir) == "" {
		a.ProfileDir = filepath.Join(ProfilesRootDir(), sanitizeID(a.ID))
	}
	if a.ProfileDir != "" {
		if err := os.MkdirAll(a.ProfileDir, 0o700); err != nil {
			return PlatformAccount{}, fmt.Errorf("create isolated profile dir: %w", err)
		}
	}

	st.mu.Lock()
	updated := false
	for i, cur := range st.accounts {
		if cur != nil && cur.ID == a.ID {
			cp := a
			st.accounts[i] = &cp
			updated = true
			break
		}
	}
	if !updated {
		cp := a
		st.accounts = append(st.accounts, &cp)
	}
	st.mu.Unlock()
	return a, st.Save()
}

// Delete removes an account by ID (preserves profile directory on disk for safety).
func (st *Store) Delete(id string) error {
	st.mu.Lock()
	kept := st.accounts[:0]
	for _, a := range st.accounts {
		if a != nil && a.ID == id {
			continue
		}
		kept = append(kept, a)
	}
	st.accounts = kept
	st.mu.Unlock()
	return st.Save()
}

// UpdateSessionState updates session health status and last-checked timestamp.
func (st *Store) UpdateSessionState(id, state string) error {
	st.mu.Lock()
	for _, a := range st.accounts {
		if a != nil && a.ID == id {
			a.SessionState = state
			a.LastChecked = time.Now().UTC()
			break
		}
	}
	st.mu.Unlock()
	return st.Save()
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_-")
	if out == "" {
		return "default"
	}
	return out
}
