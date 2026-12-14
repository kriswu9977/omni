package runcfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// EnvVar is a run-configuration environment variable (Secret stored via keychain).
type EnvVar struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

// BeforeTask runs before the main process launches (F-RC-07).
type BeforeTask struct {
	Kind string `json:"kind"` // "build" | "make" | "gotool" | "cfg" | "compose" | "agent"
	Args string `json:"args"`
}

// LogOptions configures console log output capture (F-RC-08).
type LogOptions struct {
	SaveToFile bool   `json:"saveToFile"`
	FilePath   string `json:"filePath"`
	ShowStdout bool   `json:"showStdout"`
	ShowStderr bool   `json:"showStderr"`
}

// AgentAccess configures how Agent may invoke this RunConfig (F-RC-09).
type AgentAccess struct {
	AllowRun          bool   `json:"allowRun"`
	AllowDebugRead    bool   `json:"allowDebugRead"`
	Approve           string `json:"approve"` // "never" | "remoteOnly" | "always"
	AutoAnalyzeOnFail bool   `json:"autoAnalyzeOnFail"`
}

// RunConfig represents one of the 15 GoLand/Omni run & debug configuration types (§4.12).
type RunConfig struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Type          string         `json:"type"` // gobuild|gotest|remote|compose|npm|shell|java|junit|gradle|python|pytest|node|vitest|http|compound
	Project       string         `json:"project"`
	AllowParallel bool           `json:"allowParallel"`
	Shared        bool           `json:"shared"`
	Target        string         `json:"target"` // "local" | "worktree" | "ssh:<host>" | "docker:<container>"
	Temporary     bool           `json:"temporary,omitempty"`
	AgentGen      bool           `json:"agentGen,omitempty"`
	Folder        string         `json:"folder,omitempty"`
	IncludeSysEnv bool           `json:"includeSysEnv"`
	Env           []EnvVar       `json:"env,omitempty"`
	BeforeLaunch  []BeforeTask   `json:"beforeLaunch,omitempty"`
	Log           LogOptions     `json:"log"`
	Agent         AgentAccess    `json:"agent"`
	Params        map[string]any `json:"params,omitempty"`
}

// TypeMeta describes each of the 15 configuration types.
type TypeMeta struct {
	ID        string
	Label     string
	Icon      string
	Debug     bool
	DebugOnly bool
	Lang      string
}

var Types = []TypeMeta{
	{ID: "gobuild", Label: "Go 构建", Icon: "play", Debug: true, Lang: "go"},
	{ID: "gotest", Label: "Go 测试", Icon: "flask-conical", Debug: true, Lang: "go"},
	{ID: "remote", Label: "Go 远程", Icon: "bug", Debug: true, DebugOnly: true, Lang: "go"},
	{ID: "compose", Label: "Docker Compose", Icon: "container", Lang: ""},
	{ID: "npm", Label: "npm / pnpm / yarn", Icon: "package", Lang: "ts"},
	{ID: "shell", Label: "Shell 脚本", Icon: "square-terminal", Lang: ""},
	{ID: "java", Label: "Java 应用", Icon: "coffee", Debug: true, Lang: "java"},
	{ID: "maven", Label: "Maven / Spring Boot", Icon: "coffee", Debug: true, Lang: "java"},
	{ID: "junit", Label: "JUnit", Icon: "flask-conical", Debug: true, Lang: "java"},
	{ID: "gradle", Label: "Gradle", Icon: "hammer", Debug: true, Lang: "java"},
	{ID: "python", Label: "Python", Icon: "code-xml", Debug: true, Lang: "python"},
	{ID: "pytest", Label: "pytest", Icon: "flask-conical", Debug: true, Lang: "python"},
	{ID: "node", Label: "Node.js", Icon: "rocket", Debug: true, Lang: "ts"},
	{ID: "vitest", Label: "Vitest / Jest", Icon: "flask-conical", Debug: true, Lang: "ts"},
	{ID: "http", Label: "HTTP 请求", Icon: "globe", Lang: ""},
	{ID: "compound", Label: "复合", Icon: "layers", Lang: ""},
}

func TypeByID(id string) TypeMeta {
	for _, t := range Types {
		if t.ID == id {
			return t
		}
	}
	return TypeMeta{ID: id, Label: id, Icon: "play"}
}

// IsTestType reports whether cfgType is a test runner configuration (Go Test, pytest, Vitest, JUnit).
func IsTestType(cfgType string) bool {
	switch cfgType {
	case "gotest", "pytest", "vitest", "junit":
		return true
	default:
		return false
	}
}

