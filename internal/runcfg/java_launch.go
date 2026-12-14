package runcfg

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// JavaAppEntry describes one discovered Java/Kotlin entry point (e.g. @SpringBootApplication or main()).
type JavaAppEntry struct {
	ClassName string // Short class name, e.g. "WisdomPlatformApplication"
	MainClass string // Fully-qualified class name, e.g. "com.wisdom.WisdomPlatformApplication"
	ModuleDir string // Absolute directory containing the module's pom.xml / build.gradle (or project dir)
	ModuleRel string // Slash path relative to project root ("" or "platform" or "platform/platform-admin")
	IsSpring  bool
}

var (
	rePomModules    = regexp.MustCompile(`<module>\s*([^<\s]+)\s*</module>`)
	rePomPackPom    = regexp.MustCompile(`<packaging>\s*pom\s*</packaging>`)
	reJavaFilePkg   = regexp.MustCompile(`(?m)^\s*package\s+([A-Za-z0-9_.]+)\s*;?`)
	reJavaFileClass = regexp.MustCompile(`(?m)\b(?:public\s+)?(?:final\s+)?(?:class|object)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reJavaFileMain  = regexp.MustCompile(`public\s+static\s+void\s+main\s*\(`)
	reKtFileMain    = regexp.MustCompile(`(?m)^\s*fun\s+main\s*\(`)
)

// DiscoverJavaApps finds @SpringBootApplication and Java/Kotlin main() classes inside moduleRoot
// (including Maven <modules> submodules) so Omni creates IDEA-style direct `java` RunConfigs
// instead of slow `mvn spring-boot:run` configs that emit Maven build/packaging logs on every run.
func DiscoverJavaApps(projectRoot, moduleRoot string) []JavaAppEntry {
	var moduleDirs []string
	seenDir := map[string]bool{}
	var collectModules func(dir string, depth int)
	collectModules = func(dir string, depth int) {
		clean := filepath.Clean(dir)
		if seenDir[clean] || depth > 3 {
			return
		}
		seenDir[clean] = true
		moduleDirs = append(moduleDirs, clean)
		if raw, err := os.ReadFile(filepath.Join(clean, "pom.xml")); err == nil {
			for _, m := range rePomModules.FindAllStringSubmatch(string(raw), -1) {
				if len(m) == 2 {
					sub := filepath.Join(clean, filepath.FromSlash(strings.TrimSpace(m[1])))
					if fi, serr := os.Stat(sub); serr == nil && fi.IsDir() {
						collectModules(sub, depth+1)
					}
				}
			}
		}
	}
	collectModules(moduleRoot, 0)

	var springApps, otherApps []JavaAppEntry
	seenMain := map[string]bool{}
	for _, mDir := range moduleDirs {
		srcRoots := []string{
			filepath.Join(mDir, "src", "main", "java"),
			filepath.Join(mDir, "src", "main", "kotlin"),
		}
		for _, srcRoot := range srcRoots {
			if fi, err := os.Stat(srcRoot); err != nil || !fi.IsDir() {
				continue
			}
			_ = filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, werr error) error {
				if werr != nil || d.IsDir() {
					return nil
				}
				ext := strings.ToLower(filepath.Ext(d.Name()))
				if ext != ".java" && ext != ".kt" {
					return nil
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					return nil
				}
				txt := string(raw)
				isSpring := strings.Contains(txt, "@SpringBootApplication")
				hasMain := (ext == ".java" && reJavaFileMain.MatchString(txt)) || (ext == ".kt" && reKtFileMain.MatchString(txt))
				if !isSpring && !hasMain {
					return nil
				}
				cls := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
				if m := reJavaFileClass.FindStringSubmatch(txt); len(m) == 2 {
					cls = m[1]
				}
				fqcn := cls
				if m := reJavaFilePkg.FindStringSubmatch(txt); len(m) == 2 {
					fqcn = m[1] + "." + cls
				}
				if ext == ".kt" && !strings.Contains(txt, "class "+cls) && !strings.Contains(txt, "object "+cls) {
					fqcn = fqcn + "Kt"
				}
				key := mDir + "|" + fqcn
				if seenMain[key] {
					return nil
				}
				seenMain[key] = true
				rel := ""
				if r, err := filepath.Rel(projectRoot, mDir); err == nil {
					r = filepath.ToSlash(r)
					if r != "." {
						rel = r
					}
				}
				entry := JavaAppEntry{
					ClassName: cls,
					MainClass: fqcn,
					ModuleDir: mDir,
					ModuleRel: rel,
					IsSpring:  isSpring,
				}
				if isSpring {
					springApps = append(springApps, entry)
				} else {
					otherApps = append(otherApps, entry)
				}
				return nil
			})
		}
	}
	if len(springApps) > 0 {
		return springApps
	}
	if len(otherApps) > 4 {
		return otherApps[:4]
	}
	return otherApps
}

// JavaPreparedLaunch holds the final direct JVM command, shortened console display line,
// and environment overrides produced by PrepareJavaDirectLaunch.
type JavaPreparedLaunch struct {
	Argv       []string
	DisplayCmd string
	WorkDir    string
	ExtraEnv   map[string]string
	JDK        JDKInfo
	ReqMajor   int
	SkippedMvn bool // true when classes & classpath cache were already up-to-date (zero Maven logs!)
}

// ShouldUseDirectJavaLaunch reports whether rc should launch via IDEA-style direct `java -cp ... MainClass`
// (avoiding slow `mvn spring-boot:run` build/packaging logs on every Run & Debug).
func ShouldUseDirectJavaLaunch(rc RunConfig, workDir string) bool {
	if rc.Type == "java" {
		return true
	}
	if rc.Type == "maven" && rc.Params != nil {
		goals, _ := rc.Params["goals"].(string)
		if strings.EqualFold(strings.TrimSpace(goals), "spring-boot:run") {
			apps := DiscoverJavaApps(workDir, workDir)
			return len(apps) > 0
		}
	}
	return false
}

// PrepareJavaDirectLaunch implements IntelliJ IDEA's direct Java/Spring Boot launch model:
//  1. Resolves the best local JDK matching pom.xml / build.gradle (or explicit `jdk` param).
//  2. Only runs quiet incremental compile (`mvn -q -o compile`) if target/classes is missing or older than src/main.
//  3. Caches Maven runtime (+ provided) dependency JARs in target/.omni-classpath.txt (reused in <1ms on subsequent runs!).
//  4. Launches `<JAVA_HOME>/bin/java` directly with JDWP (in debug mode), `-cp`, and `mainClass` —
//     ZERO Maven packaging/build logs on normal Run & Debug, instant startup, deterministic JDWP!
func PrepareJavaDirectLaunch(
	ctx context.Context,
	rc RunConfig,
	workDir string,
	baseEnv []string,
	debug bool,
	debugPort int,
	onLog func(kind, line string),
) (JavaPreparedLaunch, error) {
	res := JavaPreparedLaunch{
		ExtraEnv: map[string]string{},
	}
	logLine := func(kind, line string) {
		if onLog != nil && strings.TrimSpace(line) != "" {
			onLog(kind, line)
		}
	}

	p := func(k string) string {
		if rc.Params == nil {
			return ""
		}
		if v, ok := rc.Params[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Fields(s)
	}

	jdk, reqMajor := SelectJDKForConfig(rc, workDir)
	res.JDK = jdk
	res.ReqMajor = reqMajor
	if jdk.Home == "" {
		return res, fmt.Errorf("未检测到本地 JDK，请在运行配置中填写 JDK / JAVA_HOME 或安装 JDK")
	}
	res.ExtraEnv["JAVA_HOME"] = jdk.Home

	// Prepare env for any helper compile/classpath tool call
	toolEnv := make([]string, 0, len(baseEnv)+2)
	pathVal := filepath.Join(jdk.Home, "bin")
	hasJavaHome := false
	for _, kv := range baseEnv {
		if strings.HasPrefix(kv, "JAVA_HOME=") {
			toolEnv = append(toolEnv, "JAVA_HOME="+jdk.Home)
			hasJavaHome = true
		} else if strings.HasPrefix(kv, "PATH=") {
			toolEnv = append(toolEnv, "PATH="+pathVal+string(os.PathListSeparator)+strings.TrimPrefix(kv, "PATH="))
		} else {
			toolEnv = append(toolEnv, kv)
		}
	}
	if !hasJavaHome {
		toolEnv = append(toolEnv, "JAVA_HOME="+jdk.Home)
	}

	mainClass := p("mainClass")
	if mainClass == "" {
		// Try auto-discovering @SpringBootApplication in workDir
		apps := DiscoverJavaApps(workDir, workDir)
		if len(apps) > 0 {
			mainClass = apps[0].MainClass
			if apps[0].ModuleDir != "" {
				workDir = apps[0].ModuleDir
			}
		}
	}
	if mainClass == "" {
		return res, fmt.Errorf("未指定 Java 主类 (mainClass)")
	}

	explicitCP := p("classpath")
	pomPath := filepath.Join(workDir, "pom.xml")
	hasPom := existsRegularFile(pomPath)
	classpathEntries := []string{}
	jarCount := 0
	ranMaven := false

	if explicitCP != "" {
		classpathEntries = append(classpathEntries, explicitCP)
	} else if hasPom {
		reactorRoot, modRel, siblingClasses := findMavenReactor(workDir)
		mvnBin := resolveMavenBinary(workDir, reactorRoot, toolEnv)
		classesDir := filepath.Join(workDir, "target", "classes")

		// Step 1: Fast freshness check — ONLY compile if .class is missing or src/main is newer!
		if needsMavenCompile(workDir, mainClass, siblingClasses) {
			ranMaven = true
			logLine("dim", "[Build] Compiling modified Java sources (incremental)…")
			if err := runQuietMavenCompile(ctx, mvnBin, workDir, reactorRoot, modRel, toolEnv, logLine); err != nil {
				return res, fmt.Errorf("Maven 编译失败: %w", err)
			}
		}

		// Step 2: Fast cached runtime (+ provided) classpath — ONLY invokes Maven once per pom.xml edit!
		depJars, usedMvn, err := ensureMavenClasspath(ctx, mvnBin, workDir, reactorRoot, modRel, pomPath, jdk.Home, toolEnv, logLine)
		if usedMvn {
			ranMaven = true
		}
		if err != nil {
			return res, fmt.Errorf("解析 Maven 依赖类路径失败: %w", err)
		}

		// Order: module target/classes -> sibling modules target/classes -> dependency JARs
		classpathEntries = append(classpathEntries, classesDir)
		for _, sc := range siblingClasses {
			if fi, serr := os.Stat(sc); serr == nil && fi.IsDir() {
				classpathEntries = append(classpathEntries, sc)
			}
		}
		for _, j := range depJars {
			if j != "" {
				classpathEntries = append(classpathEntries, j)
				jarCount++
			}
		}
	} else {
		// Gradle or standalone Java class
		for _, cand := range []string{"build/classes/java/main", "build/resources/main", "target/classes", "out/production"} {
			full := filepath.Join(workDir, filepath.FromSlash(cand))
			if fi, serr := os.Stat(full); serr == nil && fi.IsDir() {
				classpathEntries = append(classpathEntries, full)
			}
		}
		// Standalone single-file Java: compile with javac if .class is missing or older than .java
		clsRel := strings.ReplaceAll(mainClass, ".", string(filepath.Separator))
		javaFile := filepath.Join(workDir, clsRel+".java")
		clsFile := filepath.Join(workDir, clsRel+".class")
		if len(classpathEntries) == 0 {
			if existsRegularFile(javaFile) {
				if needsStandaloneJavac(javaFile, clsFile) {
					javacBin := filepath.Join(jdk.Home, "bin", "javac")
					if existsRegularFile(javacBin) {
						logLine("dim", "[Build] Compiling "+filepath.Base(javaFile)+"…")
						cCmd := exec.CommandContext(ctx, javacBin, javaFile)
						cCmd.Dir = workDir
						cCmd.Env = toolEnv
						if out, err := cCmd.CombinedOutput(); err != nil {
							for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
								logLine("err", ln)
							}
							return res, fmt.Errorf("javac 编译失败: %w", err)
						}
					}
				}
			}
			classpathEntries = append(classpathEntries, ".")
		}
	}

	res.SkippedMvn = !ranMaven
	cpJoined := strings.Join(dedupStrings(classpathEntries), string(os.PathListSeparator))

	// Step 3: Build direct JVM command (zero Maven wrapper, instant startup!)
	args := []string{jdk.JavaBin}
	dispArgs := []string{"java"}
	if debug && debugPort > 0 {
		jdwp := JDWPArg(debugPort, false)
		args = append(args, jdwp)
		dispArgs = append(dispArgs, jdwp)
	}
	if hasPom {
		args = append(args, "-Dspring.output.ansi.enabled=NEVER")
	}
	if prof := p("profiles"); prof != "" {
		flag := "-Dspring.profiles.active=" + prof
		args = append(args, flag)
		dispArgs = append(dispArgs, flag)
	}
	for _, opt := range split(p("vmOpts")) {
		args = append(args, opt)
		dispArgs = append(dispArgs, opt)
	}

	// Shorten huge classpaths via @argfile (JDK 9+) or CLASSPATH env (JDK 8), matching IDEA's Shorten command line
	cpSummary := cpJoined
	if jarCount > 0 {
		cpSummary = fmt.Sprintf("target/classes (+%d jars)", jarCount)
	} else if len(cpSummary) > 80 {
		cpSummary = cpSummary[:77] + "…"
	}
	if cpJoined != "" {
		if len(cpJoined) > 32*1024 && jdk.Major >= 9 && hasPom {
			argFile := filepath.Join(workDir, "target", ".omni-cp.argfile")
			_ = os.MkdirAll(filepath.Dir(argFile), 0o755)
			escaped := strings.ReplaceAll(cpJoined, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			if werr := os.WriteFile(argFile, []byte("-cp\n\""+escaped+"\"\n"), 0o644); werr == nil {
				args = append(args, "@"+argFile)
				dispArgs = append(dispArgs, "-cp", cpSummary)
			} else {
				args = append(args, "-cp", cpJoined)
				dispArgs = append(dispArgs, "-cp", cpSummary)
			}
		} else if len(cpJoined) > 64*1024 && jdk.Major > 0 && jdk.Major < 9 {
			res.ExtraEnv["CLASSPATH"] = cpJoined
			dispArgs = append(dispArgs, "-cp", cpSummary)
		} else {
			args = append(args, "-cp", cpJoined)
			dispArgs = append(dispArgs, "-cp", cpSummary)
		}
	}

	args = append(args, mainClass)
	dispArgs = append(dispArgs, mainClass)
	for _, pa := range split(p("progArgs")) {
		args = append(args, pa)
		dispArgs = append(dispArgs, pa)
	}

	res.Argv = args
	res.DisplayCmd = strings.Join(dispArgs, " ")
	res.WorkDir = workDir
	return res, nil
}

func existsRegularFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// findMavenReactor checks whether workDir is a child module of a multi-module parent pom.xml.
func findMavenReactor(workDir string) (reactorRoot, modRel string, siblingClasses []string) {
	parent := filepath.Dir(workDir)
	for depth := 0; depth < 2 && parent != "" && parent != workDir && parent != "/"; depth++ {
		parentPom := filepath.Join(parent, "pom.xml")
		raw, err := os.ReadFile(parentPom)
		if err != nil {
			break
		}
		txt := string(raw)
		mods := rePomModules.FindAllStringSubmatch(txt, -1)
		if len(mods) == 0 {
			break
		}
		rel, rerr := filepath.Rel(parent, workDir)
		if rerr != nil {
			break
		}
		rel = filepath.ToSlash(rel)
		matched := false
		var sibs []string
		for _, m := range mods {
			if len(m) != 2 {
				continue
			}
			modName := filepath.ToSlash(strings.TrimSpace(m[1]))
			if modName == rel {
				matched = true
			} else {
				sibs = append(sibs, filepath.Join(parent, filepath.FromSlash(modName), "target", "classes"))
			}
		}
		if matched {
			return parent, rel, sibs
		}
		parent = filepath.Dir(parent)
	}
	return "", "", nil
}

func resolveMavenBinary(workDir, reactorRoot string, env []string) string {
	for _, dir := range []string{workDir, reactorRoot} {
		if dir != "" && existsRegularFile(filepath.Join(dir, "mvnw")) {
			return filepath.Join(dir, "mvnw")
		}
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			for _, d := range filepath.SplitList(strings.TrimPrefix(kv, "PATH=")) {
				cand := filepath.Join(d, "mvn")
				if existsRegularFile(cand) {
					return cand
				}
			}
		}
	}
	return "mvn"
}

// needsMavenCompile reports true ONLY if the target .class file is missing or any source/resource under src/main is newer.
func needsMavenCompile(workDir, mainClass string, siblingClasses []string) bool {
	clsPath := filepath.Join(workDir, "target", "classes", filepath.FromSlash(strings.ReplaceAll(mainClass, ".", "/"))+".class")
	fi, err := os.Stat(clsPath)
	if err != nil || fi.IsDir() {
		return true
	}
	clsTime := fi.ModTime()

	// Also verify sibling module classes exist in multi-module repos
	for _, sc := range siblingClasses {
		modDir := filepath.Dir(filepath.Dir(sc))
		if _, err := os.Stat(filepath.Join(modDir, "src", "main", "java")); err == nil {
			if sfi, serr := os.Stat(sc); serr != nil || !sfi.IsDir() {
				return true
			}
		}
	}

	// Fast walk of src/main to see if any source or resource was modified after last compile
	stale := false
	srcMain := filepath.Join(workDir, "src", "main")
	_ = filepath.WalkDir(srcMain, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() || stale {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.ModTime().After(clsTime) {
			stale = true
			return fs.SkipAll
		}
		return nil
	})
	return stale
}

func needsStandaloneJavac(javaFile, clsFile string) bool {
	cfi, err := os.Stat(clsFile)
	if err != nil || cfi.IsDir() {
		return true
	}
	jfi, err := os.Stat(javaFile)
	if err != nil {
		return false
	}
	return jfi.ModTime().After(cfi.ModTime())
}

func runQuietMavenCompile(ctx context.Context, mvnBin, workDir, reactorRoot, modRel string, env []string, logLine func(kind, line string)) error {
	runDir := workDir
	baseArgs := []string{"-q", "-DskipTests", "compile"}
	if reactorRoot != "" && modRel != "" {
		runDir = reactorRoot
		baseArgs = []string{"-q", "-pl", modRel, "-am", "-DskipTests", "compile"}
	}

	// Offline first (-o) for instant local build; fall back to online if missing local artifact.
	offlineArgs := append([]string{"-o"}, baseArgs...)
	cmd := exec.CommandContext(ctx, mvnBin, offlineArgs...)
	cmd.Dir = runDir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	outStr := string(out)
	if strings.Contains(outStr, "offline mode") || strings.Contains(outStr, "Cannot access") || strings.Contains(outStr, "not been downloaded") {
		cmd2 := exec.CommandContext(ctx, mvnBin, baseArgs...)
		cmd2.Dir = runDir
		cmd2.Env = env
		out, err = cmd2.CombinedOutput()
		if err == nil {
			return nil
		}
	}
	for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			logLine("err", t)
		}
	}
	return err
}

func ensureMavenClasspath(
	ctx context.Context,
	mvnBin, workDir, reactorRoot, modRel, pomPath, jdkHome string,
	env []string,
	logLine func(kind, line string),
) (jars []string, ranMaven bool, err error) {
	targetDir := filepath.Join(workDir, "target")
	cacheFile := filepath.Join(targetDir, ".omni-classpath.txt")
	stampFile := filepath.Join(targetDir, ".omni-classpath.stamp")

	wantStamp := buildClasspathStamp(pomPath, reactorRoot, jdkHome)
	if prevStamp, serr := os.ReadFile(stampFile); serr == nil && strings.TrimSpace(string(prevStamp)) == wantStamp {
		if rawCP, cerr := os.ReadFile(cacheFile); cerr == nil {
			return splitClasspathList(string(rawCP)), false, nil
		}
	}

	ranMaven = true
	logLine("dim", "[Classpath] Resolving Maven dependencies (cached for subsequent runs)…")
	_ = os.MkdirAll(targetDir, 0o755)

	resolveScope := func(scope, outFile string) ([]string, error) {
		runDir := workDir
		baseArgs := []string{
			"-q",
			"dependency:build-classpath",
			"-Dmdep.outputFile=" + outFile,
			"-DincludeScope=" + scope,
		}
		if reactorRoot != "" && modRel != "" {
			runDir = reactorRoot
			baseArgs = append([]string{"-pl", modRel, "-am", "-DskipTests", "compile"}, baseArgs...)
		}
		offlineArgs := append([]string{"-o"}, baseArgs...)
		cmd := exec.CommandContext(ctx, mvnBin, offlineArgs...)
		cmd.Dir = runDir
		cmd.Env = env
		out, rerr := cmd.CombinedOutput()
		if rerr != nil {
			cmd2 := exec.CommandContext(ctx, mvnBin, baseArgs...)
			cmd2.Dir = runDir
			cmd2.Env = env
			out, rerr = cmd2.CombinedOutput()
			if rerr != nil {
				for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					if t := strings.TrimSpace(ln); t != "" {
						logLine("err", t)
					}
				}
				return nil, rerr
			}
		}
		raw, rerr := os.ReadFile(outFile)
		if rerr != nil {
			return nil, rerr
		}
		return splitClasspathList(string(raw)), nil
	}

	runtimeJars, err := resolveScope("runtime", cacheFile)
	if err != nil {
		return nil, true, err
	}

	// Include `provided` scope JARs (like spring-boot-starter-tomcat in WAR projects) — just like IDEA's "Include Provided scope"!
	merged := runtimeJars
	if rawPom, perr := os.ReadFile(pomPath); perr == nil {
		txt := string(rawPom)
		if strings.Contains(txt, "<scope>provided</scope>") || strings.Contains(txt, "<packaging>war</packaging>") {
			compFile := filepath.Join(targetDir, ".omni-classpath-compile.txt")
			if compJars, cerr := resolveScope("compile", compFile); cerr == nil {
				merged = dedupStrings(append(merged, compJars...))
				_ = os.WriteFile(cacheFile, []byte(strings.Join(merged, string(os.PathListSeparator))), 0o644)
			}
			_ = os.Remove(compFile)
		}
	}

	_ = os.WriteFile(stampFile, []byte(wantStamp+"\n"), 0o644)
	return merged, true, nil
}

func buildClasspathStamp(pomPath, reactorRoot, jdkHome string) string {
	var b strings.Builder
	b.WriteString("v2|")
	b.WriteString(jdkHome)
	for _, p := range []string{pomPath, filepath.Join(reactorRoot, "pom.xml")} {
		if p == "" || p == "pom.xml" {
			continue
		}
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "|%s:%d:%d", p, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return b.String()
}

func splitClasspathList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := filepath.SplitList(raw)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Helper kept so time import stays available if build diagnostics report duration.
func formatElapsedMS(start time.Time) int64 {
	return max(int64(1), time.Since(start).Milliseconds())
}
