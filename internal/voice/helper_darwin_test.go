//go:build darwin

package voice

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHelperInfoPlistContainsPrivacyDescriptions(t *testing.T) {
	for _, want := range []string{
		helperBundleID,
		"<key>LSUIElement</key>",
		"<key>NSMicrophoneUsageDescription</key>",
		"<key>NSSpeechRecognitionUsageDescription</key>",
	} {
		if !strings.Contains(helperInfoPlist, want) {
			t.Fatalf("helperInfoPlist missing required entry %q", want)
		}
	}
}

func TestNewHelperIPCPathsLength(t *testing.T) {
	sockPath, errPath := newHelperIPCPaths()
	if len(sockPath) >= 100 {
		t.Fatalf("unix socket path too long for macOS sun_path (104 bytes): len=%d (%s)", len(sockPath), sockPath)
	}
	if !strings.HasSuffix(sockPath, ".sock") || !strings.HasSuffix(errPath, ".err") {
		t.Fatalf("unexpected IPC paths: sock=%q err=%q", sockPath, errPath)
	}
}

func TestDarwinEnsureHelperBundleAndSocketIPC(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("OMNI_HOME", tmpHome)

	b := &DarwinBackend{}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	appPath, err := b.EnsureHelper(ctx)
	if err != nil {
		t.Fatalf("EnsureHelper failed: %v", err)
	}
	if filepath.Base(appPath) != helperAppName {
		t.Fatalf("expected bundle name %s, got %s", helperAppName, appPath)
	}
	binPath := helperAppExecutable(appPath)
	if st, err := os.Stat(binPath); err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		t.Fatalf("expected executable helper at %s, err=%v", binPath, err)
	}
	plistBytes, err := os.ReadFile(helperAppPlist(appPath))
	if err != nil {
		t.Fatalf("missing bundle Info.plist: %v", err)
	}
	if !strings.Contains(string(plistBytes), "NSSpeechRecognitionUsageDescription") {
		t.Fatalf("bundle Info.plist missing NSSpeechRecognitionUsageDescription")
	}

	// Second call should hit cache instantly
	t0 := time.Now()
	appPath2, err := b.EnsureHelper(ctx)
	if err != nil {
		t.Fatalf("cached EnsureHelper failed: %v", err)
	}
	if appPath2 != appPath {
		t.Fatalf("cached path mismatch: %q vs %q", appPath2, appPath)
	}
	if time.Since(t0) > 2*time.Second {
		t.Fatalf("expected cached EnsureHelper to return immediately, took %v", time.Since(t0))
	}

	// 1. Verify direct stdout mode works cleanly in any environment
	out, err := exec.CommandContext(ctx, binPath, "permissions").CombinedOutput()
	if err != nil {
		t.Fatalf("helper stdout permissions failed: %v (%s)", err, string(out))
	}
	var stdoutPerms Permissions
	if uerr := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &stdoutPerms); uerr != nil || !stdoutPerms.HelperReady {
		t.Fatalf("unexpected stdout permissions payload: %q (err=%v)", string(out), uerr)
	}

	// 2. Verify Unix domain socket IPC protocol with the compiled helper (`permissions` without --prompt)
	t.Run("UnixSocketIPC", func(t *testing.T) {
		sockPath, _ := newHelperIPCPaths()
		_ = os.Remove(sockPath)
		defer os.Remove(sockPath)

		ln, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("net.Listen unix: %v", err)
		}
		defer ln.Close()

		cmd := exec.CommandContext(ctx, binPath, "permissions", "--sock", sockPath, "--parent-pid", strconv.Itoa(os.Getpid()))
		var stderrBuf strings.Builder
		cmd.Stderr = &stderrBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start helper: %v", err)
		}
		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()

		if uln, ok := ln.(*net.UnixListener); ok {
			_ = uln.SetDeadline(time.Now().Add(5 * time.Second))
		}
		conn, err := ln.Accept()
		if err != nil {
			var werr error
			select {
			case werr = <-waitCh:
			case <-time.After(1 * time.Second):
			}
			if strings.Contains(stderrBuf.String(), "Operation not permitted") {
				t.Skipf("skipping unix socket connect under restricted sandbox: %s", strings.TrimSpace(stderrBuf.String()))
			}
			t.Fatalf("accept helper socket: %v (waitErr=%v, stderr=%q)", err, werr, stderrBuf.String())
		}
		defer conn.Close()
		defer func() { <-waitCh }()

		sc := bufio.NewScanner(conn)
		var sawReady bool
		var gotPID int
		var perms Permissions
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var env struct {
				Kind string `json:"kind"`
				PID  int    `json:"pid"`
			}
			if json.Unmarshal([]byte(line), &env) == nil && env.Kind == "ready" {
				sawReady = true
				gotPID = env.PID
				continue
			}
			if json.Unmarshal([]byte(line), &perms) == nil && perms.HelperReady {
				break
			}
		}
		if !sawReady || gotPID <= 1 {
			t.Fatalf("expected ready handshake with helper pid, sawReady=%v pid=%d", sawReady, gotPID)
		}
		if !perms.HelperReady || perms.Microphone == "" || perms.Speech == "" {
			t.Fatalf("unexpected permissions payload over socket: %+v", perms)
		}
	})

	// 3. Verify full LaunchServices `.app` launch + Unix socket IPC end-to-end
	t.Run("LaunchServicesCheckPermissions", func(t *testing.T) {
		perms, err := b.CheckPermissions(ctx, false)
		if err != nil {
			if strings.Contains(err.Error(), "kLSNoExecutableErr") || strings.Contains(err.Error(), "Operation not permitted") {
				t.Skipf("skipping LaunchServices check under restricted sandbox: %v", err)
			}
			t.Fatalf("CheckPermissions via LaunchServices failed: %v", err)
		}
		if !perms.HelperReady || perms.Microphone == "" || perms.Speech == "" {
			t.Fatalf("unexpected LaunchServices permissions payload: %+v", perms)
		}
	})
}
