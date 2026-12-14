package runcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseJavaMajorAndPomDetection(t *testing.T) {
	cases := map[string]int{
		"1.8":         8,
		"1.8.0_401":   8,
		"8":           8,
		"11.0.22":     11,
		"17":          17,
		"21.0.3":      21,
		"VERSION_1_8": 8,
		"VERSION_17":  17,
	}
	for in, want := range cases {
		if got := ParseJavaMajor(in); got != want {
			t.Fatalf("ParseJavaMajor(%q) = %d, want %d", in, got, want)
		}
	}

	dir := t.TempDir()
	pom := `<project><properties><java.version>1.8</java.version></properties></project>`
	if err := os.WriteFile(filepath.Join(dir, "pom.xml"), []byte(pom), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DetectRequiredJavaMajor(dir); got != 8 {
		t.Fatalf("DetectRequiredJavaMajor(pom 1.8) = %d, want 8", got)
	}

	// Also verify <jdk.version>1.8</jdk.version> and Spring Boot 2.5 parent fallback
	dir2 := t.TempDir()
	pom2 := `<project><properties><jdk.version>1.8</jdk.version></properties></project>`
	_ = os.WriteFile(filepath.Join(dir2, "pom.xml"), []byte(pom2), 0o644)
	if got := DetectRequiredJavaMajor(dir2); got != 8 {
		t.Fatalf("DetectRequiredJavaMajor(<jdk.version>1.8) = %d, want 8", got)
	}

	dir3 := t.TempDir()
	pom3 := `<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>2.5.15</version></parent></project>`
	_ = os.WriteFile(filepath.Join(dir3, "pom.xml"), []byte(pom3), 0o644)
	if got := DetectRequiredJavaMajor(dir3); got != 8 {
		t.Fatalf("DetectRequiredJavaMajor(spring-boot 2.5.15 fallback) = %d, want 8", got)
	}

	// Verify multi-module Maven @SpringBootApplication discovery
	multi := t.TempDir()
	_ = os.WriteFile(filepath.Join(multi, "pom.xml"), []byte(`<project><packaging>pom</packaging><modules><module>app-admin</module></modules></project>`), 0o644)
	_ = os.MkdirAll(filepath.Join(multi, "app-admin", "src", "main", "java", "com", "wisdom"), 0o755)
	_ = os.WriteFile(filepath.Join(multi, "app-admin", "pom.xml"), []byte(`<project><artifactId>app-admin</artifactId></project>`), 0o644)
	_ = os.WriteFile(filepath.Join(multi, "app-admin", "src", "main", "java", "com", "wisdom", "WisdomApp.java"),
		[]byte("package com.wisdom;\n@SpringBootApplication\npublic class WisdomApp { public static void main(String[] args) {} }\n"), 0o644)
	apps := DiscoverJavaApps(multi, multi)
	if len(apps) != 1 || apps[0].MainClass != "com.wisdom.WisdomApp" || apps[0].ModuleRel != "app-admin" || !apps[0].IsSpring {
		t.Fatalf("expected multi-module Spring Boot app discovery, got %+v", apps)
	}
}

func TestResolveExecutionJavaDebugModes(t *testing.T) {
	mvnDir := t.TempDir()
	pom := `<project><dependencies><dependency><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies></project>`
	if err := os.WriteFile(filepath.Join(mvnDir, "pom.xml"), []byte(pom), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Maven Spring Boot debug injects universal JDWP 127.0.0.1:<port>
	rcSpring := RunConfig{
		Name: "Spring Boot", Type: "maven",
		Params: map[string]any{"bin": "mvn", "goals": "spring-boot:run", "profiles": "dev", "vmOpts": "-Xmx512m"},
	}
	argv, _, err := ResolveExecution(rcSpring, mvnDir, true, 5005)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "-Dspring-boot.run.jvmArguments=-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=127.0.0.1:5005 -Xmx512m") {
		t.Fatalf("expected Spring Boot JDWP jvmArguments, got %q", joined)
	}
	if !strings.Contains(joined, "-Pdev") {
		t.Fatalf("expected -Pdev profile, got %q", joined)
	}

	// 2. JUnit config inside Maven repo uses `mvn test` instead of hardcoded `./gradlew`!
	rcJUnit := RunConfig{
		Name: "UserServiceTest", Type: "junit",
		Params: map[string]any{"class": "com.demo.UserServiceTest"},
	}
	argv, _, err = ResolveExecution(rcJUnit, mvnDir, true, 5010)
	if err != nil {
		t.Fatal(err)
	}
	if argv[0] != "mvn" || !strings.Contains(strings.Join(argv, " "), "-Dtest=com.demo.UserServiceTest") || !strings.Contains(strings.Join(argv, " "), "-Dmaven.surefire.debug=") {
		t.Fatalf("expected Maven surefire debug argv for JUnit in Maven project, got %v", argv)
	}

	// 3. Java mainClass config inside Spring Boot Maven repo launches via Maven with main-class & JDWP
	rcJava := RunConfig{
		Name: "App", Type: "java",
		Params: map[string]any{"mainClass": "com.demo.App"},
	}
	argv, _, err = ResolveExecution(rcJava, mvnDir, true, 5015)
	if err != nil {
		t.Fatal(err)
	}
	if argv[0] != "mvn" || !strings.Contains(strings.Join(argv, " "), "-Dspring-boot.run.main-class=com.demo.App") || !strings.Contains(strings.Join(argv, " "), "address=127.0.0.1:5015") {
		t.Fatalf("expected Maven Spring Boot launcher for Java mainClass in pom dir, got %v", argv)
	}

	// 4. Gradle without ./gradlew wrapper falls back to `gradle` + `--debug-jvm`
	gradleDir := t.TempDir()
	rcGradle := RunConfig{Name: "Gradle", Type: "gradle", Params: map[string]any{"tasks": "bootRun"}}
	argv, _, err = ResolveExecution(rcGradle, gradleDir, true, 5020)
	if err != nil {
		t.Fatal(err)
	}
	if argv[0] != "gradle" || !strings.Contains(strings.Join(argv, " "), "--debug-jvm") {
		t.Fatalf("expected fallback gradle --debug-jvm, got %v", argv)
	}
}
