package runcfg

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RunnableEntry represents an executable method, main entry point, test, or script
// detected inside a source file for IDEA/GoLand-style gutter Run/Debug buttons.
type RunnableEntry struct {
	Line        int    // 1-based line number in the file
	Name        string // Short label shown in gutter menu, e.g. "main()", "TestCalcRefund"
	Kind        string // "main" | "test" | "benchmark" | "script"
	CfgType     string // RunConfig.Type ("gobuild", "gotest", "java", "junit", "python", "pytest", "npm", "vitest", "shell")
	Desc        string // Short command summary
	BuildConfig func(projectID, projectDir string) RunConfig
}

var (
	reGoMain      = regexp.MustCompile(`^func\s+main\s*\(\s*\)`)
	reGoTest      = regexp.MustCompile(`^func\s+(Test[A-Za-z0-9_]+)\s*\(`)
	reGoBench     = regexp.MustCompile(`^func\s+(Benchmark[A-Za-z0-9_]+)\s*\(`)
	reGoExample   = regexp.MustCompile(`^func\s+(Example[A-Za-z0-9_]*)\s*\(`)
	reJavaMain    = regexp.MustCompile(`public\s+static\s+void\s+main\s*\(`)
	reKotlinMain  = regexp.MustCompile(`^fun\s+main\s*\(`)
	reJavaClass   = regexp.MustCompile(`\b(?:class|record|object)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reJavaPkg     = regexp.MustCompile(`^package\s+([A-Za-z0-9_.]+)`)
	reJavaMethod  = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*\)\s*(?:throws\s+[^{]+)?\{?`)
	rePyMain      = regexp.MustCompile(`^if\s+__name__\s*==\s*['"]__main__['"]\s*:`)
	rePyTest      = regexp.MustCompile(`^(?:async\s+)?def\s+(test_[A-Za-z0-9_]+)\s*\(`)
	reJSTest      = regexp.MustCompile(`^(?:test|it|describe)\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]`)
	reRustMain    = regexp.MustCompile(`^(?:async\s+)?fn\s+main\s*\(`)
	reRustFn      = regexp.MustCompile(`^(?:pub\s+)?(?:async\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	rePkgScriptLn = regexp.MustCompile(`^\s*"([A-Za-z0-9:_-]+)"\s*:\s*"([^"]+)"`)
)

// DetectRunnables scans relPath's source text for executable entry points (main, tests,
// benchmarks, npm scripts, shell scripts) that can be launched via IDEA/GoLand gutter icons.
func DetectRunnables(relPath, content, projectDir string) []RunnableEntry {
	if relPath == "" || content == "" {
		return nil
	}
	rel := filepath.ToSlash(relPath)
	ext := strings.ToLower(filepath.Ext(rel))
	base := strings.ToLower(filepath.Base(rel))
	lines := strings.Split(content, "\n")

	switch {
	case ext == ".go":
		return detectGoRunnables(rel, lines, projectDir)
	case ext == ".java" || ext == ".kt":
		return detectJavaRunnables(rel, content, lines, projectDir)
	case ext == ".py":
		return detectPythonRunnables(rel, lines)
	case ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx" || ext == ".mjs" || ext == ".cjs":
		return detectJSRunnables(rel, lines)
	case base == "package.json":
		return detectPackageJSONRunnables(rel, lines)
	case ext == ".rs":
		return detectRustRunnables(rel, lines)
	case ext == ".sh":
		if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "#!") {
			scriptRel := rel
			return []RunnableEntry{{
				Line: 1, Name: filepath.Base(rel), Kind: "script", CfgType: "shell",
				Desc: "sh " + rel,
				BuildConfig: func(projectID, _ string) RunConfig {
					return RunConfig{
						ID:            gutterConfigID(projectID, "sh", scriptRel),
						Name:          filepath.Base(scriptRel),
						Type:          "shell",
						Project:       projectID,
						Target:        "local",
						IncludeSysEnv: true,
						Params:        map[string]any{"script": "sh " + scriptRel},
					}
				},
			}}
		}
	}
	return nil
}

