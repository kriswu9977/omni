package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// HomeDir returns the Omni user configuration directory (~/.omni).
func HomeDir() string {
	if env := os.Getenv("OMNI_HOME"); env != "" {
		return env
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".omni"
	}
	return filepath.Join(h, ".omni")
}

// WriteJSONAtomic writes v as pretty JSON via temp-file + fsync + atomic rename.
func WriteJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".omni-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// ReadJSON reads JSON from path into dst. Returns os.ErrNotExist if absent.
func ReadJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// AppendJSONL appends a single JSON record as a line to path.
func AppendJSONL(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

// BackupBeforeMigration copies path into ~/.omni/backup/<version>/ before schema migration.
func BackupBeforeMigration(path, version string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	dstDir := filepath.Join(HomeDir(), "backup", version)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dstDir, filepath.Base(path))
	return os.WriteFile(dst, data, 0o600)
}

// SchemaDDL defines the SQLite index tables specified in technical-design.md §5.4.
const SchemaDDL = `
CREATE TABLE IF NOT EXISTS threads (
  id TEXT PRIMARY KEY, project TEXT NOT NULL, workspace TEXT NOT NULL, title TEXT NOT NULL,
  status TEXT NOT NULL,
  pinned INTEGER NOT NULL DEFAULT 0, unread INTEGER NOT NULL DEFAULT 0, archived INTEGER NOT NULL DEFAULT 0,
  parent TEXT, added INTEGER NOT NULL DEFAULT 0, removed INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS threads_by_project ON threads(project, archived, pinned DESC, updated_at DESC);

CREATE TABLE IF NOT EXISTS inbox (
  id TEXT PRIMARY KEY, source TEXT NOT NULL,
  thread TEXT, level TEXT NOT NULL,
  title TEXT NOT NULL, summary TEXT, read INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS usage (
  day TEXT NOT NULL, provider TEXT NOT NULL, model TEXT NOT NULL,
  input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, cost_micros INTEGER NOT NULL,
  PRIMARY KEY (day, provider, model)
);

CREATE TABLE IF NOT EXISTS symbol_cache (
  content_hash BLOB NOT NULL, lang TEXT NOT NULL, ls_version TEXT NOT NULL, symbols BLOB NOT NULL,
  PRIMARY KEY (content_hash, lang, ls_version)
);

CREATE TABLE IF NOT EXISTS audit_index (
  at INTEGER NOT NULL, thread TEXT, actor TEXT NOT NULL, action TEXT NOT NULL,
  production INTEGER NOT NULL, verdict TEXT NOT NULL, file_offset INTEGER NOT NULL
);
`

// LayoutPath returns ~/.omni/layout.json.
func LayoutPath() string { return filepath.Join(HomeDir(), "layout.json") }

// SettingsPath returns ~/.omni/settings.json.
func SettingsPath() string { return filepath.Join(HomeDir(), "settings.json") }

// ProvidersPath returns ~/.omni/providers.json.
func ProvidersPath() string { return filepath.Join(HomeDir(), "providers.json") }

// AgentPrefsPath returns ~/.omni/agent_prefs.json (persists active default provider/model/effort).
func AgentPrefsPath() string { return filepath.Join(HomeDir(), "agent_prefs.json") }

// KeymapPath returns ~/.omni/keymap.json.
func KeymapPath() string { return filepath.Join(HomeDir(), "keymap.json") }

// RecentProjectsPath returns ~/.omni/recent_projects.json.
func RecentProjectsPath() string { return filepath.Join(HomeDir(), "recent_projects.json") }

// ComputerUsePath returns ~/.omni/computer_use.json.
func ComputerUsePath() string { return filepath.Join(HomeDir(), "computer_use.json") }

// VoicePath returns ~/.omni/voice.json.
func VoicePath() string { return filepath.Join(HomeDir(), "voice.json") }

// BinDir returns ~/.omni/bin (for isolated native helpers like omni-cu-helper).
func BinDir() string { return filepath.Join(HomeDir(), "bin") }

// WorkflowsPath returns ~/.omni/workflows.json.
func WorkflowsPath() string { return filepath.Join(HomeDir(), "workflows.json") }

// UserAgentsDir returns ~/.omni/agents (user-scoped custom Claude-style subagent Markdown files).
func UserAgentsDir() string { return filepath.Join(HomeDir(), "agents") }

// AuditLogPath returns ~/.omni/logs/audit.jsonl.
func AuditLogPath() string { return filepath.Join(HomeDir(), "logs", "audit.jsonl") }

// SSHAuditLogPath returns ~/.omni/logs/ssh-audit.log.
func SSHAuditLogPath() string { return filepath.Join(HomeDir(), "logs", "ssh-audit.log") }

// ThreadDir returns ~/.omni/threads/<threadID>.
func ThreadDir(threadID string) string {
	return filepath.Join(HomeDir(), "threads", fmt.Sprintf("%s", threadID))
}
