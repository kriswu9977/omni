package settings

import (
	"strings"
	"testing"
)

func TestSessionPendingInstantSearchAndReset(t *testing.T) {
	applied := map[string]any{}
	defs := []Def{
		{ID: "ui.theme", Page: "appearance", Title: "主题", Default: "dark", Instant: true},
		{ID: "sftp.doubleClick", Page: "ssh", Title: "SFTP 双击行为", Default: "只读预览", Keywords: "sftp preview"},
		{ID: "api.secret", Page: "models", Title: "密钥", Default: "secret", Secret: true},
	}
	s := NewSession(defs, nil, func(id string, v any) { applied[id] = v })

	// Instant setting applies immediately without marking pending
	s.Set("ui.theme", "light")
	if applied["ui.theme"] != "light" || s.IsModified("ui.theme") {
		t.Fatalf("expected instant apply without pending flag")
	}

	// Non-instant setting stays pending until Apply or Revert
	s.Set("sftp.doubleClick", "下载到本地")
	if !s.IsModified("sftp.doubleClick") || s.DirtyPages()["ssh"] != 1 {
		t.Fatalf("expected ssh page dirty")
	}
	// Reverting back to base clears modified state
	s.Set("sftp.doubleClick", "只读预览")
	if s.IsModified("sftp.doubleClick") {
		t.Fatalf("expected modified cleared when set back to base")
	}

	// Search by ID matches ssh page
	if hits := s.Search("sftp.doubleClick"); hits["ssh"] != 1 {
		t.Fatalf("expected ssh hit=1, got %v", hits)
	}

	// Export excludes secrets
	raw, err := s.ExportJSON()
	if err != nil {
		t.Fatalf("export err: %v", err)
	}
	if strings.Contains(raw, "api.secret") {
		t.Fatalf("secret setting must not be exported: %s", raw)
	}

	// ResetAllDefaults restores theme
	s.ResetAllDefaults()
	if s.Get("ui.theme") != "dark" {
		t.Fatalf("expected ui.theme reset to dark, got %v", s.Get("ui.theme"))
	}
}
