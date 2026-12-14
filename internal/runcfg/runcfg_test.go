package runcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAndCommandLine(t *testing.T) {
	// Missing name
	if msg := Validate(RunConfig{Type: "gotest"}); msg == "" {
		t.Fatal("expected validation error for empty name")
	}
	// Go test command line
	rc := RunConfig{
		ID: "rc1", Name: "TestCalcRefund", Type: "gotest",
		Params: map[string]any{"kind": "package", "package": "./internal/refund", "pattern": "TestCalcRefund", "toolArgs": "-v -race"},
	}
	argv, err := CommandLine(rc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cmd := strings.Join(argv, " ")
	if cmd != "go test -v -race ./internal/refund -run TestCalcRefund" {
		t.Fatalf("unexpected gotest cmd: %s", cmd)
	}

	// Remote delve requires host & port
	if msg := Validate(RunConfig{Name: "Remote", Type: "remote", Params: map[string]any{"host": "10.0.0.1"}}); msg == "" {
		t.Fatal("expected missing port validation error")
	}
	remPreview := Preview(RunConfig{Name: "Remote", Type: "remote", Params: map[string]any{"host": "10.0.0.1", "port": "2345"}})
	if remPreview != "dlv connect 10.0.0.1:2345" {
		t.Fatalf("unexpected remote preview: %s", remPreview)
	}

	// Clone deep-copies params
	cp := Clone(rc)
	cp.Params["pattern"] = "Other"
	if rc.Params["pattern"] != "TestCalcRefund" {
		t.Fatal("expected Clone to isolate Params map")
	}
}

func TestDetectProjectRunConfigs(t *testing.T) {
	tmp := t.TempDir()
	mustWrite := func(rel, body string) {
		full := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Multi-module monorepo: Go server + pnpm/Vite web + Flutter mobile + Docker Compose + HTTP file
	mustWrite("server/go.mod", "module example.com/server\n")
	mustWrite("server/cmd/api/main.go", "package main\nfunc main(){}\n")
	mustWrite("web/package.json", `{"name":"web","scripts":{"dev":"vite","build":"vite build","test":"vitest"}}`)
	mustWrite("web/pnpm-lock.yaml", "lockfileVersion: 9.0\n")
	mustWrite("client-mobile/pubspec.yaml", "name: mobile\ndependencies:\n  flutter:\n    sdk: flutter\n")
	mustWrite("deploy/docker-compose.yml", "services:\n  db:\n    image: postgres\n")
	mustWrite("api/orders.http", "GET http://localhost:8080/health\n")

	cfgs := Detect("mono", tmp)
	if len(cfgs) < 6 {
		t.Fatalf("expected >= 6 detected run configs, got %d: %+v", len(cfgs), cfgs)
	}
	joined := ""
	for _, rc := range cfgs {
		joined += rc.Type + ":" + rc.Name + " | "
	}
	for _, want := range []string{"gobuild:server/api (main)", "gotest:server: go test ./...", "npm:web: dev (pnpm)", "vitest:web: test", "shell:client-mobile: flutter run", "compose:docker-compose (deploy)", "http:HTTP: orders.http"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected detected config %q in %s", want, joined)
		}
	}
}
