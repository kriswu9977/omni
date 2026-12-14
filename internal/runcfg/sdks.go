package runcfg

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// SDKOption describes one discovered (or user-added) local SDK / toolchain version for a language.
type SDKOption struct {
	LangID  string `json:"lang_id"` // "java" | "go" | "ts" | "python" | "rust"
	ID      string `json:"id"`      // canonical home directory or interpreter binary path
	Version string `json:"version"` // e.g. "1.8.0_401", "21.0.5", "1.27.3", "v22.11.0", "3.12.4"
	Label   string `json:"label"`   // concise human display e.g. "JDK 8 (1.8.0_401)"
	Path    string `json:"path"`    // full path on disk
	Source  string `json:"source"`  // "JDK" | "Homebrew" | "Toolchain" | "nvm" | "venv" | "Custom"
}

// DetectedProjectLang describes one language detected inside a project (including multi-module workspaces).
type DetectedProjectLang struct {
	LangID       string // "java" | "go" | "ts" | "python" | "rust"
	Name         string // "Java / Kotlin" | "Go" | "TypeScript / Node.js" | "Python" | "Rust"
	SDKTitle     string // "JDK" | "Go SDK (GOROOT)" | "Node.js" | "Python 解释器" | "Rust 工具链"
	Marker       string // relative marker file e.g. "platform/pom.xml" or "go.mod"
	RequiredHint string // e.g. "pom.xml 要求 Java 8" or "go.mod 要求 Go 1.24"
	PreferredID  string // auto-selected best matching SDKOption.ID
}

