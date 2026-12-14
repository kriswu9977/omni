package runcfg

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// JDKInfo describes one locally installed JDK discovered on the host machine.
type JDKInfo struct {
	Home    string
	Major   int
	Label   string
	JavaBin string
}

var (
	rePomJavaVer     = regexp.MustCompile(`<java\.version>\s*([^<\s]+)\s*</java\.version>`)
	rePomJDKVer      = regexp.MustCompile(`<jdk\.version>\s*([^<\s]+)\s*</jdk\.version>`)
	rePomJavaDashVer = regexp.MustCompile(`<java-version>\s*([^<\s]+)\s*</java-version>`)
	rePomCompRel     = regexp.MustCompile(`<maven\.compiler\.release>\s*([^<\s]+)\s*</maven\.compiler\.release>`)
	rePomCompSrc     = regexp.MustCompile(`<maven\.compiler\.source>\s*([^<\s]+)\s*</maven\.compiler\.source>`)
	rePomCompTgt     = regexp.MustCompile(`<maven\.compiler\.target>\s*([^<\s]+)\s*</maven\.compiler\.target>`)
	rePomSourceTag   = regexp.MustCompile(`<source>\s*([^<\s]+)\s*</source>`)
	rePomTargetTag   = regexp.MustCompile(`<target>\s*([^<\s]+)\s*</target>`)
	reSpringParent   = regexp.MustCompile(`(?s)<artifactId>\s*spring-boot-starter-parent\s*</artifactId>.*?<version>\s*([0-9]+)\.([0-9]+)`)
	reSpringVerProp  = regexp.MustCompile(`<spring-boot\.version>\s*([0-9]+)\.([0-9]+)`)
	reGradleCompat   = regexp.MustCompile(`(?:sourceCompatibility|targetCompatibility)\s*=?\s*['"]?(?:JavaVersion\.VERSION_)?([0-9._]+)['"]?`)
	reGradleToolchn  = regexp.MustCompile(`JavaLanguageVersion\.of\(\s*([0-9]+)\s*\)`)
	reReleaseVer     = regexp.MustCompile(`JAVA_VERSION="([^"]+)"`)
	reJDKDirVer      = regexp.MustCompile(`(?:jdk|openjdk|zulu|corretto|temurin|graalvm|liberica)[-_@]?([0-9]+(?:\.[0-9]+)?)`)
)

// ParseJavaMajor extracts the Java major version number from strings like
// "1.8", "1.8.0_401", "8", "17.0.10", "21", "23.0.2", "VERSION_1_8", "VERSION_17".
func ParseJavaMajor(s string) int {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "VERSION_")
	s = strings.ReplaceAll(s, "_", ".")
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ".")
	first, err := strconv.Atoi(parts[0])
	if err != nil || first <= 0 {
		return 0
	}
	if first == 1 && len(parts) >= 2 {
		if second, err := strconv.Atoi(parts[1]); err == nil && second > 0 {
			return second
		}
	}
	return first
}