func detectGoRunnables(rel string, lines []string, projectDir string) []RunnableEntry {
	var out []RunnableEntry
	isPkgMain := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "package ") {
			isPkgMain = strings.TrimSpace(strings.TrimPrefix(t, "package ")) == "main"
			break
		}
	}

	dirRel := filepath.ToSlash(filepath.Dir(rel))
	if dirRel == "." {
		dirRel = ""
	}
	// Resolve nearest go.mod module root relative to projectDir so sub-module Go packages work cleanly.
	modRel := findNearestAncestorFile(projectDir, dirRel, "go.mod")
	pkgArg := "."
	if dirRel != "" {
		if modRel != "" && modRel != "." {
			if sub, err := filepath.Rel(modRel, dirRel); err == nil {
				sub = filepath.ToSlash(sub)
				if sub == "." {
					pkgArg = "."
				} else {
					pkgArg = "./" + strings.TrimPrefix(sub, "./")
				}
			}
		} else {
			pkgArg = "./" + dirRel
		}
	}

	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		lineNo := i + 1
		if isPkgMain && reGoMain.MatchString(t) {
			pkg := pkgArg
			wd := modRel
			label := "main()"
			cfgName := "go build " + filepath.Base(filepath.Dir(rel))
			if dirRel == "" {
				cfgName = "go build main"
			} else {
				cfgName = filepath.Base(dirRel) + " (main)"
			}
			out = append(out, RunnableEntry{
				Line: lineNo, Name: label, Kind: "main", CfgType: "gobuild",
				Desc: "go run " + pkg,
				BuildConfig: func(projectID, _ string) RunConfig {
					params := map[string]any{"package": pkg}
					if wd != "" && wd != "." {
						params["workDir"] = wd
					}
					return RunConfig{
						ID:            gutterConfigID(projectID, "gobuild", rel+"#main"),
						Name:          cfgName,
						Type:          "gobuild",
						Project:       projectID,
						Folder:        wd,
						Target:        "local",
						IncludeSysEnv: true,
						Params:        params,
					}
				},
			})
			continue
		}
		if m := reGoTest.FindStringSubmatch(t); len(m) == 2 {
			fn := m[1]
			pkg := pkgArg
			wd := modRel
			out = append(out, RunnableEntry{
				Line: lineNo, Name: fn, Kind: "test", CfgType: "gotest",
				Desc: fmt.Sprintf("go test -v -run ^%s$ %s", fn, pkg),
				BuildConfig: func(projectID, _ string) RunConfig {
					params := map[string]any{
						"kind":     "package",
						"package":  pkg,
						"pattern":  "^" + fn + "$",
						"toolArgs": "-v -count=1",
					}
					if wd != "" && wd != "." {
						params["workDir"] = wd
					}
					return RunConfig{
						ID:            gutterConfigID(projectID, "gotest", rel+"#"+fn),
						Name:          fn,
						Type:          "gotest",
						Project:       projectID,
						Folder:        wd,
						Target:        "local",
						IncludeSysEnv: true,
						Params:        params,
					}
				},
			})
			continue
		}
		if m := reGoBench.FindStringSubmatch(t); len(m) == 2 {
			fn := m[1]
			pkg := pkgArg
			wd := modRel
			out = append(out, RunnableEntry{
				Line: lineNo, Name: fn, Kind: "benchmark", CfgType: "gotest",
				Desc: fmt.Sprintf("go test -bench ^%s$ %s", fn, pkg),
				BuildConfig: func(projectID, _ string) RunConfig {
					params := map[string]any{
						"kind":     "package",
						"package":  pkg,
						"toolArgs": "-v -bench=^" + fn + "$ -run=^$",
					}
					if wd != "" && wd != "." {
						params["workDir"] = wd
					}
					return RunConfig{
						ID:            gutterConfigID(projectID, "gobench", rel+"#"+fn),
						Name:          fn,
						Type:          "gotest",
						Project:       projectID,
						Folder:        wd,
						Target:        "local",
						IncludeSysEnv: true,
						Params:        params,
					}
				},
			})
			continue
		}
		if m := reGoExample.FindStringSubmatch(t); len(m) == 2 {
			fn := m[1]
			pkg := pkgArg
			wd := modRel
			out = append(out, RunnableEntry{
				Line: lineNo, Name: fn, Kind: "test", CfgType: "gotest",
				Desc: fmt.Sprintf("go test -v -run ^%s$ %s", fn, pkg),
				BuildConfig: func(projectID, _ string) RunConfig {
					params := map[string]any{
						"kind":     "package",
						"package":  pkg,
						"pattern":  "^" + fn + "$",
						"toolArgs": "-v -count=1",
					}
					if wd != "" && wd != "." {
						params["workDir"] = wd
					}
					return RunConfig{
						ID:            gutterConfigID(projectID, "gotest", rel+"#"+fn),
						Name:          fn,
						Type:          "gotest",
						Project:       projectID,
						Folder:        wd,
						Target:        "local",
						IncludeSysEnv: true,
						Params:        params,
					}
				},
			})
		}
	}
	return out
}