var (
	reGoModVer    = regexp.MustCompile(`(?m)^go\s+([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)
	reNodeVerPath = regexp.MustCompile(`v?([0-9]+\.[0-9]+\.[0-9]+)`)
	rePyVerPath   = regexp.MustCompile(`([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)
)

// LangSDKMeta returns the display name and SDK title for a supported language ID.
func LangSDKMeta(langID string) (name, sdkTitle string) {
	switch langID {
	case "java":
		return "Java / Kotlin", "JDK"
	case "go":
		return "Go", "Go SDK (GOROOT)"
	case "ts":
		return "TypeScript / JavaScript", "Node.js"
	case "python":
		return "Python", "Python 解释器"
	case "rust":
		return "Rust", "Rust 工具链"
	default:
		return strings.ToUpper(langID), "SDK"
	}
}

// DiscoverAllLocalSDKs scans standard macOS/Linux locations for ALL installed versions of
// Java (JDK), Go, Node.js (TS/JS), Python, and Rust SDKs.
func DiscoverAllLocalSDKs(projectDir string) map[string][]SDKOption {
	return map[string][]SDKOption{
		"java":   discoverJavaSDKs(),
		"go":     discoverGoSDKs(),
		"ts":     discoverNodeSDKs(),
		"python": discoverPythonSDKs(projectDir),
		"rust":   discoverRustSDKs(),
	}
}

func discoverJavaSDKs() []SDKOption {
	jdks := DiscoverLocalJDKs()
	out := make([]SDKOption, 0, len(jdks))
	for _, j := range jdks {
		src := "JVM"
		switch {
		case strings.Contains(j.Home, "homebrew"):
			src = "Homebrew"
		case strings.Contains(j.Home, ".sdkman"):
			src = "SDKMAN"
		case strings.Contains(j.Home, ".jenv"):
			src = "jenv"
		case strings.Contains(j.Home, ".asdf"):
			src = "asdf"
		case strings.Contains(j.Home, ".mise"):
			src = "mise"
		}
		ver := fmt.Sprintf("%d", j.Major)
		if idx1, idx2 := strings.IndexByte(j.Label, '('), strings.IndexByte(j.Label, ')'); idx1 >= 0 && idx2 > idx1 {
			ver = j.Label[idx1+1 : idx2]
		}
		out = append(out, SDKOption{
			LangID:  "java",
			ID:      j.Home,
			Version: ver,
			Label:   j.Label,
			Path:    j.Home,
			Source:  src,
		})
	}
	return out
}

func discoverGoSDKs() []SDKOption {
	var roots []struct{ dir, src string }
	add := func(d, src string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		if fi, err := os.Stat(filepath.Join(d, "bin", "go")); err != nil || fi.IsDir() {
			return
		}
		if realP, err := filepath.EvalSymlinks(d); err == nil && realP != "" {
			if fi, serr := os.Stat(filepath.Join(realP, "bin", "go")); serr == nil && !fi.IsDir() {
				d = realP
			}
		}
		roots = append(roots, struct{ dir, src string }{filepath.Clean(d), src})
	}

	if gr := strings.TrimSpace(runtime.GOROOT()); gr != "" {
		add(gr, "GOROOT")
	}
	if p, err := exec.LookPath("go"); err == nil && p != "" {
		if rp, rerr := filepath.EvalSymlinks(p); rerr == nil && rp != "" {
			p = rp
		}
		add(filepath.Dir(filepath.Dir(p)), "PATH")
	}
	home, _ := os.UserHomeDir()
	globs := []struct{ pat, src string }{
		{"/opt/homebrew/opt/go*/libexec", "Homebrew"},
		{"/opt/homebrew/Cellar/go*/*/libexec", "Homebrew"},
		{"/usr/local/go", "System"},
	}
	if home != "" {
		globs = append(globs,
			struct{ pat, src string }{filepath.Join(home, "go", "pkg", "mod", "golang.org", "toolchain@*"), "Toolchain"},
			struct{ pat, src string }{filepath.Join(home, "sdk", "go*"), "go-sdk"},
			struct{ pat, src string }{filepath.Join(home, ".gvm", "gos", "go*"), "gvm"},
			struct{ pat, src string }{filepath.Join(home, ".asdf", "installs", "golang", "*", "go"), "asdf"},
			struct{ pat, src string }{filepath.Join(home, ".mise", "installs", "go", "*"), "mise"},
		)
	}
	for _, g := range globs {
		matches, _ := filepath.Glob(g.pat)
		for _, m := range matches {
			add(m, g.src)
		}
	}

	seen := map[string]bool{}
	var out []SDKOption
	for _, r := range roots {
		if seen[r.dir] {
			continue
		}
		seen[r.dir] = true
		ver := readGoSDKVersion(r.dir)
		label := "Go"
		if ver != "" {
			label = "Go " + ver
		} else {
			label = "Go (" + filepath.Base(r.dir) + ")"
		}
		if r.src != "" && r.src != "GOROOT" && r.src != "PATH" {
			label += " · " + r.src
		}
		out = append(out, SDKOption{
			LangID:  "go",
			ID:      r.dir,
			Version: ver,
			Label:   label,
			Path:    r.dir,
			Source:  r.src,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Version != out[j].Version {
			return compareDottedDesc(out[i].Version, out[j].Version)
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func readGoSDKVersion(goroot string) string {
	if raw, err := os.ReadFile(filepath.Join(goroot, "VERSION")); err == nil {
		line := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
		if strings.HasPrefix(line, "go") {
			return strings.TrimPrefix(line, "go")
		}
	}
	if m := reNodeVerPath.FindStringSubmatch(filepath.Base(goroot)); len(m) == 2 {
		return m[1]
	}
	return ""
}

func discoverNodeSDKs() []SDKOption {
	var bins []struct{ path, src string }
	add := func(p, src string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if fi, err := os.Stat(p); err != nil || fi.IsDir() {
			return
		}
		if rp, err := filepath.EvalSymlinks(p); err == nil && rp != "" {
			if fi, serr := os.Stat(rp); serr == nil && !fi.IsDir() {
				p = rp
			}
		}
		bins = append(bins, struct{ path, src string }{filepath.Clean(p), src})
	}
	if p, err := exec.LookPath("node"); err == nil {
		add(p, "PATH")
	}
	home, _ := os.UserHomeDir()
	globs := []struct{ pat, src string }{
		{"/opt/homebrew/opt/node*/bin/node", "Homebrew"},
		{"/opt/homebrew/Cellar/node*/*/bin/node", "Homebrew"},
		{"/usr/local/bin/node", "System"},
	}
	if home != "" {
		globs = append(globs,
			struct{ pat, src string }{filepath.Join(home, ".nvm", "versions", "node", "*", "bin", "node"), "nvm"},
			struct{ pat, src string }{filepath.Join(home, ".fnm", "node-versions", "*", "installation", "bin", "node"), "fnm"},
			struct{ pat, src string }{filepath.Join(home, ".volta", "tools", "image", "node", "*", "bin", "node"), "Volta"},
			struct{ pat, src string }{filepath.Join(home, ".asdf", "installs", "nodejs", "*", "bin", "node"), "asdf"},
			struct{ pat, src string }{filepath.Join(home, ".mise", "installs", "node", "*", "bin", "node"), "mise"},
		)
	}
	for _, g := range globs {
		matches, _ := filepath.Glob(g.pat)
		for _, m := range matches {
			add(m, g.src)
		}
	}

	seen := map[string]bool{}
	var out []SDKOption
	for _, b := range bins {
		if seen[b.path] {
			continue
		}
		seen[b.path] = true
		ver := inferNodeVersion(b.path)
		label := "Node.js"
		if ver != "" {
			label = "Node v" + strings.TrimPrefix(ver, "v")
		}
		if b.src != "" && b.src != "PATH" {
			label += " · " + b.src
		}
		out = append(out, SDKOption{
			LangID:  "ts",
			ID:      b.path,
			Version: strings.TrimPrefix(ver, "v"),
			Label:   label,
			Path:    b.path,
			Source:  b.src,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Version != out[j].Version {
			return compareDottedDesc(out[i].Version, out[j].Version)
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func inferNodeVersion(nodeBin string) string {
	if m := reNodeVerPath.FindStringSubmatch(nodeBin); len(m) == 2 {
		return m[1]
	}
	// Quick fallback to `node -v` (takes ~15ms, cached on scan)
	if out, err := exec.Command(nodeBin, "-v").Output(); err == nil {
		return strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	}
	return ""
}

func discoverPythonSDKs(projectDir string) []SDKOption {
	var bins []struct{ path, src string }
	add := func(p, src string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if fi, err := os.Stat(p); err != nil || fi.IsDir() {
			return
		}
		// Keep venv symlink path intact (do not dereference venv python to system python!)
		if src != "venv" {
			if rp, err := filepath.EvalSymlinks(p); err == nil && rp != "" {
				if fi, serr := os.Stat(rp); serr == nil && !fi.IsDir() {
					p = rp
				}
			}
		}
		bins = append(bins, struct{ path, src string }{filepath.Clean(p), src})
	}
	if projectDir != "" {
		for _, v := range []string{".venv", "venv", ".env"} {
			add(filepath.Join(projectDir, v, "bin", "python"), "venv")
			add(filepath.Join(projectDir, v, "bin", "python3"), "venv")
		}
	}
	if p, err := exec.LookPath("python3"); err == nil {
		add(p, "PATH")
	}
	home, _ := os.UserHomeDir()
	globs := []struct{ pat, src string }{
		{"/opt/homebrew/bin/python3.*", "Homebrew"},
		{"/usr/local/bin/python3.*", "System"},
	}
	if home != "" {
		globs = append(globs,
			struct{ pat, src string }{filepath.Join(home, ".pyenv", "versions", "*", "bin", "python"), "pyenv"},
			struct{ pat, src string }{filepath.Join(home, "miniconda3", "envs", "*", "bin", "python"), "conda"},
			struct{ pat, src string }{filepath.Join(home, "anaconda3", "envs", "*", "bin", "python"), "conda"},
		)
	}
	for _, g := range globs {
		matches, _ := filepath.Glob(g.pat)
		for _, m := range matches {
			if strings.HasSuffix(m, "-config") {
				continue
			}
			add(m, g.src)
		}
	}

	seen := map[string]bool{}
	var out []SDKOption
	for _, b := range bins {
		if seen[b.path] {
			continue
		}
		seen[b.path] = true
		ver := ""
		if m := rePyVerPath.FindStringSubmatch(b.path); len(m) == 2 {
			ver = m[1]
		}
		label := "Python"
		if ver != "" {
			label = "Python " + ver
		}
		if b.src == "venv" {
			label = ".venv · " + label
		} else if b.src != "" && b.src != "PATH" {
			label += " · " + b.src
		}
		out = append(out, SDKOption{
			LangID:  "python",
			ID:      b.path,
			Version: ver,
			Label:   label,
			Path:    b.path,
			Source:  b.src,
		})
	}
	return out
}

func discoverRustSDKs() []SDKOption {
	var out []SDKOption
	seen := map[string]bool{}
	home, _ := os.UserHomeDir()
	if home != "" {
		matches, _ := filepath.Glob(filepath.Join(home, ".rustup", "toolchains", "*"))
		for _, m := range matches {
			if fi, err := os.Stat(filepath.Join(m, "bin", "rustc")); err == nil && !fi.IsDir() {
				clean := filepath.Clean(m)
				if !seen[clean] {
					seen[clean] = true
					base := filepath.Base(clean)
					out = append(out, SDKOption{
						LangID:  "rust",
						ID:      clean,
						Version: base,
						Label:   "Rust (" + base + ")",
						Path:    clean,
						Source:  "rustup",
					})
				}
			}
		}
	}
	if p, err := exec.LookPath("rustc"); err == nil && p != "" {
		dir := filepath.Clean(filepath.Dir(filepath.Dir(p)))
		if !seen[dir] {
			out = append(out, SDKOption{
				LangID: "rust",
				ID:     dir,
				Label:  "Rust (PATH)",
				Path:   dir,
				Source: "PATH",
			})
		}
	}
	return out
}

// InspectCustomSDK validates a user-chosen local SDK directory or binary and produces an SDKOption.
func InspectCustomSDK(langID, chosen string) (SDKOption, error) {
	chosen = strings.TrimSpace(chosen)
	if chosen == "" {
		return SDKOption{}, fmt.Errorf("SDK path is empty")
	}
	if strings.HasPrefix(chosen, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			chosen = filepath.Join(home, chosen[2:])
		}
	}
	chosen = filepath.Clean(chosen)
	fi, err := os.Stat(chosen)
	if err != nil {
		return SDKOption{}, err
	}

	switch langID {
	case "java":
		home := chosen
		if !fi.IsDir() {
			home = filepath.Dir(filepath.Dir(chosen))
		} else if _, serr := os.Stat(filepath.Join(home, "Contents", "Home", "bin", "java")); serr == nil {
			home = filepath.Join(home, "Contents", "Home")
		}
		if _, serr := os.Stat(filepath.Join(home, "bin", "java")); serr != nil {
			return SDKOption{}, fmt.Errorf("未在所选目录中找到 bin/java：%s", chosen)
		}
		major, rawVer := inspectJDKVersion(home)
		lbl := filepath.Base(home)
		if rawVer != "" {
			lbl = fmt.Sprintf("JDK %d (%s) · 自定义", major, rawVer)
		} else if major > 0 {
			lbl = fmt.Sprintf("JDK %d · 自定义", major)
		}
		return SDKOption{LangID: "java", ID: home, Version: rawVer, Label: lbl, Path: home, Source: "Custom"}, nil

	case "go":
		goroot := chosen
		if !fi.IsDir() {
			goroot = filepath.Dir(filepath.Dir(chosen))
		}
		if _, serr := os.Stat(filepath.Join(goroot, "bin", "go")); serr != nil {
			return SDKOption{}, fmt.Errorf("未在所选目录中找到 bin/go：%s", chosen)
		}
		ver := readGoSDKVersion(goroot)
		lbl := "Go · 自定义"
		if ver != "" {
			lbl = "Go " + ver + " · 自定义"
		}
		return SDKOption{LangID: "go", ID: goroot, Version: ver, Label: lbl, Path: goroot, Source: "Custom"}, nil

	case "ts":
		bin := chosen
		if fi.IsDir() {
			for _, cand := range []string{filepath.Join(chosen, "bin", "node"), filepath.Join(chosen, "node")} {
				if _, serr := os.Stat(cand); serr == nil {
					bin = cand
					break
				}
			}
		}
		if _, serr := os.Stat(bin); serr != nil {
			return SDKOption{}, fmt.Errorf("未找到 node 可执行文件：%s", chosen)
		}
		ver := inferNodeVersion(bin)
		lbl := "Node.js · 自定义"
		if ver != "" {
			lbl = "Node v" + ver + " · 自定义"
		}
		return SDKOption{LangID: "ts", ID: bin, Version: ver, Label: lbl, Path: bin, Source: "Custom"}, nil

	case "python":
		bin := chosen
		if fi.IsDir() {
			for _, cand := range []string{filepath.Join(chosen, "bin", "python3"), filepath.Join(chosen, "bin", "python")} {
				if _, serr := os.Stat(cand); serr == nil {
					bin = cand
					break
				}
			}
		}
		if _, serr := os.Stat(bin); serr != nil {
			return SDKOption{}, fmt.Errorf("未找到 python 可执行文件：%s", chosen)
		}
		ver := ""
		if m := rePyVerPath.FindStringSubmatch(bin); len(m) == 2 {
			ver = m[1]
		}
		lbl := "Python · 自定义"
		if ver != "" {
			lbl = "Python " + ver + " · 自定义"
		}
		return SDKOption{LangID: "python", ID: bin, Version: ver, Label: lbl, Path: bin, Source: "Custom"}, nil

	default:
		return SDKOption{LangID: langID, ID: chosen, Label: filepath.Base(chosen) + " · 自定义", Path: chosen, Source: "Custom"}, nil
	}
}

// DetectProjectLanguages inspects root AND sub-modules (depth <= 2) of a project to discover ALL
// languages present (e.g. Java 8 backend in `platform/pom.xml` + Vue/TS frontend in `platform-ui/package.json`)
// and matches each language to the best locally installed SDK version.
func DetectProjectLanguages(projectDir string, memFiles map[string]string, installed map[string][]SDKOption) []DetectedProjectLang {
	found := map[string]*DetectedProjectLang{}
	order := []string{"java", "go", "ts", "python", "rust"}

	ensure := func(langID, marker string) *DetectedProjectLang {
		if d, ok := found[langID]; ok {
			if d.Marker == "" {
				d.Marker = marker
			}
			return d
		}
		nm, title := LangSDKMeta(langID)
		d := &DetectedProjectLang{
			LangID:   langID,
			Name:     nm,
			SDKTitle: title,
			Marker:   marker,
		}
		found[langID] = d
		return d
	}

	// 1. Inspect disk root + depth-1 / depth-2 sub-modules (handles multi-module Java + Node + Go workspaces!)
	if projectDir != "" {
		scanDirs := []string{projectDir}
		if entries, err := os.ReadDir(projectDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				nm := e.Name()
				if strings.HasPrefix(nm, ".") || nm == "node_modules" || nm == "target" || nm == "dist" || nm == "build" || nm == "vendor" || nm == "logs" {
					continue
				}
				sub := filepath.Join(projectDir, nm)
				scanDirs = append(scanDirs, sub)
			}
		}

		for _, dir := range scanDirs {
			relPrefix := ""
			if dir != projectDir {
				relPrefix = filepath.Base(dir) + "/"
			}
			// Java / Kotlin (Maven or Gradle)
			for _, jf := range []string{"pom.xml", "build.gradle", "build.gradle.kts"} {
				p := filepath.Join(dir, jf)
				if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
					d := ensure("java", relPrefix+jf)
					if d.RequiredHint == "" {
						if major := DetectRequiredJavaMajor(dir); major > 0 {
							d.RequiredHint = fmt.Sprintf("建议 Java %d", major)
							d.PreferredID = pickBestJavaSDK(installed["java"], major)
						}
					}
				}
			}
			// Go
			if fi, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !fi.IsDir() {
				d := ensure("go", relPrefix+"go.mod")
				if raw, rerr := os.ReadFile(filepath.Join(dir, "go.mod")); rerr == nil && d.RequiredHint == "" {
					if m := reGoModVer.FindStringSubmatch(string(raw)); len(m) == 2 {
						d.RequiredHint = "go.mod 声明 Go " + m[1]
						d.PreferredID = pickBestVersionPrefix(installed["go"], m[1])
					}
				}
			}
			// TypeScript / Node.js
			if fi, err := os.Stat(filepath.Join(dir, "package.json")); err == nil && !fi.IsDir() {
				d := ensure("ts", relPrefix+"package.json")
				if d.RequiredHint == "" {
					if raw, rerr := os.ReadFile(filepath.Join(dir, ".nvmrc")); rerr == nil {
						want := strings.TrimPrefix(strings.TrimSpace(string(raw)), "v")
						if want != "" {
							d.RequiredHint = ".nvmrc 建议 Node " + want
							d.PreferredID = pickBestVersionPrefix(installed["ts"], want)
						}
					} else if raw, rerr := os.ReadFile(filepath.Join(dir, "package.json")); rerr == nil {
						var pkg struct {
							Engines struct {
								Node string `json:"node"`
							} `json:"engines"`
						}
						if json.Unmarshal(raw, &pkg) == nil && strings.TrimSpace(pkg.Engines.Node) != "" {
							d.RequiredHint = "engines.node " + strings.TrimSpace(pkg.Engines.Node)
						}
					}
				}
			}
			// Python
			for _, pf := range []string{"pyproject.toml", "requirements.txt", "setup.py"} {
				if fi, err := os.Stat(filepath.Join(dir, pf)); err == nil && !fi.IsDir() {
					ensure("python", relPrefix+pf)
				}
			}
			// Rust
			if fi, err := os.Stat(filepath.Join(dir, "Cargo.toml")); err == nil && !fi.IsDir() {
				ensure("rust", relPrefix+"Cargo.toml")
			}
		}
	}

	// 2. Fallback to inspecting in-memory files (for tests / non-manifest single-file projects)
	for rel := range memFiles {
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".java", ".kt", ".kts":
			ensure("java", rel)
		case ".go":
			ensure("go", rel)
		case ".ts", ".tsx", ".js", ".jsx", ".vue":
			ensure("ts", rel)
		case ".py":
			ensure("python", rel)
		case ".rs":
			ensure("rust", rel)
		}
	}

	var out []DetectedProjectLang
	for _, id := range order {
		d, ok := found[id]
		if !ok {
			continue
		}
		if d.PreferredID == "" && len(installed[id]) > 0 {
			d.PreferredID = installed[id][0].ID
		}
		out = append(out, *d)
	}
	return out
}

func pickBestJavaSDK(opts []SDKOption, wantMajor int) string {
	for _, o := range opts {
		if ParseJavaMajor(o.Version) == wantMajor {
			return o.ID
		}
	}
	if len(opts) > 0 {
		return opts[0].ID
	}
	return ""
}

func pickBestVersionPrefix(opts []SDKOption, want string) string {
	want = strings.TrimPrefix(strings.TrimSpace(want), "v")
	for _, o := range opts {
		if want != "" && strings.HasPrefix(strings.TrimPrefix(o.Version, "v"), want) {
			return o.ID
		}
	}
	if len(opts) > 0 {
		return opts[0].ID
	}
	return ""
}

func compareDottedDesc(a, b string) bool {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	n := max(len(pa), len(pb))
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &va)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &vb)
		}
		if va != vb {
			return va > vb
		}
	}
	return a > b
}