// DebuggerEngine returns the human-readable debugger engine name for cfgType.
func DebuggerEngine(cfgType string) string {
	switch cfgType {
	case "gobuild", "gotest", "remote":
		return "Delve (dlv)"
	case "node", "vitest", "npm":
		return "Node Inspector"
	case "python", "pytest":
		return "debugpy"
	case "java", "maven", "junit", "gradle":
		return "JDWP"
	default:
		return "Omni Runner"
	}
}

// NewFromTemplate constructs a ready-to-edit RunConfig for any of the 15 IDEA/Omni templates.
func NewFromTemplate(typeID, projectID string, seq int) RunConfig {
	tm := TypeByID(typeID)
	rc := RunConfig{
		ID:            fmt.Sprintf("rc_%s_%d", typeID, seq),
		Name:          tm.Label,
		Type:          tm.ID,
		Project:       projectID,
		Target:        "local",
		IncludeSysEnv: true,
		Log:           LogOptions{ShowStdout: true, ShowStderr: true},
		Agent:         AgentAccess{AllowRun: true, AllowDebugRead: tm.Debug, Approve: "remoteOnly", AutoAnalyzeOnFail: true},
		Params:        map[string]any{"workDir": "."},
	}
	switch typeID {
	case "gobuild":
		rc.Name = fmt.Sprintf("Go Build (%d)", seq)
		rc.Params["package"] = "."
	case "gotest":
		rc.Name = fmt.Sprintf("Go Test (%d)", seq)
		rc.Params["kind"] = "package"
		rc.Params["package"] = "./..."
		rc.Params["toolArgs"] = "-count=1 -v"
	case "remote":
		rc.Name = fmt.Sprintf("Go Remote (%d)", seq)
		rc.Params["host"] = "127.0.0.1"
		rc.Params["port"] = "2345"
	case "compose":
		rc.Name = fmt.Sprintf("Docker Compose (%d)", seq)
		rc.Params["file"] = "docker-compose.yml"
	case "npm":
		rc.Name = fmt.Sprintf("npm dev (%d)", seq)
		rc.Params["pm"] = "npm"
		rc.Params["script"] = "dev"
	case "shell":
		rc.Name = fmt.Sprintf("Shell Script (%d)", seq)
		rc.Params["script"] = "echo \"hello from Omni\""
	case "java":
		rc.Name = fmt.Sprintf("Java App (%d)", seq)
		rc.Params["mainClass"] = "com.example.Main"
	case "maven":
		rc.Name = fmt.Sprintf("Maven (%d)", seq)
		rc.Params["goals"] = "spring-boot:run"
	case "junit":
		rc.Name = fmt.Sprintf("JUnit (%d)", seq)
		rc.Params["class"] = ""
	case "gradle":
		rc.Name = fmt.Sprintf("Gradle (%d)", seq)
		rc.Params["tasks"] = "bootRun"
	case "python":
		rc.Name = fmt.Sprintf("Python (%d)", seq)
		rc.Params["script"] = "main.py"
	case "pytest":
		rc.Name = fmt.Sprintf("pytest (%d)", seq)
		rc.Params["target"] = "."
		rc.Params["args"] = "-v"
	case "node":
		rc.Name = fmt.Sprintf("Node.js (%d)", seq)
		rc.Params["script"] = "index.js"
	case "vitest":
		rc.Name = fmt.Sprintf("Vitest / Jest (%d)", seq)
		rc.Params["file"] = ""
	case "http":
		rc.Name = fmt.Sprintf("HTTP Request (%d)", seq)
		rc.Params["file"] = "requests.http"
		rc.Params["env"] = "dev"
	case "compound":
		rc.Name = fmt.Sprintf("Compound (%d)", seq)
		rc.Params["configs"] = []string{}
	}
	return rc
}