func detectJavaRunnables(rel, content string, lines []string, projectDir string) []RunnableEntry {
	var out []RunnableEntry
	pkgName := ""
	className := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if m := reJavaPkg.FindStringSubmatch(t); len(m) == 2 && pkgName == "" {
			pkgName = m[1]
		}
		if m := reJavaClass.FindStringSubmatch(t); len(m) == 2 {
			className = m[1]
			break
		}
	}
	fqcn := className
	if pkgName != "" {
		fqcn = pkgName + "." + className
	}
	dirRel := filepath.ToSlash(filepath.Dir(rel))
	mvnDir := findNearestAncestorFile(projectDir, dirRel, "pom.xml")
	gradleDir := findNearestAncestorFile(projectDir, dirRel, "build.gradle")
	if gradleDir == "" {
		gradleDir = findNearestAncestorFile(projectDir, dirRel, "build.gradle.kts")
	}
	isSpring := strings.Contains(content, "@SpringBootApplication")

	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		lineNo := i + 1
		if reJavaMain.MatchString(t) || reKotlinMain.MatchString(t) {
			cls := className
			fullCls := fqcn
			mDir := mvnDir
			gDir := gradleDir
			spring := isSpring
			out = append(out, RunnableEntry{
				Line: lineNo, Name: cls + ".main()", Kind: "main", CfgType: "java",
				Desc: fullCls,
				BuildConfig: func(projectID, _ string) RunConfig {
					modDir := mDir
					if modDir == "" {
						modDir = gDir
					}
					params := map[string]any{"mainClass": fullCls}
					if modDir != "" && modDir != "." {
						params["workDir"] = modDir
					} else {
						params["workDir"] = "."
					}
					name := cls
					if spring {
						name = cls + " (Spring Boot)"
					}
					return RunConfig{
						ID: gutterConfigID(projectID, "java", rel+"#main"), Name: name,
						Type: "java", Project: projectID, Folder: modDir, Target: "local", IncludeSysEnv: true, Params: params,
					}
				},
			})
			continue
		}
		if strings.HasPrefix(t, "@Test") || strings.HasPrefix(t, "@ParameterizedTest") {
			methodName := ""
			for j := i + 1; j < len(lines) && j <= i+4; j++ {
				jt := strings.TrimSpace(lines[j])
				if jt == "" || strings.HasPrefix(jt, "@") || strings.HasPrefix(jt, "//") {
					continue
				}
				if m := reJavaMethod.FindStringSubmatch(jt); len(m) == 2 {
					methodName = m[1]
				}
				break
			}
			if methodName != "" {
				cls := className
				fullCls := fqcn
				meth := methodName
				mDir := mvnDir
				gDir := gradleDir
				out = append(out, RunnableEntry{
					Line: lineNo, Name: cls + "." + meth + "()", Kind: "test", CfgType: "junit",
					Desc: cls + "#" + meth,
					BuildConfig: func(projectID, projDir string) RunConfig {
						if mDir != "" {
							bin := "mvn"
							if projDir != "" {
								checkDir := projDir
								if mDir != "." {
									checkDir = filepath.Join(projDir, filepath.FromSlash(mDir))
								}
								if fi, err := os.Stat(filepath.Join(checkDir, "mvnw")); err == nil && !fi.IsDir() {
									bin = "./mvnw"
								}
							}
							params := map[string]any{"bin": bin, "goals": fmt.Sprintf("test -Dtest=%s#%s", fullCls, meth)}
							if mDir != "." {
								params["workDir"] = mDir
							}
							return RunConfig{
								ID: gutterConfigID(projectID, "maven", rel+"#"+meth), Name: cls + "." + meth,
								Type: "maven", Project: projectID, Folder: mDir, Target: "local", IncludeSysEnv: true, Params: params,
							}
						}
						params := map[string]any{"class": fullCls + "." + meth}
						if gDir != "" && gDir != "." {
							params["workDir"] = gDir
						}
						return RunConfig{
							ID: gutterConfigID(projectID, "junit", rel+"#"+meth), Name: cls + "." + meth,
							Type: "junit", Project: projectID, Folder: gDir, Target: "local", IncludeSysEnv: true, Params: params,
						}
					},
				})
			}
		}
	}
	return out
}

