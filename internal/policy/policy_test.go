package policy

import "testing"

func TestPolicyPrecedenceAndModes(t *testing.T) {
	p := DefaultPolicy()

	// AlwaysDeny blocks even in FullAccess and inside chained commands
	for _, cmd := range []string{"rm -rf /", "git push --force origin main", "git status && rm -rf /tmp/..", "DROP TABLE orders"} {
		v := p.Decide(FullAccess, Action{Kind: Exec, RawCommand: cmd, InWorktree: true})
		if !v.Deny {
			t.Errorf("expected Deny for %q in FullAccess, got %+v", cmd, v)
		}
	}

	// Protected paths always denied for WriteFile
	for _, path := range []string{".env", ".env.production", "config/secrets/key.pem", "deploy/prod/app.yaml", "go.sum"} {
		v := p.Decide(FullAccess, Action{Kind: WriteFile, Path: path, InWorktree: true})
		if !v.Deny {
			t.Errorf("expected Deny for protected path %q, got %+v", path, v)
		}
	}

	// Production resource writes MUST ask even in FullAccess (unbypassable)
	v := p.Decide(FullAccess, Action{Kind: DBWrite, Resource: Resource{Kind: "db", Name: "orders@prod", Production: true}})
	if !v.Ask {
		t.Fatalf("expected Ask for prod DBWrite in FullAccess, got %+v", v)
	}
	v = p.Decide(FullAccess, Action{Kind: HTTPRequest, Resource: Resource{Kind: "http", Name: "prod", Production: true, Method: "POST"}})
	if !v.Ask {
		t.Fatalf("expected Ask for prod HTTP POST in FullAccess, got %+v", v)
	}

	// AskMode: allowlist executes without prompt; non-allowlist asks
	if !p.Decide(AskMode, Action{Kind: Exec, RawCommand: "go test ./internal/refund/..."}).Allow {
		t.Error("expected allowlisted go test to Allow in AskMode")
	}
	if !p.Decide(AskMode, Action{Kind: Exec, RawCommand: "curl https://example.com"}).Ask {
		t.Error("expected non-allowlisted curl to Ask in AskMode")
	}

	// Auto mode: Worktree exec allowed, Push still asks
	if !p.Decide(Auto, Action{Kind: Exec, RawCommand: "npm run build", InWorktree: true}).Allow {
		t.Error("expected Auto+Worktree exec to Allow")
	}
	if !p.Decide(Auto, Action{Kind: Push, InWorktree: true}).Ask {
		t.Error("expected Auto Push to Ask")
	}

	// ReadOnly denies writes
	if !p.Decide(ReadOnly, Action{Kind: WriteFile, Path: "main.go"}).Deny {
		t.Error("expected ReadOnly WriteFile to Deny")
	}
}