// DiscoverLocalJDKs scans standard macOS/Linux JDK installation locations and returns
// all valid local JDKs sorted by major version descending.
func DiscoverLocalJDKs() []JDKInfo {
	var homes []string
	addHome := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" {
			return
		}
		// Resolve Contents/Home on macOS .jdk bundles
		if fi, err := os.Stat(filepath.Join(h, "Contents", "Home", "bin", "java")); err == nil && !fi.IsDir() {
			h = filepath.Join(h, "Contents", "Home")
		}
		javaBin := filepath.Join(h, "bin", "java")
		if fi, err := os.Stat(javaBin); err != nil || fi.IsDir() {
			return
		}
		if realPath, err := filepath.EvalSymlinks(h); err == nil && realPath != "" {
			if fi, serr := os.Stat(filepath.Join(realPath, "bin", "java")); serr == nil && !fi.IsDir() {
				h = realPath
			}
		}
		homes = append(homes, filepath.Clean(h))
	}

	if envHome := os.Getenv("JAVA_HOME"); envHome != "" {
		addHome(envHome)
	}
	homeDir, _ := os.UserHomeDir()
	globs := []string{
		"/Library/Java/JavaVirtualMachines/*.jdk",
		"/Library/Java/JavaVirtualMachines/*/Contents/Home",
		"/opt/homebrew/opt/openjdk*/libexec/openjdk.jdk/Contents/Home",
		"/opt/homebrew/Cellar/openjdk*/*/libexec/openjdk.jdk/Contents/Home",
		"/usr/local/opt/openjdk*/libexec/openjdk.jdk/Contents/Home",
		"/usr/lib/jvm/*",
	}
	if homeDir != "" {
		globs = append(globs,
			filepath.Join(homeDir, "Library", "Java", "JavaVirtualMachines", "*.jdk"),
			filepath.Join(homeDir, "Library", "Java", "JavaVirtualMachines", "*", "Contents", "Home"),
			filepath.Join(homeDir, ".sdkman", "candidates", "java", "*"),
			filepath.Join(homeDir, ".jenv", "versions", "*"),
			filepath.Join(homeDir, ".asdf", "installs", "java", "*"),
			filepath.Join(homeDir, ".mise", "installs", "java", "*"),
		)
	}
	for _, pat := range globs {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			addHome(m)
		}
	}

	seen := map[string]bool{}
	var out []JDKInfo
	for _, h := range homes {
		if seen[h] {
			continue
		}
		seen[h] = true
		major, rawVer := inspectJDKVersion(h)
		label := filepath.Base(h)
		if strings.EqualFold(label, "Home") {
			// e.g. /Library/Java/JavaVirtualMachines/jdk-1.8.jdk/Contents/Home -> jdk-1.8.jdk
			parent := filepath.Base(filepath.Dir(filepath.Dir(h)))
			if parent != "" && parent != "." && parent != "/" {
				label = parent
			}
		}
		if rawVer != "" {
			label = fmt.Sprintf("JDK %d (%s)", major, rawVer)
		} else if major > 0 {
			label = fmt.Sprintf("JDK %d (%s)", major, label)
		}
		out = append(out, JDKInfo{
			Home:    h,
			Major:   major,
			Label:   label,
			JavaBin: filepath.Join(h, "bin", "java"),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Major != out[j].Major {
			return out[i].Major > out[j].Major
		}
		return out[i].Home < out[j].Home
	})
	return out
}

func inspectJDKVersion(home string) (major int, rawVer string) {
	if raw, err := os.ReadFile(filepath.Join(home, "release")); err == nil {
		if m := reReleaseVer.FindStringSubmatch(string(raw)); len(m) == 2 {
			rawVer = strings.TrimSpace(m[1])
			major = ParseJavaMajor(rawVer)
			if major > 0 {
				return major, rawVer
			}
		}
	}
	if m := reJDKDirVer.FindStringSubmatch(strings.ToLower(home)); len(m) == 2 {
		major = ParseJavaMajor(m[1])
	}
	return major, rawVer
}