func detectPythonRunnables(rel string, lines []string) []RunnableEntry {
	var out []RunnableEntry
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		lineNo := i + 1
		if rePyMain.MatchString(t) {
			fp := rel
			out = append(out, RunnableEntry{
				Line: lineNo, Name: filepath.Base(fp), Kind: "main", CfgType: "python",
				Desc: "python3 " + fp,
				BuildConfig: func(projectID, _ string) RunConfig {
					return RunConfig{
						ID: gutterConfigID(projectID, "py", fp+"#main"), Name: filepath.Base(fp),
						Type: "python", Project: projectID, Target: "local", IncludeSysEnv: true,
						Params: map[string]any{"script": fp},
					}
				},
			})
		} else if m := rePyTest.FindStringSubmatch(t); len(m) == 2 {
			fn := m[1]
			fp := rel
			out = append(out, RunnableEntry{
				Line: lineNo, Name: fn, Kind: "test", CfgType: "pytest",
				Desc: "pytest " + fp + "::" + fn,
				BuildConfig: func(projectID, _ string) RunConfig {
					return RunConfig{
						ID: gutterConfigID(projectID, "pytest", fp+"#"+fn), Name: fn,
						Type: "pytest", Project: projectID, Target: "local", IncludeSysEnv: true,
						Params: map[string]any{"target": fp + "::" + fn, "args": "-v"},
					}
				},
			})
		}
	}
	return out
}

func detectJSRunnables(rel string, lines []string) []RunnableEntry {
	var out []RunnableEntry
	lower := strings.ToLower(rel)
	isTest := strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") || strings.Contains(lower, "/__tests__/")
	if isTest {
		for i, raw := range lines {
			t := strings.TrimSpace(raw)
			if m := reJSTest.FindStringSubmatch(t); len(m) == 2 {
				title := m[1]
				fp := rel
				out = append(out, RunnableEntry{
					Line: i + 1, Name: title, Kind: "test", CfgType: "vitest",
					Desc: "npx vitest run " + fp,
					BuildConfig: func(projectID, _ string) RunConfig {
						return RunConfig{
							ID: gutterConfigID(projectID, "vitest", fp+"#"+title), Name: title,
							Type: "vitest", Project: projectID, Target: "local", IncludeSysEnv: true,
							Params: map[string]any{"file": fp},
						}
					},
				})
			}
		}
	}
	return out
}

