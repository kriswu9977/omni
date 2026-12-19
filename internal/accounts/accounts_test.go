package accounts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreIsolationAndPersistence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	storePath := filepath.Join(home, "accounts.json")

	st := NewStore(storePath)
	a1, err := st.Upsert(PlatformAccount{
		ID:         "doudian_store_a",
		Platform:   "doudian",
		Name:       "自营旗舰店 A",
		ProxyURL:   "http://127.0.0.1:8081",
		Production: true,
	})
	if err != nil {
		t.Fatalf("Upsert a1 failed: %v", err)
	}
	a2, err := st.Upsert(PlatformAccount{
		ID:       "doudian_store_b",
		Platform: "doudian",
		Name:     "矩阵店 B",
		ProxyURL: "http://127.0.0.1:8082",
	})
	if err != nil {
		t.Fatalf("Upsert a2 failed: %v", err)
	}
	if a1.ProfileDir == "" || a2.ProfileDir == "" || a1.ProfileDir == a2.ProfileDir {
		t.Fatalf("expected distinct isolated ProfileDirs, got a1=%q a2=%q", a1.ProfileDir, a2.ProfileDir)
	}
	if _, err := os.Stat(a1.ProfileDir); err != nil {
		t.Fatalf("expected ProfileDir created on disk: %v", err)
	}

	if err := st.UpdateSessionState(a1.ID, "valid"); err != nil {
		t.Fatalf("UpdateSessionState failed: %v", err)
	}

	// Reload from disk and verify persistence
	st2 := NewStore(storePath)
	if err := st2.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	got, ok := st2.ByID(a1.ID)
	if !ok || got.SessionState != "valid" || got.ProxyURL != "http://127.0.0.1:8081" {
		t.Fatalf("reloaded account mismatch: ok=%v got=%+v", ok, got)
	}
	if list := st2.ByPlatform("DOUDIAN"); len(list) != 2 {
		t.Fatalf("expected 2 doudian accounts, got %d", len(list))
	}
}