// DetectRequiredJavaMajor inspects pom.xml or build.gradle(.kts) in workDir (and up to 3 ancestor dirs)
// to determine the Java major version expected by the project (e.g., 8, 11, 17, 21).
func DetectRequiredJavaMajor(workDir string) int {
	if workDir == "" {
		return 0
	}
	springFallback := 0
	dir := workDir
	for depth := 0; depth < 4 && dir != "" && dir != "/" && dir != "."; depth++ {
		if raw, err := os.ReadFile(filepath.Join(dir, "pom.xml")); err == nil {
			txt := string(raw)
			for _, re := range []*regexp.Regexp{
				rePomJavaVer, rePomJDKVer, rePomJavaDashVer,
				rePomCompRel, rePomCompSrc, rePomCompTgt,
				rePomSourceTag, rePomTargetTag,
			} {
				for _, m := range re.FindAllStringSubmatch(txt, -1) {
					if len(m) == 2 && !strings.Contains(m[1], "${") {
						if v := ParseJavaMajor(m[1]); v > 0 {
							return v
						}
					}
				}
			}
			// Infer safe default Java major from Spring Boot version when no explicit java.version is declared
			if springFallback == 0 {
				for _, re := range []*regexp.Regexp{reSpringParent, reSpringVerProp} {
					if m := re.FindStringSubmatch(txt); len(m) == 3 {
						sbMaj, _ := strconv.Atoi(m[1])
						sbMin, _ := strconv.Atoi(m[2])
						switch {
						case sbMaj >= 3:
							springFallback = 17
						case sbMaj == 2 && sbMin <= 5:
							springFallback = 8
						case sbMaj == 2:
							springFallback = 11
						case sbMaj == 1:
							springFallback = 8
						}
						break
					}
				}
			}
		}
		for _, gf := range []string{"build.gradle.kts", "build.gradle"} {
			if raw, err := os.ReadFile(filepath.Join(dir, gf)); err == nil {
				txt := string(raw)
				for _, re := range []*regexp.Regexp{reGradleToolchn, reGradleCompat} {
					if m := re.FindStringSubmatch(txt); len(m) == 2 {
						if v := ParseJavaMajor(m[1]); v > 0 {
							return v
						}
					}
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return springFallback
}

// SelectJDKForConfig chooses the best local JDK for rc running in workDir:
//  1. Explicit `jdk` param (path or major version like "8" / "17" / "21") or `JAVA_HOME` in rc.Env
//  2. Exact match for pom.xml / build.gradle required Java version
//  3. Closest compatible LTS JDK (preferring 17/21/11/8 over bleeding-edge preview JDKs when unknown)
func SelectJDKForConfig(rc RunConfig, workDir string) (JDKInfo, int) {
	// 1. Explicit JAVA_HOME in rc.Env wins
	for _, ev := range rc.Env {
		if ev.Name == "JAVA_HOME" && strings.TrimSpace(ev.Value) != "" {
			h := strings.TrimSpace(ev.Value)
			maj, raw := inspectJDKVersion(h)
			lbl := h
			if maj > 0 && raw != "" {
				lbl = fmt.Sprintf("JDK %d (%s)", maj, raw)
			}
			return JDKInfo{Home: h, Major: maj, Label: lbl, JavaBin: filepath.Join(h, "bin", "java")}, maj
		}
	}

	jdks := DiscoverLocalJDKs()
	reqMajor := DetectRequiredJavaMajor(workDir)

	// Explicit `jdk` param (either a directory path or a version string like "8", "1.8", "17", "21")
	if rc.Params != nil {
		if rawJDK, ok := rc.Params["jdk"].(string); ok && strings.TrimSpace(rawJDK) != "" {
			spec := strings.TrimSpace(rawJDK)
			if fi, err := os.Stat(filepath.Join(spec, "bin", "java")); err == nil && !fi.IsDir() {
				maj, raw := inspectJDKVersion(spec)
				lbl := spec
				if maj > 0 {
					lbl = fmt.Sprintf("JDK %d (%s)", maj, raw)
				}
				return JDKInfo{Home: spec, Major: maj, Label: lbl, JavaBin: filepath.Join(spec, "bin", "java")}, reqMajor
			}
			if want := ParseJavaMajor(spec); want > 0 {
				reqMajor = want
			}
		}
	}

	if len(jdks) == 0 {
		return JDKInfo{}, reqMajor
	}

	if reqMajor > 0 {
		for _, j := range jdks {
			if j.Major == reqMajor {
				return j, reqMajor
			}
		}
		// Prefer lowest JDK >= reqMajor (e.g., if 11 requested and we have 17 & 25, pick 17)
		var best *JDKInfo
		for i := range jdks {
			if jdks[i].Major >= reqMajor {
				if best == nil || jdks[i].Major < best.Major {
					best = &jdks[i]
				}
			}
		}
		if best != nil {
			return *best, reqMajor
		}
	}

	// If $JAVA_HOME is already set in system env and valid, prefer it
	if sysHome := strings.TrimSpace(os.Getenv("JAVA_HOME")); sysHome != "" {
		cleanSys := filepath.Clean(sysHome)
		for _, j := range jdks {
			if filepath.Clean(j.Home) == cleanSys {
				return j, reqMajor
			}
		}
	}

	// Default preference order among LTS versions when no project version is declared: 21 -> 17 -> 11 -> 8 -> newest
	for _, pref := range []int{21, 17, 11, 8} {
		for _, j := range jdks {
			if j.Major == pref {
				return j, reqMajor
			}
		}
	}
	return jdks[0], reqMajor
}

// IsJavaFamily reports whether rc launches a JVM / Java build tool (directly or via shell script).
func IsJavaFamily(rc RunConfig) bool {
	switch rc.Type {
	case "java", "maven", "junit", "gradle":
		return true
	case "shell":
		if rc.Params != nil {
			if sc, ok := rc.Params["script"].(string); ok {
				low := strings.ToLower(strings.TrimSpace(sc))
				return strings.HasPrefix(low, "mvn ") || strings.HasPrefix(low, "./mvnw ") ||
					strings.HasPrefix(low, "java ") || strings.HasPrefix(low, "./gradlew ") ||
					strings.HasPrefix(low, "gradle ") || strings.Contains(low, "spring-boot:run")
			}
		}
	}
	return false
}

// AllocateDebugPort tries preferredPort (e.g. 5005) on 127.0.0.1 and falls back to an OS-assigned free TCP port
// so multiple Java debug sessions never collide with "Address already in use".
func AllocateDebugPort(preferredPort int) int {
	if preferredPort > 0 {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferredPort)); err == nil {
			_ = ln.Close()
			return preferredPort
		}
	}
	if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		return port
	}
	if preferredPort > 0 {
		return preferredPort
	}
	return 5005
}

// JDWPArg builds a universal JDWP agent flag compatible with JDK 8 through JDK 25+
// (`address=127.0.0.1:<port>` works on JDK 8 where `*:5005` fails with transport error 202!).
func JDWPArg(port int, suspend bool) string {
	susp := "n"
	if suspend {
		susp = "y"
	}
	return fmt.Sprintf("-agentlib:jdwp=transport=dt_socket,server=y,suspend=%s,address=127.0.0.1:%d", susp, port)
}

// ResolveExecution builds the exact argv and extra environment overrides for running or debugging rc in workDir.
// Unlike Preview/CommandLine (which has no workDir context), ResolveExecution:
//   - detects pom.xml vs ./gradlew for junit/gradle/java configs
//   - injects universal JDWP flags (-Dspring-boot.run.jvmArguments, -Dmaven.surefire.debug, -agentlib:jdwp, --debug-jvm) when debug=true
//   - auto-resolves classpath or Maven launcher for `java` configs with missing `-cp`
func ResolveExecution(rc RunConfig, workDir string, debug bool, debugPort int) (argv []string, extraEnv map[string]string, err error) {
	extraEnv = map[string]string{}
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
	hasFile := func(name string) bool {
		if workDir == "" {
			return false
		}
		fi, serr := os.Stat(filepath.Join(workDir, name))
		return serr == nil && !fi.IsDir()
	}
	mvnBin := func() string {
		if b := p("bin"); b != "" {
			if b == "./mvnw" && !hasFile("mvnw") {
				return "mvn"
			}
			return b
		}
		if hasFile("mvnw") {
			return "./mvnw"
		}
		return "mvn"
	}
	gradleBin := func() string {
		if hasFile("gradlew") {
			return "./gradlew"
		}
		return "gradle"
	}

	jdwp := JDWPArg(debugPort, false)

	switch rc.Type {
	case "maven":
		bin := mvnBin()
		goals := split(p("goals"))
		if len(goals) == 0 {
			goals = []string{"spring-boot:run"}
		}
		args := append([]string{bin}, goals...)
		if prof := p("profiles"); prof != "" {
			args = append(args, "-P"+prof)
		}
		vmOpts := p("vmOpts")
		joinedGoals := strings.ToLower(strings.Join(goals, " "))
		switch {
		case strings.Contains(joinedGoals, "spring-boot:run"):
			var jvmArgs []string
			if debug {
				jvmArgs = append(jvmArgs, jdwp)
			}
			if vmOpts != "" {
				jvmArgs = append(jvmArgs, vmOpts)
			}
			if len(jvmArgs) > 0 {
				args = append(args, "-Dspring-boot.run.jvmArguments="+strings.Join(jvmArgs, " "))
			}
		case strings.Contains(joinedGoals, "test"):
			if debug {
				args = append(args, "-Dmaven.surefire.debug="+jdwp)
			}
		default:
			if debug {
				extraEnv["MAVEN_OPTS"] = strings.TrimSpace(os.Getenv("MAVEN_OPTS") + " " + jdwp)
			}
		}
		return args, extraEnv, nil

	case "java":
		mainCls := p("mainClass")
		vmOpts := split(p("vmOpts"))
		progArgs := split(p("progArgs"))
		cp := p("classpath")

		// If no explicit classpath is given and this is a Maven project, launch via Maven so all dependencies are on classpath!
		if cp == "" && hasFile("pom.xml") {
			rawPom, _ := os.ReadFile(filepath.Join(workDir, "pom.xml"))
			bin := mvnBin()
			if strings.Contains(string(rawPom), "spring-boot") {
				args := []string{bin, "spring-boot:run"}
				if mainCls != "" {
					args = append(args, "-Dspring-boot.run.main-class="+mainCls)
				}
				var jvmArgs []string
				if debug {
					jvmArgs = append(jvmArgs, jdwp)
				}
				if len(vmOpts) > 0 {
					jvmArgs = append(jvmArgs, strings.Join(vmOpts, " "))
				}
				if len(jvmArgs) > 0 {
					args = append(args, "-Dspring-boot.run.jvmArguments="+strings.Join(jvmArgs, " "))
				}
				if len(progArgs) > 0 {
					args = append(args, "-Dspring-boot.run.arguments="+strings.Join(progArgs, ","))
				}
				return args, extraEnv, nil
			}
			args := []string{bin, "compile", "exec:java"}
			if mainCls != "" {
				args = append(args, "-Dexec.mainClass="+mainCls)
			}
			if len(progArgs) > 0 {
				args = append(args, "-Dexec.args="+strings.Join(progArgs, " "))
			}
			if debug {
				extraEnv["MAVEN_OPTS"] = strings.TrimSpace(os.Getenv("MAVEN_OPTS") + " " + jdwp)
			}
			return args, extraEnv, nil
		}

		// Direct `java` launch with auto-resolved classpath + JDWP before mainClass
		args := []string{"java"}
		if debug {
			args = append(args, jdwp)
		}
		args = append(args, vmOpts...)
		if cp != "" {
			args = append(args, "-cp", cp)
		} else {
			// Check directory existence for compiled classes
			for _, cand := range []string{"target/classes", "build/classes/java/main", "out/production", "."} {
				if workDir != "" {
					if fi, serr := os.Stat(filepath.Join(workDir, filepath.FromSlash(cand))); serr == nil && fi.IsDir() {
						args = append(args, "-cp", cand)
						break
					}
				}
			}
		}
		if mainCls != "" {
			args = append(args, mainCls)
		}
		args = append(args, progArgs...)
		return args, extraEnv, nil

	case "junit":
		cls := p("class")
		if hasFile("pom.xml") && !hasFile("gradlew") && !hasFile("build.gradle") && !hasFile("build.gradle.kts") {
			args := []string{mvnBin(), "test"}
			if cls != "" {
				args = append(args, "-Dtest="+cls)
			}
			if debug {
				args = append(args, "-Dmaven.surefire.debug="+jdwp)
			}
			return args, extraEnv, nil
		}
		args := []string{gradleBin(), "test"}
		if cls != "" {
			args = append(args, "--tests", cls)
		}
		if debug {
			args = append(args, "--debug-jvm")
		}
		return args, extraEnv, nil

	case "gradle":
		tasks := split(p("tasks"))
		if len(tasks) == 0 {
			tasks = []string{"bootRun"}
		}
		args := append([]string{gradleBin()}, tasks...)
		if debug {
			args = append(args, "--debug-jvm")
		}
		return args, extraEnv, nil

	case "shell":
		sc := p("script")
		if debug && IsJavaFamily(rc) && sc != "" && !strings.Contains(sc, "jdwp") && !strings.Contains(sc, "debug-jvm") {
			low := strings.ToLower(sc)
			switch {
			case strings.Contains(low, "spring-boot:run"):
				sc = fmt.Sprintf(`%s -Dspring-boot.run.jvmArguments=%q`, sc, jdwp)
			case strings.Contains(low, "mvn ") && strings.Contains(low, " test"):
				sc = fmt.Sprintf(`%s -Dmaven.surefire.debug=%q`, sc, jdwp)
			case strings.Contains(low, "gradlew") || strings.Contains(low, "gradle "):
				sc = sc + " --debug-jvm"
			default:
				extraEnv["JAVA_TOOL_OPTIONS"] = strings.TrimSpace(os.Getenv("JAVA_TOOL_OPTIONS") + " " + jdwp)
			}
			return []string{"sh", "-c", sc}, extraEnv, nil
		}
	}

	argv, err = CommandLine(rc)
	return argv, extraEnv, err
}
