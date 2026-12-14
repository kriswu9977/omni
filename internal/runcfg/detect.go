package runcfg

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Detect automatically inspects rootDir (and 1-level subproject folders for monorepos)
// and synthesizes ready-to-run IDE RunConfigs based on detected project types:
// Go, Node/TS (npm/pnpm/yarn/bun + Vitest/Jest), Java/Kotlin (Gradle/Maven),
// Python (Django/FastAPI/Uvicorn/pytest), Flutter/Dart, Rust, Docker Compose, Makefile, and HTTP files.
func Detect(projectID, rootDir string) []RunConfig {
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return nil
	}
	info, err := os.Stat(rootDir)
	if err != nil || !info.IsDir() {
		return nil
	}

	var out []RunConfig
	seenKey := map[string]bool{}
	seq := 0
	add := func(rc RunConfig) {
		key := rc.Type + "|" + rc.Name
		if seenKey[key] {
			return
		}
		seenKey[key] = true
		seq++
		rc.ID = fmt.Sprintf("auto_%s_%d", projectID, seq)
		rc.Project = projectID
		rc.Target = "local"
		rc.IncludeSysEnv = true
		rc.Log = LogOptions{ShowStdout: true, ShowStderr: true}
		rc.Agent = AgentAccess{AllowRun: true, AllowDebugRead: true, Approve: "remoteOnly", AutoAnalyzeOnFail: true}
		out = append(out, rc)
	}

	// Collect candidate roots: project root + 1-level subdirectories (monorepo support: server/, web/, client-mobile/, deploy/)
	type scanDir struct {
		abs string
		rel string // "" for project root
	}
	dirs := []scanDir{{abs: rootDir, rel: ""}}
	if entries, err := os.ReadDir(rootDir); err == nil {
		for _, de := range entries {
			if !de.IsDir() {
				continue
			}
			name := de.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			switch strings.ToLower(name) {
			case "node_modules", "vendor", "dist", "build", "target", "docs", "prototype", "assets", "tmp", "out", "coverage", "__pycache__":
				continue
			}
			dirs = append(dirs, scanDir{abs: filepath.Join(rootDir, name), rel: name})
		}
	}

	labelPrefix := func(rel string) string {
		if rel == "" {
			return filepath.Base(rootDir)
		}
		return rel
	}

	for _, sd := range dirs {
		pfx := labelPrefix(sd.rel)
		wd := sd.rel
		if wd == "" {
			wd = "."
		}

		// 1. Go project (go.mod)
		if existsFile(filepath.Join(sd.abs, "go.mod")) {
			// Check root main.go
			if existsFile(filepath.Join(sd.abs, "main.go")) {
				add(RunConfig{
					Name:   pfx + " (main)",
					Type:   "gobuild",
					Folder: sd.rel,
					Params: map[string]any{"package": ".", "workDir": wd},
				})
			}
			// Check cmd/*/main.go
			if cmdEntries, err := os.ReadDir(filepath.Join(sd.abs, "cmd")); err == nil {
				for _, ce := range cmdEntries {
					if !ce.IsDir() {
						continue
					}
					if existsFile(filepath.Join(sd.abs, "cmd", ce.Name(), "main.go")) {
						pkg := "./cmd/" + ce.Name()
						name := ce.Name() + " (main)"
						if sd.rel != "" {
							name = sd.rel + "/" + ce.Name() + " (main)"
						}
						add(RunConfig{
							Name:   name,
							Type:   "gobuild",
							Folder: sd.rel,
							Params: map[string]any{"package": pkg, "workDir": wd},
						})
					}
				}
			}
			// Go tests
			add(RunConfig{
				Name:   pfx + ": go test ./...",
				Type:   "gotest",
				Folder: sd.rel,
				Params: map[string]any{"kind": "package", "package": "./...", "toolArgs": "-count=1", "workDir": wd},
			})
		}

		// 2. Node.js / TypeScript / Vue / React / Vite / Next (package.json)
		if raw, err := os.ReadFile(filepath.Join(sd.abs, "package.json")); err == nil {
			var pkg struct {
				Name            string            `json:"name"`
				Scripts         map[string]string `json:"scripts"`
				Dependencies    map[string]string `json:"dependencies"`
				DevDependencies map[string]string `json:"devDependencies"`
			}
			if json.Unmarshal(raw, &pkg) == nil && len(pkg.Scripts) > 0 {
				pm := detectNodePM(sd.abs)
				priority := []string{"dev", "start", "serve", "web", "android", "ios", "preview", "build", "test", "lint"}
				addedScripts := 0
				for _, sc := range priority {
					cmdText, ok := pkg.Scripts[sc]
					if !ok || strings.TrimSpace(cmdText) == "" {
						continue
					}
					if sc == "test" && (strings.Contains(cmdText, "vitest") || strings.Contains(cmdText, "jest")) {
						add(RunConfig{
							Name:   fmt.Sprintf("%s: %s", pfx, sc),
							Type:   "vitest",
							Folder: sd.rel,
							Params: map[string]any{"pm": pm, "script": sc, "workDir": wd},
						})
					} else {
						add(RunConfig{
							Name:   fmt.Sprintf("%s: %s (%s)", pfx, sc, pm),
							Type:   "npm",
							Folder: sd.rel,
							Params: map[string]any{"pm": pm, "script": sc, "workDir": wd},
						})
					}
					addedScripts++
					if addedScripts >= 4 {
						break
					}
				}
			}
		}

		// 3. Flutter / Dart (pubspec.yaml)
		if raw, err := os.ReadFile(filepath.Join(sd.abs, "pubspec.yaml")); err == nil {
			content := string(raw)
			if strings.Contains(content, "flutter:") {
				add(RunConfig{
					Name:   pfx + ": flutter run",
					Type:   "shell",
					Folder: sd.rel,
					Params: map[string]any{"script": dirCmd(sd.rel, "flutter run"), "workDir": wd},
				})
				add(RunConfig{
					Name:   pfx + ": flutter test",
					Type:   "shell",
					Folder: sd.rel,
					Params: map[string]any{"script": dirCmd(sd.rel, "flutter test"), "workDir": wd},
				})
			} else {
				add(RunConfig{
					Name:   pfx + ": dart run",
					Type:   "shell",
					Folder: sd.rel,
					Params: map[string]any{"script": dirCmd(sd.rel, "dart run"), "workDir": wd},
				})
			}
		}

		// 4. Java / Kotlin (Gradle / Maven) — IDEA-style direct Spring Boot / Java Application configs first!
		gradleFile := firstExisting(filepath.Join(sd.abs, "build.gradle.kts"), filepath.Join(sd.abs, "build.gradle"))
		if gradleFile != "" {
			raw, _ := os.ReadFile(gradleFile)
			apps := DiscoverJavaApps(rootDir, sd.abs)
			for _, app := range apps {
				appWD := app.ModuleRel
				if appWD == "" {
					appWD = "."
				}
				name := app.ClassName
				if sd.rel != "" {
					name = sd.rel + ": " + app.ClassName
				}
				if app.IsSpring {
					name += " (Spring Boot)"
				}
				add(RunConfig{
					Name:   name,
					Type:   "java",
					Folder: app.ModuleRel,
					Params: map[string]any{"mainClass": app.MainClass, "workDir": appWD},
				})
			}
			task := "run"
			if strings.Contains(string(raw), "spring-boot") {
				task = "bootRun"
			}
			add(RunConfig{
				Name:   pfx + ": gradle " + task,
				Type:   "gradle",
				Folder: sd.rel,
				Params: map[string]any{"tasks": task, "workDir": wd},
			})
			add(RunConfig{
				Name:   pfx + ": JUnit Tests",
				Type:   "junit",
				Folder: sd.rel,
				Params: map[string]any{"workDir": wd},
			})
		} else if existsFile(filepath.Join(sd.abs, "pom.xml")) {
			raw, _ := os.ReadFile(filepath.Join(sd.abs, "pom.xml"))
			mvn := "mvn"
			if existsFile(filepath.Join(sd.abs, "mvnw")) {
				mvn = "./mvnw"
			}
			apps := DiscoverJavaApps(rootDir, sd.abs)
			for _, app := range apps {
				appWD := app.ModuleRel
				if appWD == "" {
					appWD = "."
				}
				name := app.ClassName
				if sd.rel != "" {
					name = sd.rel + ": " + app.ClassName
				}
				if app.IsSpring {
					name += " (Spring Boot)"
				}
				add(RunConfig{
					Name:   name,
					Type:   "java",
					Folder: app.ModuleRel,
					Params: map[string]any{"mainClass": app.MainClass, "workDir": appWD},
				})
			}
			// Only emit fallback `mvn spring-boot:run` if no concrete @SpringBootApplication source class was found
			// AND pom.xml isn't a parent <packaging>pom</packaging> aggregator.
			if len(apps) == 0 && strings.Contains(string(raw), "spring-boot") && !rePomPackPom.Match(raw) {
				add(RunConfig{
					Name:   pfx + ": Spring Boot (Maven)",
					Type:   "maven",
					Folder: sd.rel,
					Params: map[string]any{"bin": mvn, "goals": "spring-boot:run", "workDir": wd},
				})
			}
			add(RunConfig{
				Name:   pfx + ": mvn test",
				Type:   "maven",
				Folder: sd.rel,
				Params: map[string]any{"bin": mvn, "goals": "test", "workDir": wd},
			})
		}

		// 5. Python (pyproject.toml / requirements.txt / manage.py)
		if existsFile(filepath.Join(sd.abs, "pyproject.toml")) || existsFile(filepath.Join(sd.abs, "requirements.txt")) || existsFile(filepath.Join(sd.abs, "manage.py")) {
			switch {
			case existsFile(filepath.Join(sd.abs, "manage.py")):
				add(RunConfig{
					Name:   pfx + ": Django runserver",
					Type:   "python",
					Folder: sd.rel,
					Params: map[string]any{"script": "manage.py", "progArgs": "runserver", "workDir": wd},
				})
			case existsFile(filepath.Join(sd.abs, "app", "main.py")):
				add(RunConfig{
					Name:   pfx + ": uvicorn app.main:app",
					Type:   "shell",
					Folder: sd.rel,
					Params: map[string]any{"script": dirCmd(sd.rel, "uvicorn app.main:app --reload"), "workDir": wd},
				})
			case existsFile(filepath.Join(sd.abs, "main.py")):
				add(RunConfig{
					Name:   pfx + ": python main.py",
					Type:   "python",
					Folder: sd.rel,
					Params: map[string]any{"script": "main.py", "workDir": wd},
				})
			case existsFile(filepath.Join(sd.abs, "app.py")):
				add(RunConfig{
					Name:   pfx + ": python app.py",
					Type:   "python",
					Folder: sd.rel,
					Params: map[string]any{"script": "app.py", "workDir": wd},
				})
			}
			add(RunConfig{
				Name:   pfx + ": pytest",
				Type:   "pytest",
				Folder: sd.rel,
				Params: map[string]any{"target": ".", "args": "-v", "workDir": wd},
			})
		}

		// 6. Rust (Cargo.toml)
		if existsFile(filepath.Join(sd.abs, "Cargo.toml")) {
			add(RunConfig{
				Name:   pfx + ": cargo run",
				Type:   "shell",
				Folder: sd.rel,
				Params: map[string]any{"script": dirCmd(sd.rel, "cargo run"), "workDir": wd},
			})
			add(RunConfig{
				Name:   pfx + ": cargo test",
				Type:   "shell",
				Folder: sd.rel,
				Params: map[string]any{"script": dirCmd(sd.rel, "cargo test"), "workDir": wd},
			})
		}

		// 7. Docker Compose
		if cf := firstExisting(
			filepath.Join(sd.abs, "docker-compose.yml"),
			filepath.Join(sd.abs, "docker-compose.yaml"),
			filepath.Join(sd.abs, "compose.yml"),
			filepath.Join(sd.abs, "compose.yaml"),
		); cf != "" {
			relFile, _ := filepath.Rel(rootDir, cf)
			relFile = filepath.ToSlash(relFile)
			name := "docker-compose"
			if sd.rel != "" {
				name = "docker-compose (" + sd.rel + ")"
			}
			add(RunConfig{
				Name:   name,
				Type:   "compose",
				Folder: sd.rel,
				Params: map[string]any{"file": relFile},
			})
		}

		// 8. Makefile common targets (only at root or if no primary run config found for this subdir)
		if existsFile(filepath.Join(sd.abs, "Makefile")) {
			targets := parseMakefileTargets(filepath.Join(sd.abs, "Makefile"))
			addedMake := 0
			for _, want := range []string{"dev", "run", "start", "server", "test", "build"} {
				if targets[want] {
					add(RunConfig{
						Name:   fmt.Sprintf("%s: make %s", pfx, want),
						Type:   "shell",
						Folder: sd.rel,
						Params: map[string]any{"script": dirCmd(sd.rel, "make "+want), "workDir": wd},
					})
					addedMake++
					if addedMake >= 2 {
						break
					}
				}
			}
		}
	}

	// 9. Discover .http / .rest files (up to 2)
	var httpFiles []string
	_ = filepath.WalkDir(rootDir, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if n == ".git" || n == "node_modules" || n == "vendor" || n == "dist" || n == "build" || n == "target" {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(d.Name())
		if strings.HasSuffix(lower, ".http") || strings.HasSuffix(lower, ".rest") {
			if rel, err := filepath.Rel(rootDir, p); err == nil {
				httpFiles = append(httpFiles, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(httpFiles)
	for i := 0; i < min(2, len(httpFiles)); i++ {
		add(RunConfig{
			Name:   "HTTP: " + filepath.Base(httpFiles[i]),
			Type:   "http",
			Params: map[string]any{"file": httpFiles[i], "env": "dev"},
		})
	}

	return out
}

func existsFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func firstExisting(paths ...string) string {
	for _, p := range paths {
		if existsFile(p) {
			return p
		}
	}
	return ""
}

func detectNodePM(dir string) string {
	switch {
	case existsFile(filepath.Join(dir, "pnpm-lock.yaml")):
		return "pnpm"
	case existsFile(filepath.Join(dir, "yarn.lock")):
		return "yarn"
	case existsFile(filepath.Join(dir, "bun.lockb")) || existsFile(filepath.Join(dir, "bun.lock")):
		return "bun"
	default:
		return "npm"
	}
}

// dirCmd returns cmd directly because Params["workDir"] and RunConfig.Folder
// already set the process working directory to the subproject folder.
func dirCmd(_, cmd string) string {
	return cmd
}

func parseMakefileTargets(path string) map[string]bool {
	out := map[string]bool{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if len(line) == 0 || line[0] == '\t' || line[0] == ' ' || line[0] == '#' || line[0] == '.' {
			continue
		}
		if idx := strings.IndexByte(line, ':'); idx > 0 && !strings.Contains(line[:idx], "=") {
			tgt := strings.TrimSpace(line[:idx])
			if tgt != "" && !strings.ContainsAny(tgt, " $%") {
				out[tgt] = true
			}
		}
	}
	return out
}