// Validate returns a human-readable validation error if the config is incomplete (F-RC-12).
func Validate(c RunConfig) string {
	if strings.TrimSpace(c.Name) == "" {
		return "配置名称不能为空"
	}
	p := func(k string) string {
		if c.Params == nil {
			return ""
		}
		if v, ok := c.Params[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	switch c.Type {
	case "gobuild":
		if p("package") == "" && p("file") == "" {
			return "请指定要构建的包路径或文件"
		}
	case "gotest":
		if p("package") == "" && p("dir") == "" && p("file") == "" {
			return "请指定测试包、目录或文件"
		}
	case "remote":
		if p("host") == "" || p("port") == "" {
			return "请指定远程主机与 Delve 端口"
		}
	case "shell":
		if p("script") == "" {
			return "请指定脚本路径或命令"
		}
	case "http":
		if p("file") == "" {
			return "请指定 .http 请求文件"
		}
	case "compound":
		if raw, ok := c.Params["configs"]; ok {
			if list, ok := raw.([]string); ok && len(list) == 0 {
				return "复合配置至少需要包含一个子配置"
			}
		}
	}
	return ""
}

// CommandLine generates the exact command line argv used both for live preview (F-RC-04) and execution.
func CommandLine(c RunConfig) ([]string, error) {
	if msg := Validate(c); msg != "" {
		return nil, errors.New(msg)
	}
	p := func(k string) string {
		if c.Params == nil {
			return ""
		}
		if v, ok := c.Params[k].(string); ok {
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
	switch c.Type {
	case "gobuild":
		args := []string{"go", "run"}
		args = append(args, split(p("goArgs"))...)
		if pkg := p("package"); pkg != "" {
			args = append(args, pkg)
		} else {
			args = append(args, p("file"))
		}
		args = append(args, split(p("progArgs"))...)
		return args, nil
	case "gotest":
		args := []string{"go", "test"}
		args = append(args, split(p("toolArgs"))...)
		switch p("kind") {
		case "directory":
			d := strings.TrimPrefix(filepath.ToSlash(p("dir")), "./")
			args = append(args, "./"+d+"/...")
		case "file":
			d := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(p("file"))), "./")
			args = append(args, "./"+d)
		default:
			pkg := p("package")
			if pkg == "" {
				pkg = "./..."
			}
			args = append(args, pkg)
		}
		if pat := p("pattern"); pat != "" {
			args = append(args, "-run", pat)
		}
		return args, nil
	case "remote":
		return []string{"dlv", "connect", p("host") + ":" + p("port")}, nil
	case "compose":
		args := []string{"docker", "compose"}
		if f := p("file"); f != "" {
			args = append(args, "-f", f)
		}
		args = append(args, "up")
		if svc := p("services"); svc != "" {
			args = append(args, split(svc)...)
		}
		return args, nil
	case "npm":
		pm := p("pm")
		if pm == "" {
			pm = "npm"
		}
		sc := p("script")
		if sc == "" {
			sc = "dev"
		}
		args := []string{pm, "run", sc}
		args = append(args, split(p("args"))...)
		return args, nil
	case "shell":
		args := []string{"sh", "-c", p("script")}
		return args, nil
	case "java":
		args := []string{"java"}
		args = append(args, split(p("vmOpts"))...)
		if prof := p("profiles"); prof != "" {
			args = append(args, "-Dspring.profiles.active="+prof)
		}
		args = append(args, p("mainClass"))
		args = append(args, split(p("progArgs"))...)
		return args, nil
	case "maven":
		bin := p("bin")
		if bin == "" {
			bin = "mvn"
		}
		goals := split(p("goals"))
		if len(goals) == 0 {
			goals = []string{"spring-boot:run"}
		}
		args := append([]string{bin}, goals...)
		if prof := p("profiles"); prof != "" {
			args = append(args, "-P"+prof)
		}
		return args, nil
	case "junit":
		args := []string{"./gradlew", "test"}
		if cls := p("class"); cls != "" {
			args = append(args, "--tests", cls)
		}
		return args, nil
	case "gradle":
		tasks := split(p("tasks"))
		if len(tasks) == 0 {
			tasks = []string{"bootRun"}
		}
		return append([]string{"./gradlew"}, tasks...), nil
	case "python":
		args := []string{"python3", p("script")}
		args = append(args, split(p("progArgs"))...)
		return args, nil
	case "pytest":
		args := []string{"pytest"}
		if target := p("target"); target != "" {
			args = append(args, target)
		}
		args = append(args, split(p("args"))...)
		return args, nil
	case "node":
		args := []string{"node", p("script")}
		args = append(args, split(p("args"))...)
		return args, nil
	case "vitest":
		args := []string{"npx", "vitest", "run"}
		if f := p("file"); f != "" {
			args = append(args, f)
		}
		return args, nil
	case "http":
		env := p("env")
		if env == "" {
			env = "dev"
		}
		req := p("request")
		if req == "" {
			req = "全部请求"
		}
		return []string{"omni-http", "--env", env, "--file", p("file"), "--request", req}, nil
	case "compound":
		return []string{"omni-compound", c.Name}, nil
	default:
		return []string{c.Type, c.Name}, nil
	}
}

// Preview formats CommandLine as a single display string for the live preview box.
func Preview(c RunConfig) string {
	argv, err := CommandLine(c)
	if err != nil {
		return "# " + err.Error()
	}
	return strings.Join(argv, " ")
}

// Execute runs a local RunConfig and returns combined output and exit code.
func Execute(ctx context.Context, dir string, c RunConfig) (output string, exitCode int, err error) {
	argv, err := CommandLine(c)
	if err != nil {
		return "", 1, err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			return string(out), ee.ExitCode(), nil
		}
		return string(out), 1, runErr
	}
	return string(out), 0, nil
}

// BeforeTaskPreset represents one context-appropriate Before Launch quick-add button.
type BeforeTaskPreset struct {
	Label string
	Kind  string
	Args  string
}

// BeforeLaunchPresets returns language- and config-type-appropriate Before Launch task presets
// so Java/Node/Python/Rust configs never display Go-only tasks like `go generate`.
func BeforeLaunchPresets(c RunConfig, projectLang string) []BeforeTaskPreset {
	script := ""
	if c.Params != nil {
		if v, ok := c.Params["script"].(string); ok {
			script = strings.ToLower(v)
		}
	}
	lang := strings.ToLower(strings.TrimSpace(projectLang))

	switch {
	case c.Type == "gobuild" || c.Type == "gotest" || c.Type == "remote" || strings.HasPrefix(script, "go "):
		return []BeforeTaskPreset{
			{Label: "go build", Kind: "build", Args: "go build ./..."},
			{Label: "go generate", Kind: "gotool", Args: "go generate ./..."},
			{Label: "Make", Kind: "make", Args: "make build"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case c.Type == "maven" || strings.Contains(script, "mvn ") || strings.Contains(script, "mvnw"):
		return []BeforeTaskPreset{
			{Label: "mvn compile", Kind: "build", Args: "mvn compile"},
			{Label: "mvn test-compile", Kind: "maven", Args: "mvn test-compile"},
			{Label: "外部命令", Kind: "shell", Args: "mvn -q dependency:resolve"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case c.Type == "gradle" || strings.Contains(script, "gradle"):
		return []BeforeTaskPreset{
			{Label: "gradle classes", Kind: "build", Args: "./gradlew classes"},
			{Label: "gradle build", Kind: "gradle", Args: "./gradlew build -x test"},
			{Label: "外部命令", Kind: "shell", Args: "./gradlew check"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case c.Type == "java" || c.Type == "junit":
		return []BeforeTaskPreset{
			{Label: "编译项目", Kind: "build", Args: "mvn compile"},
			{Label: "编译测试", Kind: "maven", Args: "mvn test-compile"},
			{Label: "外部命令", Kind: "shell", Args: "echo ready"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case c.Type == "npm" || c.Type == "node" || c.Type == "vitest" || strings.Contains(script, "npm ") || strings.Contains(script, "pnpm ") || strings.Contains(script, "yarn "):
		return []BeforeTaskPreset{
			{Label: "npm build", Kind: "build", Args: "npm run build"},
			{Label: "类型检查", Kind: "tsc", Args: "npx tsc --noEmit"},
			{Label: "外部命令", Kind: "shell", Args: "npm install"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case c.Type == "python" || c.Type == "pytest" || strings.Contains(script, "python") || strings.Contains(script, "uvicorn") || strings.Contains(script, "pytest"):
		return []BeforeTaskPreset{
			{Label: "安装依赖", Kind: "pip", Args: "pip install -r requirements.txt"},
			{Label: "pytest", Kind: "pytest", Args: "pytest -q"},
			{Label: "外部命令", Kind: "shell", Args: "python3 manage.py migrate"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case strings.Contains(script, "cargo ") || lang == "rust":
		return []BeforeTaskPreset{
			{Label: "cargo build", Kind: "build", Args: "cargo build"},
			{Label: "cargo check", Kind: "cargo", Args: "cargo check"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case strings.Contains(lang, "go"):
		return []BeforeTaskPreset{
			{Label: "go build", Kind: "build", Args: "go build ./..."},
			{Label: "go generate", Kind: "gotool", Args: "go generate ./..."},
			{Label: "Make", Kind: "make", Args: "make build"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	case strings.Contains(lang, "java") || strings.Contains(lang, "kotlin"):
		return []BeforeTaskPreset{
			{Label: "mvn compile", Kind: "build", Args: "mvn compile"},
			{Label: "外部命令", Kind: "shell", Args: "mvn -q test-compile"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	default:
		return []BeforeTaskPreset{
			{Label: "构建", Kind: "build", Args: "build"},
			{Label: "外部命令", Kind: "shell", Args: "echo before-launch"},
			{Label: "Compose", Kind: "compose", Args: "docker compose up -d"},
		}
	}
}

// Clone deep-copies a RunConfig for draft editing inside the dialog.
func Clone(c RunConfig) RunConfig {
	b, _ := json.Marshal(c)
	var out RunConfig
	_ = json.Unmarshal(b, &out)
	return out
}
