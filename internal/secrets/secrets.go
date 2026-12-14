package secrets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// Ref is serialized in JSON files instead of plaintext secrets (§5.2).
type Ref struct {
	Keychain string `json:"$keychain"`
}

// Vault wraps mygo.Secrets with an in-memory fallback when running headless/tests
// or when the OS credential store returns ErrUnsupported.
type Vault struct {
	mu       sync.RWMutex
	mem      map[string]string
	useOS    bool
	service  string
	revealed map[string]struct{}
}

// NewVault creates a Vault backed by mygo.Secrets (when useOS is true).
func NewVault(service string, useOS bool) *Vault {
	if service == "" {
		service = "dev.omni.ide"
	}
	return &Vault{
		mem:      make(map[string]string),
		useOS:    useOS,
		service:  service,
		revealed: make(map[string]struct{}),
	}
}

// Set stores a secret value under key.
func (v *Vault) Set(key, val string) error {
	v.mu.Lock()
	v.mem[key] = val
	if len(val) >= 4 {
		v.revealed[val] = struct{}{}
	}
	v.mu.Unlock()
	if v.useOS {
		err := mygo.Secrets.Service(v.service).Set(key, []byte(val))
		if err != nil && !errors.Is(err, errors.ErrUnsupported) {
			return err
		}
	}
	return nil
}

// Get retrieves a secret by key.
func (v *Vault) Get(key string) (string, error) {
	v.mu.RLock()
	if val, ok := v.mem[key]; ok {
		v.mu.RUnlock()
		return val, nil
	}
	v.mu.RUnlock()
	if v.useOS {
		b, err := mygo.Secrets.Service(v.service).Get(key)
		if err == nil {
			val := string(b)
			v.mu.Lock()
			v.mem[key] = val
			if len(val) >= 4 {
				v.revealed[val] = struct{}{}
			}
			v.mu.Unlock()
			return val, nil
		}
		if !errors.Is(err, errors.ErrUnsupported) {
			return "", err
		}
	}
	return "", mygo.ErrSecretNotFound
}

// Delete removes a secret by key.
func (v *Vault) Delete(key string) error {
	v.mu.Lock()
	delete(v.mem, key)
	v.mu.Unlock()
	if v.useOS {
		err := mygo.Secrets.Service(v.service).Delete(key)
		if err != nil && !errors.Is(err, errors.ErrUnsupported) {
			return err
		}
	}
	return nil
}

// Mask replaces all known secret values in s with "••••" so secrets never leak
// into UI logs, request histories, or Agent contexts.
func (v *Vault) Mask(s string) string {
	if s == "" {
		return s
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := s
	for sec := range v.revealed {
		if sec != "" && strings.Contains(out, sec) {
			out = strings.ReplaceAll(out, sec, "••••")
		}
	}
	return out
}

// ProjectHash returns a short stable hash for keychain key scoping (§5.2).
func ProjectHash(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:3])
}

// Key builders matching §5.2.
func ProviderKey(providerID string) string           { return "provider/" + providerID + "/apiKey" }
func HTTPKey(projHash, env, name string) string      { return "http/" + projHash + "/" + env + "/" + name }
func EnvKey(projHash, cfgID, name string) string     { return "env/" + projHash + "/" + cfgID + "/" + name }
func DBPasswordKey(sourceID string) string           { return "db/" + sourceID + "/password" }
func SSHPassphraseKey(host string) string            { return "ssh/" + host + "/passphrase" }
func SSHPasswordKey(host string) string              { return "ssh/" + host + "/password" }
func BotTokenKey(connectorID string) string          { return "bot/" + connectorID + "/token" }