func detectPackageJSONRunnables(rel string, lines []string) []RunnableEntry {
	var out []RunnableEntry
	inScripts := false
	dirRel := filepath.ToSlash(filepath.Dir(rel))
	if dirRel == "." {
		dirRel = ""
	}
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.Contains(t, `"scripts"`) && strings.Contains(t, "{") {
			inScripts = true
			continue
		}
		if inScripts {
			if strings.HasPrefix(t, "}") {
				inScripts = false
				continue
			}
			if m := rePkgScriptLn.FindStringSubmatch(raw); len(m) == 3 {
				scName := m[1]
				wd := dirRel
				cfgName := "npm " + scName
				if wd != "" {
					cfgName = filepath.Base(wd) + ": " + scName
				}
				out = append(out, RunnableEntry{
					Line: i + 1, Name: "npm run " + scName, Kind: "script", CfgType: "npm",
					Desc: "npm run " + scName,
					BuildConfig: func(projectID, _ string) RunConfig {
						params := map[string]any{"pm": "npm", "script": scName}
						if wd != "" {
							params["workDir"] = wd
						}
						return RunConfig{
							ID: gutterConfigID(projectID, "npm", rel+"#"+scName), Name: cfgName,
							Type: "npm", Project: projectID, Folder: wd, Target: "local", IncludeSysEnv: true,
							Params: params,
						}
					},
				})
			}
		}
	}
	return out
}

func detectRustRunnables(rel string, lines []string) []RunnableEntry {
	var out []RunnableEntry
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if reRustMain.MatchString(t) {
			out = append(out, RunnableEntry{
				Line: i + 1, Name: "main()", Kind: "main", CfgType: "shell",
				Desc: "cargo run",
				BuildConfig: func(projectID, _ string) RunConfig {
					return RunConfig{
						ID: gutterConfigID(projectID, "cargo", rel+"#main"), Name: "cargo run",
						Type: "shell", Project: projectID, Target: "local", IncludeSysEnv: true,
						Params: map[string]any{"script": "cargo run"},
					}
				},
			})
		} else if t == "#[test]" || strings.HasPrefix(t, "#[tokio::test") {
			fnName := ""
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				if m := reRustFn.FindStringSubmatch(strings.TrimSpace(lines[j])); len(m) == 2 {
					fnName = m[1]
					break
				}
			}
			if fnName != "" {
				fn := fnName
				out = append(out, RunnableEntry{
					Line: i + 1, Name: fn, Kind: "test", CfgType: "shell",
					Desc: "cargo test " + fn,
					BuildConfig: func(projectID, _ string) RunConfig {
						return RunConfig{
							ID: gutterConfigID(projectID, "cargotest", rel+"#"+fn), Name: "cargo test " + fn,
							Type: "shell", Project: projectID, Target: "local", IncludeSysEnv: true,
							Params: map[string]any{"script": "cargo test " + fn + " -- --nocapture"},
						}
					},
				})
			}
		}
	}
	return out
}

func findNearestAncestorFile(projectDir, relDir, marker string) string {
	if projectDir == "" {
		return ""
	}
	cur := filepath.ToSlash(strings.Trim(relDir, "/"))
	for {
		checkPath := filepath.Join(projectDir, filepath.FromSlash(cur), marker)
		if _, err := os.Stat(checkPath); err == nil {
			if cur == "" {
				return "."
			}
			return cur
		}
		if cur == "" || cur == "." {
			return ""
		}
		parent := filepath.ToSlash(filepath.Dir(cur))
		if parent == cur {
			return ""
		}
		if parent == "." {
			cur = ""
		} else {
			cur = parent
		}
	}
}

func gutterConfigID(projectID, kind, key string) string {
	safe := strings.NewReplacer("/", "_", ".", "_", "#", "_", " ", "_", ":", "_").Replace(key)
	if len(safe) > 48 {
		safe = safe[len(safe)-48:]
	}
	return fmt.Sprintf("gutter_%s_%s_%s", projectID, kind, safe)
}
