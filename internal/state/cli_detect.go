package state

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/store"
	"omni/internal/view/dock"
)

type cliSpec struct {
	id          string
	name        string
	cmd         string
	altCmds     []string
	color       string
	letter      string
	protocol    string
	installOpts []CLIInstallOption
	updateCmd   string
	loginCmd    string
	configDirs  []string
	envKeys     []string
	models      []agent.ModelInfo
}

var builtinCLISpecs = []cliSpec{
	{
		id: "claude", name: "Claude Code", cmd: "claude",
		color: "#d97757", letter: "C", protocol: "ACP · stream-json",
		installOpts: []CLIInstallOption{
			{Label: "npm", Cmd: "npm install -g @anthropic-ai/claude-code"},
			{Label: "curl", Cmd: "curl -fsSL https://claude.ai/install.sh | bash"},
		},
		updateCmd:  "claude update || npm install -g @anthropic-ai/claude-code@latest",
		loginCmd:   "claude",
		configDirs: []string{".claude"},
		envKeys:    []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
		models: []agent.ModelInfo{
			{ID: "claude-opus-4-6", Label: "Opus 4.6"},
			{ID: "claude-sonnet-4-6", Label: "Sonnet 4.6"},
			{ID: "claude-haiku-4-5", Label: "Haiku 4.5"},
		},
	},
	{
		id: "codex", name: "Codex CLI", cmd: "codex",
		color: "#10a37f", letter: "X", protocol: "app-server · JSON-RPC",
		installOpts: []CLIInstallOption{
			{Label: "npm", Cmd: "npm install -g @openai/codex"},
			{Label: "brew", Cmd: "brew install codex"},
		},
		updateCmd:  "npm install -g @openai/codex@latest",
		loginCmd:   "codex login",
		configDirs: []string{".codex"},
		envKeys:    []string{"OPENAI_API_KEY"},
		models: []agent.ModelInfo{
			{ID: "gpt-5-codex", Label: "gpt-5-codex"},
			{ID: "gpt-5", Label: "gpt-5"},
			{ID: "o4-mini", Label: "o4-mini"},
		},
	},
	{
		id: "antigravity", name: "Antigravity CLI", cmd: "agy", altCmds: []string{"antigravity"},
		color: "#4f8cf7", letter: "A", protocol: "ACP · AGY",
		installOpts: []CLIInstallOption{
			{Label: "curl", Cmd: "curl -fsSL https://antigravity.google/install.sh | sh"},
			{Label: "npm", Cmd: "npm install -g @google/antigravity-cli"},
			{Label: "brew", Cmd: "brew install antigravity"},
		},
		updateCmd:  "agy update || npm install -g @google/antigravity-cli@latest",
		loginCmd:   "agy login",
		configDirs: []string{".gemini/antigravity-cli", ".gemini/antigravity"},
		envKeys:    []string{"ANTIGRAVITY_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY"},
		models: []agent.ModelInfo{
			{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
			{ID: "gemini-3-flash", Label: "Gemini 3 Flash"},
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6"},
		},
	},
	{
		id: "qwen", name: "通义千问 Qwen Code", cmd: "qwen", altCmds: []string{"qwen-code"},
		color: "#615ced", letter: "Q", protocol: "ACP · DashScope",
		installOpts: []CLIInstallOption{
			{Label: "npm", Cmd: "npm install -g @qwen-code/qwen-code@latest"},
		},
		updateCmd:  "npm install -g @qwen-code/qwen-code@latest",
		loginCmd:   "qwen",
		configDirs: []string{".qwen"},
		envKeys:    []string{"DASHSCOPE_API_KEY", "QWEN_API_KEY"},
		models: []agent.ModelInfo{
			{ID: "qwen3-coder-plus", Label: "Qwen3 Coder Plus"},
			{ID: "qwen3-coder-480b", Label: "Qwen3 Coder 480B"},
			{ID: "qwq-32b", Label: "QwQ 32B"},
		},
	},
	{
		id: "zhipu", name: "智谱 GLM CLI", cmd: "glm", altCmds: []string{"zhipu", "codegeex", "zhipuai", "z-cli"},
		color: "#3b82f6", letter: "Z", protocol: "ACP · BigModel",
		installOpts: []CLIInstallOption{
			{Label: "curl", Cmd: "curl -fsSL https://raw.githubusercontent.com/xqsit94/glm/main/install.sh | bash"},
			{Label: "npm", Cmd: "npm install -g @zhipu/glm-cli"},
		},
		updateCmd:  "curl -fsSL https://raw.githubusercontent.com/xqsit94/glm/main/install.sh | bash",
		loginCmd:   "glm",
		configDirs: []string{".zhipu", ".glm", ".codegeex"},
		envKeys:    []string{"ZHIPU_API_KEY", "GLM_API_KEY", "BIGMODEL_API_KEY"},
		models: []agent.ModelInfo{
			{ID: "glm-4.5", Label: "GLM-4.5"},
			{ID: "glm-4.5-air", Label: "GLM-4.5 Air"},
			{ID: "codegeex-4", Label: "CodeGeeX-4"},
		},
	},
	{
		id: "kimi", name: "Kimi Code CLI", cmd: "kimi", altCmds: []string{"kimi-code", "kimi-cli"},
		color: "#14b8a6", letter: "K", protocol: "ACP · Moonshot",
		installOpts: []CLIInstallOption{
			{Label: "npm", Cmd: "npm install -g @moonshot-ai/kimi-code@latest"},
			{Label: "uv", Cmd: "uv tool install kimi-cli"},
		},
		updateCmd:  "npm install -g @moonshot-ai/kimi-code@latest",
		loginCmd:   "kimi login",
		configDirs: []string{".kimi"},
		envKeys:    []string{"KIMI_API_KEY", "MOONSHOT_API_KEY"},
		models: []agent.ModelInfo{
			{ID: "kimi-k2", Label: "Kimi K2"},
			{ID: "kimi-k2-thinking", Label: "Kimi K2 Thinking"},
		},
	},
	{
		id: "opencode", name: "OpenCode", cmd: "opencode",
		color: "#f08c4a", letter: "O", protocol: "ACP · Multi-Model",
		installOpts: []CLIInstallOption{
			{Label: "brew", Cmd: "brew install opencode"},
			{Label: "npm", Cmd: "npm install -g @opencode/cli"},
			{Label: "curl", Cmd: "curl -fsSL https://opencode.ai/v2/install | bash"},
		},
		updateCmd:  "brew upgrade opencode || npm install -g @opencode/cli@latest",
		loginCmd:   "opencode auth login",
		configDirs: []string{".config/opencode", ".opencode"},
		envKeys:    []string{"DEEPSEEK_API_KEY", "OPENROUTER_API_KEY"},
		models: []agent.ModelInfo{
			{ID: "opencode/auto", Label: "Auto"},
			{ID: "deepseek-r1", Label: "DeepSeek R1"},
		},
	},
	{
		id: "ollama", name: "Ollama (本地模型)", cmd: "ollama",
		color: "#8a8f98", letter: "L", protocol: "Local HTTP · OpenAI",
		installOpts: []CLIInstallOption{
			{Label: "brew", Cmd: "brew install ollama"},
			{Label: "curl", Cmd: "curl -fsSL https://ollama.com/install.sh | sh"},
		},
		updateCmd:  "brew upgrade ollama",
		loginCmd:   "ollama list",
		configDirs: []string{".ollama"},
		envKeys:    []string{"OLLAMA_HOST"},
		models: []agent.ModelInfo{
			{ID: "qwen2.5-coder:32b", Label: "qwen2.5-coder:32b"},
			{ID: "deepseek-r1:14b", Label: "deepseek-r1:14b"},
		},
	},
}

var (
	cliDirMu   sync.RWMutex
	cachedDirs []string
	semverRe   = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?(?:-[0-9A-Za-z.-]+)?`)
)

// cliSearchDirs returns a deduplicated list of PATH directories including the user's
// login shell PATH (nvm, fnm, volta, homebrew, bun, uv, npm-global, ~/.local/bin, etc.).
func cliSearchDirs() []string {
	cliDirMu.RLock()
	if len(cachedDirs) > 0 {
		out := append([]string(nil), cachedDirs...)
		cliDirMu.RUnlock()
		return out
	}
	cliDirMu.RUnlock()
	return refreshCLISearchDirs()
}

// refreshCLISearchDirs re-discovers PATH directories (important after installing a new CLI
// into ~/.local/bin, ~/.claude/bin, nvm, or homebrew).
func refreshCLISearchDirs() []string {
	home, _ := os.UserHomeDir()
	var raw []string
	addSplit := func(p string) {
		for _, d := range filepath.SplitList(p) {
			if d = strings.TrimSpace(d); d != "" {
				raw = append(raw, d)
			}
		}
	}
	addSplit(os.Getenv("PATH"))

	// Query macOS/Unix login zsh PATH (fast timeout; harmless if sandbox blocks shell)
	if runtime.GOOS != "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "/bin/zsh", "-lc", "echo $PATH").Output(); err == nil {
			addSplit(strings.TrimSpace(string(out)))
		}
	}

	// Standard macOS / Windows / Node / Python / Go / Rust CLI directories
	var common []string
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			common = append(common, filepath.Join(appData, "npm"))
		}
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			common = append(common,
				filepath.Join(localApp, "Programs", "Antigravity", "bin"),
				filepath.Join(localApp, "pnpm"),
				filepath.Join(localApp, "Microsoft", "WinGet", "Links"),
			)
		}
		if home != "" {
			common = append(common,
				filepath.Join(home, ".antigravity", "bin"),
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".claude", "bin"),
				filepath.Join(home, ".opencode", "bin"),
				filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".volta", "bin"),
				filepath.Join(home, "go", "bin"),
				filepath.Join(home, ".cargo", "bin"),
				filepath.Join(home, "scoop", "shims"),
			)
		}
	} else {
		common = []string{
			"/opt/homebrew/bin",
			"/opt/homebrew/sbin",
			"/usr/local/bin",
			"/Applications/Antigravity.app/Contents/Resources/app/bin",
			"/usr/bin",
			"/bin",
		}
		if home != "" {
			common = append(common,
				filepath.Join(home, ".antigravity", "bin"),
				filepath.Join(home, ".antigravity", "antigravity", "bin"),
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".claude", "bin"),
				filepath.Join(home, ".claude", "local"),
				filepath.Join(home, ".opencode", "bin"),
				filepath.Join(home, ".npm-global", "bin"),
				filepath.Join(home, ".pnpm"),
				filepath.Join(home, "Library", "pnpm"),
				filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".volta", "bin"),
				filepath.Join(home, ".asdf", "shims"),
				filepath.Join(home, ".mise", "shims"),
				filepath.Join(home, "go", "bin"),
				filepath.Join(home, ".cargo", "bin"),
			)
			for _, pat := range []string{
				filepath.Join(home, ".nvm", "versions", "node", "*", "bin"),
				filepath.Join(home, ".fnm", "node-versions", "*", "installation", "bin"),
			} {
				if matches, err := filepath.Glob(pat); err == nil {
					raw = append(raw, matches...)
				}
			}
		}
	}
	raw = append(raw, common...)

	seen := map[string]bool{}
	var dedup []string
	for _, d := range raw {
		d = filepath.Clean(d)
		if seen[d] {
			continue
		}
		seen[d] = true
		dedup = append(dedup, d)
	}

	cliDirMu.Lock()
	cachedDirs = dedup
	cliDirMu.Unlock()
	return append([]string(nil), dedup...)
}

func findCLIBinary(cmds []string, dirs []string) (cmdName, fullPath string) {
	for _, bin := range cmds {
		if bin == "" {
			continue
		}
		if runtime.GOOS == "windows" {
			cands := []string{bin + ".exe", bin + ".cmd", bin + ".bat", bin}
			for _, dir := range dirs {
				for _, name := range cands {
					cand := filepath.Join(dir, name)
					if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
						return bin, cand
					}
				}
			}
		} else {
			for _, dir := range dirs {
				cand := filepath.Join(dir, bin)
				fi, err := os.Stat(cand)
				if err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
					return bin, cand
				}
			}
		}
		if p, err := exec.LookPath(bin); err == nil {
			return bin, p
		}
	}
	return "", ""
}

// findCLIBinaryWithShell supplements findCLIBinary with a live login-shell `command -v` lookup
// so binaries installed into custom npm/brew/installer prefixes are always discovered immediately.
func findCLIBinaryWithShell(cmds []string) (cmdName, fullPath string) {
	dirs := refreshCLISearchDirs()
	if c, p := findCLIBinary(cmds, dirs); p != "" {
		return c, p
	}
	if runtime.GOOS == "windows" {
		for _, bin := range cmds {
			if bin == "" {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			cmd := exec.CommandContext(ctx, "where.exe", bin)
			configureProcessGroup(cmd)
			out, err := cmd.Output()
			cancel()
			if err == nil {
				for _, line := range strings.Split(string(out), "\n") {
					resolved := strings.TrimSpace(line)
					if resolved != "" && filepath.IsAbs(resolved) {
						return bin, resolved
					}
				}
			}
		}
		return "", ""
	}
	mergedPath := strings.Join(dirs, string(os.PathListSeparator))
	for _, bin := range cmds {
		if bin == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		cmd := exec.CommandContext(ctx, "/bin/zsh", "-lc", fmt.Sprintf("export PATH=%q:\"$PATH\"; command -v %s", mergedPath, bin))
		out, err := cmd.Output()
		cancel()
		if err == nil {
			resolved := strings.TrimSpace(string(out))
			if resolved != "" && filepath.IsAbs(resolved) {
				return bin, resolved
			}
		}
	}
	return "", ""
}

func probeCLIVersion(binPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	cmd1 := exec.CommandContext(ctx, binPath, "--version")
	configureProcessGroup(cmd1)
	out, err := cmd1.CombinedOutput()
	if err != nil && len(out) == 0 {
		cmd2 := exec.CommandContext(ctx, binPath, "-v")
		configureProcessGroup(cmd2)
		out, _ = cmd2.CombinedOutput()
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return ""
	}
	if m := semverRe.FindString(text); m != "" {
		return m
	}
	if nl := strings.IndexByte(text, '\n'); nl > 0 {
		text = text[:nl]
	}
	if len(text) > 24 {
		text = text[:24]
	}
	return strings.TrimSpace(text)
}

func probeOllamaModels(binPath string) []agent.ModelInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "list")
	configureProcessGroup(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var models []agent.ModelInfo
	for i, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if i == 0 {
			continue // NAME ID SIZE MODIFIED header
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			models = append(models, agent.ModelInfo{ID: fields[0], Label: fields[0]})
		}
		if len(models) >= 6 {
			break
		}
	}
	return models
}

func probeCLIAuth(spec cliSpec, installed bool) string {
	if !installed {
		return i18n.L("未安装", "Not installed")
	}
	for _, k := range spec.envKeys {
		if os.Getenv(k) != "" {
			return k
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, rel := range spec.configDirs {
			if _, serr := os.Stat(filepath.Join(home, rel)); serr == nil {
				return i18n.L("本地已配置 (~/", "Local auth (~/") + rel + ")"
			}
		}
	}
	if spec.id == "ollama" {
		return i18n.L("本地免认证", "Local · No auth")
	}
	return i18n.L("CLI 登录态", "CLI Auth")
}

// pickPreferredInstallOpt chooses the first install option whose package manager is available on disk.
func pickPreferredInstallOpt(opts []CLIInstallOption, dirs []string) int {
	for i, opt := range opts {
		lead := leadingToolOfCommand(opt.Cmd)
		if lead == "" {
			return i
		}
		if _, p := findCLIBinary([]string{lead}, dirs); p != "" {
			return i
		}
	}
	return 0
}

func leadingToolOfCommand(cmdStr string) string {
	fields := strings.Fields(strings.TrimSpace(cmdStr))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// detectCLIProviders concurrently detects Claude, Codex, Gemini, Qwen, Zhipu GLM, Kimi, OpenCode, and Ollama on the local machine.
func detectCLIProviders() []*Provider {
	dirs := refreshCLISearchDirs()
	out := make([]*Provider, len(builtinCLISpecs))
	var wg sync.WaitGroup
	for i, sp := range builtinCLISpecs {
		idx := i
		spec := sp
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmds := append([]string{spec.cmd}, spec.altCmds...)
			foundCmd, binPath := findCLIBinary(cmds, dirs)
			installed := binPath != ""
			status := "missing"
			ver := ""
			models := append([]agent.ModelInfo(nil), spec.models...)
			if installed {
				status = "ok"
				ver = probeCLIVersion(binPath)
				if spec.id == "ollama" {
					if localModels := probeOllamaModels(binPath); len(localModels) > 0 {
						models = localModels
					}
				}
			} else {
				foundCmd = spec.cmd
				binPath = i18n.L("未检测到", "Not found")
			}
			opts := append([]CLIInstallOption(nil), spec.installOpts...)
			optIdx := pickPreferredInstallOpt(opts, dirs)
			installCmd := ""
			if len(opts) > 0 {
				installCmd = opts[optIdx].Cmd
			}
			out[idx] = &Provider{
				ID:            spec.id,
				Kind:          "cli",
				Name:          spec.name,
				Cmd:           foundCmd,
				AltCmds:       spec.altCmds,
				Path:          binPath,
				Auth:          probeCLIAuth(spec, installed),
				Version:       ver,
				Color:         spec.color,
				Letter:        spec.letter,
				Status:        status,
				Protocol:      spec.protocol,
				InstallCmd:    installCmd,
				InstallOpts:   opts,
				InstallOptIdx: optIdx,
				UpdateCmd:     spec.updateCmd,
				LoginCmd:      spec.loginCmd,
				Models:        models,
			}
		}()
	}
	wg.Wait()
	return out
}

// RescanCLIProviders re-scans local PATH & login-shell directories for all supported CLI agents
// while preserving custom API providers and any active installation logs.
func (s *AppState) RescanCLIProviders() int {
	prevByID := map[string]*Provider{}
	var custom []*Provider
	for _, p := range s.Providers {
		if p.Kind == "cli" {
			prevByID[p.ID] = p
		} else {
			custom = append(custom, p)
		}
	}
	fresh := detectCLIProviders()
	found := 0
	for i, fp := range fresh {
		if prev, ok := prevByID[fp.ID]; ok {
			// Keep currently running install/update state intact during manual rescan.
			if prev.Updating {
				fresh[i] = prev
			} else {
				if prev.InstallOptIdx >= 0 && prev.InstallOptIdx < len(fp.InstallOpts) {
					fp.InstallOptIdx = prev.InstallOptIdx
					fp.InstallCmd = fp.InstallOpts[fp.InstallOptIdx].Cmd
				}
				fp.InstallLogs = prev.InstallLogs
				fp.InstallLogOpen = prev.InstallLogOpen
			}
		}
		if fresh[i].Status == "ok" {
			found++
		}
	}
	s.Providers = append(fresh, custom...)
	s.LoadCachedCLIModels()
	s.syncDefaultProvider()
	if s.OnChange != nil || s.RunOnUI != nil || s.ProbeCLIModelsFunc != nil {
		s.RefreshAllCLIModelsAsync()
	}
	return found
}

func (s *AppState) syncDefaultProvider() {
	for _, p := range s.Providers {
		if p.ID == s.ActiveProv && p.Status == "ok" {
			return
		}
	}
	for _, p := range s.Providers {
		if p.Status == "ok" && len(p.Models) > 0 {
			s.ActiveProv = p.ID
			s.ActiveModel = p.Models[0].ID
			return
		}
	}
}

// SelectCLIInstallMethod switches the active installation command option for a CLI provider.
func (s *AppState) SelectCLIInstallMethod(providerID string, idx int) {
	for _, p := range s.Providers {
		if p.ID == providerID && len(p.InstallOpts) > 0 {
			if idx < 0 || idx >= len(p.InstallOpts) {
				idx = 0
			}
			p.InstallOptIdx = idx
			p.InstallCmd = p.InstallOpts[idx].Cmd
			return
		}
	}
}

// CancelCLIAction cancels an active in-progress CLI installation or update.
func (s *AppState) CancelCLIAction(providerID string) {
	for _, p := range s.Providers {
		if p.ID == providerID && p.Updating {
			if p.CancelAction != nil {
				p.CancelAction()
				p.CancelAction = nil
			}
			p.Updating = false
			p.ActionKind = ""
			p.InstallFailed = true
			p.UpdateStatus = i18n.L("已取消", "Canceled")
			p.InstallLogs = append(p.InstallLogs, "[canceled by user]")
			s.Toast("warn", fmt.Sprintf(i18n.L("已取消 %s 操作", "Canceled %s operation"), p.Name))
			return
		}
	}
}

// RunCLIInstallInTerminal opens Omni's built-in Terminal tool window and runs the CLI's
// install or update command interactively.
func (s *AppState) RunCLIInstallInTerminal(providerID string, isUpdate bool) {
	var target *Provider
	for _, p := range s.Providers {
		if p.ID == providerID {
			target = p
			break
		}
	}
	if target == nil {
		return
	}
	cmdStr := target.InstallCmd
	if isUpdate && strings.TrimSpace(target.UpdateCmd) != "" {
		cmdStr = target.UpdateCmd
	}
	if strings.TrimSpace(cmdStr) == "" {
		s.Toast("warn", i18n.L("未配置该 CLI 的安装命令", "No install command configured"))
		return
	}
	s.Modal = ModalNone
	s.Layout.Activate(dock.ToolTerminal, false)
	sess := s.ActiveTermSession()
	if sess == nil {
		sess = s.NewTerminalSession()
	}
	s.ExecTerminalCommand(sess, cmdStr)
	s.Toast("info", fmt.Sprintf(i18n.L("已在内置终端执行：%s", "Running in Terminal: %s"), cmdStr))
}

type persistedAgentPrefs struct {
	ActiveProv    string            `json:"activeProv"`
	ActiveModel   string            `json:"activeModel"`
	ActiveEffort  string            `json:"activeEffort,omitempty"`
	ProvLastModel map[string]string `json:"provLastModel,omitempty"`
}

// LoadActiveAgentPrefs restores the user's last selected default provider/model/effort
// from ~/.omni/agent_prefs.json and synchronizes Settings › Default Routing.
func (s *AppState) LoadActiveAgentPrefs() {
	s.AgentPrefsLoaded = true
	var prefs persistedAgentPrefs
	if err := store.ReadJSON(store.AgentPrefsPath(), &prefs); err != nil {
		s.syncChatRouteSetting()
		return
	}
	if len(prefs.ProvLastModel) > 0 {
		if s.ProvLastModel == nil {
			s.ProvLastModel = map[string]string{}
		}
		for k, v := range prefs.ProvLastModel {
			if k != "" && v != "" {
				s.ProvLastModel[k] = v
			}
		}
	}
	if prefs.ActiveEffort != "" {
		s.ActiveEffort = prefs.ActiveEffort
	}
	if prefs.ActiveProv != "" {
		if p := s.ProviderByID(prefs.ActiveProv); p != nil && (p.Kind != "cli" || p.Status != "missing") {
			s.ActiveProv = p.ID
			if prefs.ActiveModel != "" {
				s.ActiveModel = prefs.ActiveModel
				s.normalizeActiveModelForProvider(p)
			} else if len(p.Models) > 0 {
				s.ActiveModel = p.Models[0].ID
			}
		}
	}
	s.syncChatRouteSetting()
}

// SaveActiveAgentPrefs persists the user's selected default provider/model/effort to ~/.omni/agent_prefs.json.
func (s *AppState) SaveActiveAgentPrefs() error {
	if s.ActiveProv == "" && s.ActiveModel == "" {
		return nil
	}
	prefs := persistedAgentPrefs{
		ActiveProv:    s.ActiveProv,
		ActiveModel:   s.ActiveModel,
		ActiveEffort:  s.ActiveEffort,
		ProvLastModel: s.ProvLastModel,
	}
	return store.WriteJSONAtomic(store.AgentPrefsPath(), prefs)
}

func (s *AppState) saveActiveAgentPrefsIfReady() {
	s.syncChatRouteSetting()
	if s.AgentPrefsLoaded || s.RunOnUI != nil {
		_ = s.SaveActiveAgentPrefs()
	}
}

func (s *AppState) syncChatRouteSetting() {
	if s.Settings == nil || s.ActiveProv == "" || s.ActiveModel == "" {
		return
	}
	want := s.ActiveProv + "|" + s.ActiveModel
	if cur, ok := s.Settings.Get("models.route.chat").(string); !ok || cur != want {
		s.Settings.Set("models.route.chat", want)
	}
}

// SelectAgentProvider switches the active Agent (CLI/API provider) cleanly while preserving
// each Agent's last selected model (or defaulting to its first model).
func (s *AppState) SelectAgentProvider(providerID string) {
	p := s.ProviderByID(providerID)
	if p == nil || (p.Kind == "cli" && p.Status == "missing") {
		return
	}
	if s.ProvLastModel == nil {
		s.ProvLastModel = map[string]string{}
	}
	if s.ActiveProv != "" && s.ActiveModel != "" {
		s.ProvLastModel[s.ActiveProv] = s.ActiveModel
	}
	s.ActiveProv = p.ID
	matched := false
	if prev := s.ProvLastModel[p.ID]; prev != "" {
		for _, m := range p.Models {
			if m.ID == prev {
				s.ActiveModel = prev
				matched = true
				break
			}
		}
	}
	if !matched && len(p.Models) > 0 {
		s.ActiveModel = p.Models[0].ID
	}
	s.saveActiveAgentPrefsIfReady()
}

// SelectModelForActiveAgent sets the active model for the currently selected Agent and remembers it.
func (s *AppState) SelectModelForActiveAgent(modelID string) {
	if modelID == "" {
		return
	}
	if s.ProvLastModel == nil {
		s.ProvLastModel = map[string]string{}
	}
	s.ActiveModel = modelID
	if s.ActiveProv != "" {
		s.ProvLastModel[s.ActiveProv] = modelID
	}
	s.saveActiveAgentPrefsIfReady()
}

// OpenCLILoginInTerminal closes Settings, activates Omni's Terminal with visible guidance,
// and launches the CLI's real interactive login command in a genuine TTY (macOS Terminal.app
// via osascript, or custom LaunchInteractiveTerm hook) so TUI/OAuth sign-in works immediately.
func (s *AppState) OpenCLILoginInTerminal(providerID string) {
	for _, p := range s.Providers {
		if p.ID != providerID {
			continue
		}
		loginCmd := strings.TrimSpace(p.LoginCmd)
		if loginCmd == "" {
			if p.Cmd != "" {
				loginCmd = p.Cmd
			} else {
				loginCmd = p.ID
			}
		}
		// Ensure discovered bin directory is prepended to PATH so fnm/nvm/homebrew CLIs always resolve!
		shellCmd := loginCmd
		if p.Path != "" && filepath.IsAbs(p.Path) {
			binDir := filepath.Dir(p.Path)
			shellCmd = fmt.Sprintf("export PATH=%q:\"$PATH\"; %s", binDir, loginCmd)
		}

		s.Modal = ModalNone
		s.Layout.IDEHidden = false
		s.Layout.Activate(dock.ToolTerminal, false)
		sess := s.ActiveTermSession()
		if sess == nil {
			sess = s.NewTerminalSession()
		}
		if sess.Cwd == "" {
			sess.Cwd = s.DefaultTerminalDir()
		}

		// Record a clear immediate command block inside Omni's built-in Terminal
		blk := TermBlock{
			ID:        fmt.Sprintf("blk_login_%d", time.Now().UnixNano()),
			Cwd:       sess.Cwd,
			Branch:    sess.Branch,
			Command:   loginCmd,
			StartedAt: time.Now(),
			Output: []TermLine{
				{Kind: "sys", Text: fmt.Sprintf(i18n.L("正在为 %s 启动交互式登录终端：%s", "Launching interactive login terminal for %s: %s"), p.Name, loginCmd)},
				{Kind: "out", Text: i18n.L("已在系统终端 (Terminal.app) 打开交互式会话（支持 OAuth / TUI 授权）。登录完成后返回「设置 › 模型与接入」点击「重新检测」即可。", "Opened an interactive Terminal.app window for OAuth / TUI sign-in. Click Rescan in Settings › Models after signing in.")},
			},
		}
		sess.Blocks = append(sess.Blocks, blk)
		sess.Input = loginCmd
		sess.FocusPrompt = true
		sess.ScrollEnd = true

		// Launch real interactive TTY on macOS (or invoke test hook)
		if s.LaunchInteractiveTerm != nil {
			if err := s.LaunchInteractiveTerm(shellCmd); err != nil {
				s.Toast("warn", fmt.Sprintf(i18n.L("外部终端启动失败，已切回内置终端：%v", "External terminal failed: %v"), err))
			} else {
				s.Toast("ok", fmt.Sprintf(i18n.L("已为 %s 打开系统终端执行登录：%s", "Opened Terminal to sign in %s: %s"), p.Name, loginCmd))
			}
			return
		}

		go func(sc, name, lc string) {
			if runtime.GOOS == "windows" {
				_ = exec.Command("cmd.exe", "/C", "start", "cmd.exe", "/K", lc).Start()
				return
			}
			escaped := strings.ReplaceAll(sc, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			script := fmt.Sprintf(`tell application "Terminal"
activate
do script "%s"
end tell`, escaped)
			_ = exec.Command("osascript", "-e", script).Run()
		}(shellCmd, p.Name, loginCmd)

		s.Toast("ok", fmt.Sprintf(i18n.L("已为 %s 打开系统终端执行登录（%s）", "Opened Terminal to sign in %s (%s)"), p.Name, loginCmd))
		return
	}
}

func replaceEnvKey(env []string, key, val string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if eq := strings.IndexByte(kv, '='); eq > 0 && strings.EqualFold(kv[:eq], key) {
			if !replaced {
				out = append(out, kv[:eq]+"="+val)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+val)
	}
	return out
}

// RunCLIInstallOrUpdate asynchronously runs a CLI provider's InstallCmd or UpdateCmd in the user's login shell,
// streams live output into Provider.InstallLogs, refreshes detected path & version, and posts toast feedback.
func (s *AppState) RunCLIInstallOrUpdate(providerID string, isUpdate bool) {
	var target *Provider
	for _, p := range s.Providers {
		if p.ID == providerID {
			target = p
			break
		}
	}
	if target == nil || target.Updating {
		return
	}
	cmdStr := strings.TrimSpace(target.InstallCmd)
	actionLabel := i18n.L("安装", "Installing")
	actionKind := "install"
	if isUpdate {
		cmdStr = strings.TrimSpace(target.UpdateCmd)
		if cmdStr == "" {
			cmdStr = strings.TrimSpace(target.InstallCmd)
		}
		actionLabel = i18n.L("更新", "Updating")
		actionKind = "update"
	}
	if cmdStr == "" {
		s.Toast("warn", i18n.L("未配置该 CLI 的安装/更新命令", "No install/update command configured for this CLI"))
		return
	}

	// Pre-flight check: verify the required package manager exists; if missing and another option is available, auto-switch.
	dirs := refreshCLISearchDirs()
	lead := leadingToolOfCommand(cmdStr)
	if lead != "" {
		if _, p := findCLIBinary([]string{lead}, dirs); p == "" {
			switched := false
			if !isUpdate && len(target.InstallOpts) > 1 {
				for i, opt := range target.InstallOpts {
					altLead := leadingToolOfCommand(opt.Cmd)
					if altLead != "" {
						if _, ap := findCLIBinary([]string{altLead}, dirs); ap != "" {
							target.InstallOptIdx = i
							target.InstallCmd = opt.Cmd
							cmdStr = opt.Cmd
							lead = altLead
							switched = true
							break
						}
					}
				}
			}
			if !switched {
				msg := fmt.Sprintf(i18n.L("本机未检测到 %s，请先安装 %s 或切换其他安装方式", "%s not found in PATH — install %s first or switch install method"), lead, lead)
				target.InstallFailed = true
				target.UpdateStatus = msg
				target.InstallLogs = []string{"$ " + cmdStr, "error: " + msg}
				target.InstallLogOpen = true
				s.Toast("err", fmt.Sprintf("%s %s%s: %s", target.Name, actionLabel, i18n.L("失败", " failed"), msg))
				return
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	target.Updating = true
	target.ActionKind = actionKind
	target.InstallFailed = false
	target.UpdateStatus = actionLabel + "…"
	target.InstallLogs = []string{"$ " + cmdStr}
	target.InstallLogOpen = true
	target.CancelAction = cancel
	name := target.Name
	s.Toast("info", fmt.Sprintf(i18n.L("正在%s %s：%s", "%s %s: %s"), actionLabel, name, cmdStr))

	runUI := func(fn func()) {
		if s.RunOnUI != nil {
			s.RunOnUI(fn)
		} else {
			fn()
			s.Notify()
		}
	}

	go func() {
		defer cancel()
		mergedPath := strings.Join(dirs, string(os.PathListSeparator))
		cmd := buildShellExecCommand(ctx, mergedPath, "", cmdStr)
		configureProcessGroup(cmd)
		cmd.Env = replaceEnvKey(os.Environ(), "PATH", mergedPath)

		prPipe, pwPipe := io.Pipe()
		cmd.Stdout = pwPipe
		cmd.Stderr = pwPipe

		startErr := cmd.Start()
		var lastNonEmpty string
		if startErr != nil {
			_ = pwPipe.Close()
			_ = prPipe.Close()
		} else {
			readDone := make(chan struct{})
			go func() {
				defer close(readDone)
				sc := bufio.NewScanner(prPipe)
				sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
				for sc.Scan() {
					line := strings.TrimRight(ansiEscapeRe.ReplaceAllString(sc.Text(), ""), "\r")
					if strings.TrimSpace(line) == "" {
						continue
					}
					lastNonEmpty = strings.TrimSpace(line)
					ln := line
					runUI(func() {
						if !target.Updating {
							return
						}
						target.InstallLogs = append(target.InstallLogs, ln)
						if len(target.InstallLogs) > 120 {
							target.InstallLogs = target.InstallLogs[len(target.InstallLogs)-120:]
						}
					})
				}
			}()
			waitErr := cmd.Wait()
			_ = pwPipe.Close()
			<-readDone
			_ = prPipe.Close()
			startErr = waitErr
		}

		// Re-probe binary & version across refreshed PATH + login shell `command -v`
		var spec cliSpec
		for _, sp := range builtinCLISpecs {
			if sp.id == providerID {
				spec = sp
				break
			}
		}
		cmds := append([]string{spec.cmd}, spec.altCmds...)
		foundCmd, binPath := findCLIBinaryWithShell(cmds)
		newVer := ""
		var localModels []agent.ModelInfo
		if binPath != "" {
			newVer = probeCLIVersion(binPath)
			if spec.id == "ollama" {
				localModels = probeOllamaModels(binPath)
			}
		}

		runUI(func() {
			if ctx.Err() == context.Canceled && !target.Updating {
				return
			}
			target.Updating = false
			target.ActionKind = ""
			target.CancelAction = nil
			if startErr != nil {
				msg := lastNonEmpty
				if msg == "" {
					msg = startErr.Error()
				}
				if len(msg) > 96 {
					msg = msg[:96] + "…"
				}
				target.InstallFailed = true
				target.UpdateStatus = i18n.L("失败: ", "Failed: ") + msg
				target.InstallLogs = append(target.InstallLogs, "[exit error] "+msg)
				s.Toast("err", fmt.Sprintf("%s %s%s: %s", name, actionLabel, i18n.L("失败", " failed"), msg))
				return
			}
			if binPath != "" {
				target.Status = "ok"
				target.Cmd = foundCmd
				target.Path = binPath
				target.Version = newVer
				target.Auth = probeCLIAuth(spec, true)
				if len(localModels) > 0 {
					target.Models = localModels
				}
				s.syncDefaultProvider()
			}
			verTxt := ""
			if target.Version != "" {
				verTxt = " (v" + target.Version + ")"
			}
			target.InstallFailed = false
			if isUpdate {
				target.UpdateStatus = i18n.L("已是最新", "Up to date") + verTxt
			} else if binPath != "" {
				target.UpdateStatus = i18n.L("已安装", "Installed") + verTxt
			} else {
				target.UpdateStatus = i18n.L("命令已执行，请点击重新检测", "Command finished — click Rescan")
			}
			target.InstallLogs = append(target.InstallLogs, "✓ "+target.UpdateStatus)
			s.Toast("ok", fmt.Sprintf(i18n.L("%s %s完成%s", "%s %s complete%s"), name, actionLabel, verTxt))
		})
	}()
}

// UpdateAllInstalledCLIs kicks off async updates for every currently installed CLI provider.
func (s *AppState) UpdateAllInstalledCLIs() int {
	n := 0
	for _, p := range s.Providers {
		if p.Kind == "cli" && p.Status == "ok" && !p.Updating {
			s.RunCLIInstallOrUpdate(p.ID, true)
			n++
		}
	}
	if n == 0 {
		s.Toast("info", i18n.L("当前本机尚未检测到已安装的 CLI", "No installed CLI agents found to update"))
	}
	return n
}

// ---------- Dynamic CLI Model Discovery & Local Cache (~/.omni/cli_models_cache.json) ----------

var (
	cliAnsiEscapeRe     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	cliModelIDRe        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{2,}$`)
	cliTwoSpaceRe       = regexp.MustCompile(`\s{2,}`)
	tomlModelRowRe      = regexp.MustCompile(`(?m)^\s*model\s*=\s*["']([^"']+)["']`)
	labelEffortSuffixRe = regexp.MustCompile(`\s*\((Low|Medium|High|XHigh|Max)\)\s*$`)
)

func cliModelsCachePath() string {
	return filepath.Join(store.HomeDir(), "cli_models_cache.json")
}

// ParseCLIModelsOutput parses tabular stdout from `agy models` / `opencode models` into ModelInfo entries.
// It strips spinner CR frames (e.g. `\r⠋ Fetching available models...`) and ANSI escapes cleanly.
func ParseCLIModelsOutput(raw string) []agent.ModelInfo {
	var models []agent.ModelInfo
	seen := map[string]bool{}
	for _, rawLine := range strings.Split(raw, "\n") {
		// Handle terminal spinner updates overwritten with carriage returns
		if idx := strings.LastIndexByte(rawLine, '\r'); idx >= 0 {
			rawLine = rawLine[idx+1:]
		}
		line := strings.TrimSpace(cliAnsiEscapeRe.ReplaceAllString(rawLine, ""))
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		// Skip spinner prompts, logs, warnings, headers, and usage lines
		if strings.HasPrefix(low, "fetching") || strings.HasPrefix(low, "error") ||
			strings.HasPrefix(low, "warn") || strings.HasPrefix(low, "usage:") ||
			strings.HasPrefix(low, "failed") || strings.HasPrefix(low, "wraps:") ||
			strings.HasPrefix(low, "model ") || strings.HasPrefix(low, "name ") ||
			strings.HasPrefix(low, "id ") || strings.HasPrefix(line, "|") ||
			strings.HasPrefix(line, "--") || strings.HasPrefix(line, "I1") ||
			strings.HasPrefix(line, "E1") || strings.HasPrefix(line, "W1") {
			continue
		}

		var id, label string
		if parts := cliTwoSpaceRe.Split(line, 2); len(parts) == 2 {
			id = strings.TrimSpace(parts[0])
			label = strings.TrimSpace(parts[1])
		} else {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			id = fields[0]
			if len(fields) > 1 {
				label = strings.Join(fields[1:], " ")
			} else {
				label = id
			}
		}
		// Reject spinner glyphs or non-model prose tokens
		if !cliModelIDRe.MatchString(id) || strings.HasSuffix(id, ":") {
			continue
		}
		if label == "" {
			label = id
		}
		if !seen[id] {
			seen[id] = true
			models = append(models, agent.ModelInfo{ID: id, Label: label})
		}
	}
	return ConsolidateModelEffortVariants(models)
}

// splitEffortSuffix extracts a trailing -low/-medium/-high/-xhigh/-max effort tier from a CLI model ID.
func splitEffortSuffix(id, label string) (baseID, baseLabel, tier string, ok bool) {
	low := strings.ToLower(id)
	for _, suf := range []struct {
		sfx  string
		tier string
	}{
		{"-xhigh", "xhigh"},
		{"-medium", "medium"},
		{"-high", "high"},
		{"-low", "low"},
		{"-max", "xhigh"},
	} {
		if strings.HasSuffix(low, suf.sfx) && len(id) > len(suf.sfx)+2 {
			baseID = id[:len(id)-len(suf.sfx)]
			baseLabel = strings.TrimSpace(labelEffortSuffixRe.ReplaceAllString(label, ""))
			if baseLabel == "" {
				baseLabel = baseID
			}
			return baseID, baseLabel, suf.tier, true
		}
	}
	return id, label, "", false
}

// ConsolidateModelEffortVariants folds repetitive effort-suffixed CLI variants
// (e.g. gemini-4-neon-low/medium/high/xhigh) into a single clean base model entry
// controlled by Omni's top Reasoning Effort selector, preserving exact variant IDs in EffortVariants.
func ConsolidateModelEffortVariants(raw []agent.ModelInfo) []agent.ModelInfo {
	if len(raw) == 0 {
		return raw
	}
	type group struct {
		idx      int
		baseID   string
		label    string
		variants map[string]string
		originals []agent.ModelInfo
	}
	groups := map[string]*group{}
	out := make([]agent.ModelInfo, 0, len(raw))

	for _, m := range raw {
		// Already consolidated entry? Keep intact.
		if len(m.EffortVariants) > 0 {
			out = append(out, m)
			continue
		}
		baseID, baseLabel, tier, hasTier := splitEffortSuffix(m.ID, m.Label)
		if !hasTier {
			out = append(out, m)
			continue
		}
		g := groups[baseID]
		if g == nil {
			g = &group{
				idx:      len(out),
				baseID:   baseID,
				label:    baseLabel,
				variants: map[string]string{},
			}
			groups[baseID] = g
			out = append(out, agent.ModelInfo{
				ID:             baseID,
				Label:          baseLabel,
				EffortVariants: g.variants,
			})
		}
		g.variants[tier] = m.ID
		g.originals = append(g.originals, m)
		out[g.idx].EffortVariants = g.variants
	}
	return out
}

// normalizeActiveModelForProvider migrates a legacy variant model ID (e.g. "gemini-4-neon-high")
// onto its consolidated base model ID ("gemini-4-neon") while keeping the user's selected tier.
func (s *AppState) normalizeActiveModelForProvider(p *Provider) {
	if p == nil || s.ActiveProv != p.ID || len(p.Models) == 0 {
		return
	}
	if providerHasModel(p, s.ActiveModel) {
		return
	}
	// Check if ActiveModel matches one of the consolidated EffortVariants!
	for _, m := range p.Models {
		for tier, variantID := range m.EffortVariants {
			if variantID == s.ActiveModel {
				s.ActiveModel = m.ID
				if s.ProvLastModel != nil {
					s.ProvLastModel[p.ID] = m.ID
				}
				switch tier {
				case "low":
					s.ActiveEffort = "低"
				case "medium":
					s.ActiveEffort = "中"
				case "high":
					s.ActiveEffort = "高"
				case "xhigh":
					s.ActiveEffort = "极高"
				}
				return
			}
		}
	}
	// Otherwise advance stale fallback (e.g. gemini-3-pro) to first real model
	s.ActiveModel = p.Models[0].ID
	if s.ProvLastModel == nil {
		s.ProvLastModel = map[string]string{}
	}
	s.ProvLastModel[p.ID] = p.Models[0].ID
}

// ModelInfoByID returns the ModelInfo struct for (provID, modelID) if present.
func (s *AppState) ModelInfoByID(provID, modelID string) (agent.ModelInfo, bool) {
	p := s.ProviderByID(provID)
	if p == nil {
		return agent.ModelInfo{}, false
	}
	for _, m := range p.Models {
		if m.ID == modelID {
			return m, true
		}
	}
	return agent.ModelInfo{}, false
}

// ResolveEffectiveModelID maps the selected base model + top Reasoning Effort (低/中/高/极高)
// into the exact CLI/API model identifier (e.g. gemini-4-neon + 极高 -> gemini-4-neon-xhigh).
func (s *AppState) ResolveEffectiveModelID(provID, modelID, effort string) string {
	if mi, ok := s.ModelInfoByID(provID, modelID); ok {
		return mi.ResolveForEffort(agent.Effort(effort))
	}
	return modelID
}

// probeCLIModelsForProvider queries the installed CLI binary and/or local CLI config for live available models.
func probeCLIModelsForProvider(provID, binPath string, existing []agent.ModelInfo) ([]agent.ModelInfo, error) {
	var discovered []agent.ModelInfo
	var probeErr error

	runWithPATH := func(timeout time.Duration, bin string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		configureProcessGroup(cmd)
		dirs := cliSearchDirs()
		if binDir := filepath.Dir(bin); binDir != "" && binDir != "." {
			dirs = append([]string{binDir}, dirs...)
		}
		pathVal := strings.Join(dirs, string(os.PathListSeparator))
		cmd.Env = replaceEnvKey(os.Environ(), "PATH", pathVal)
		return cmd.CombinedOutput()
	}

	switch provID {
	case "antigravity":
		if binPath != "" {
			out, err := runWithPATH(15*time.Second, binPath, "models")
			parsed := ParseCLIModelsOutput(string(out))
			if len(parsed) > 0 {
				discovered = parsed
			} else if err != nil {
				probeErr = fmt.Errorf("agy models: %w", err)
			}
		}
		if cfgModel := readLocalCLIModelSetting(provID); cfgModel != "" {
			discovered = prependUniqueModel(discovered, cfgModel)
		}

	case "ollama":
		if binPath != "" {
			if local := probeOllamaModels(binPath); len(local) > 0 {
				discovered = local
			}
		}

	case "opencode":
		if binPath != "" {
			out, err := runWithPATH(8*time.Second, binPath, "models")
			parsed := ParseCLIModelsOutput(string(out))
			if len(parsed) > 0 {
				discovered = parsed
			} else if err != nil {
				probeErr = err
			}
		}

	default:
		// Claude / Codex / Qwen / GLM / Kimi: merge any user-configured model from local CLI settings
		if cfgModel := readLocalCLIModelSetting(provID); cfgModel != "" {
			discovered = prependUniqueModel(append([]agent.ModelInfo(nil), existing...), cfgModel)
		}
	}

	return discovered, probeErr
}

func readLocalCLIModelSetting(provID string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	readJSONModel := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(home, rel))
		if err != nil {
			return ""
		}
		var obj map[string]any
		if json.Unmarshal(b, &obj) != nil {
			return ""
		}
		for _, k := range []string{"model", "defaultModel", "default_model"} {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	switch provID {
	case "antigravity":
		if m := readJSONModel(".gemini/antigravity-cli/settings.json"); m != "" {
			return m
		}
		return readJSONModel(".gemini/antigravity/settings.json")
	case "claude":
		return readJSONModel(".claude/settings.json")
	case "codex":
		b, err := os.ReadFile(filepath.Join(home, ".codex/config.toml"))
		if err == nil {
			if m := tomlModelRowRe.FindStringSubmatch(string(b)); len(m) == 2 {
				return strings.TrimSpace(m[1])
			}
		}
		return readJSONModel(".codex/config.json")
	case "qwen":
		return readJSONModel(".qwen/settings.json")
	}
	return ""
}

func prependUniqueModel(list []agent.ModelInfo, id string) []agent.ModelInfo {
	id = strings.TrimSpace(id)
	if id == "" {
		return list
	}
	for _, m := range list {
		if m.ID == id {
			return list
		}
	}
	return append([]agent.ModelInfo{{ID: id, Label: id}}, list...)
}

// LoadCachedCLIModels restores previously discovered CLI models from ~/.omni/cli_models_cache.json
// so cold startup immediately exposes real account models (e.g. Gemini 4 Neon) with zero delay.
func (s *AppState) LoadCachedCLIModels() {
	var cache map[string][]agent.ModelInfo
	if err := store.ReadJSON(cliModelsCachePath(), &cache); err != nil || len(cache) == 0 {
		return
	}
	for _, p := range s.Providers {
		if p.Kind != "cli" {
			continue
		}
		if cached, ok := cache[p.ID]; ok && len(cached) > 0 {
			p.Models = ConsolidateModelEffortVariants(cached)
			s.normalizeActiveModelForProvider(p)
		}
	}
}

// SaveCachedCLIModels persists discovered CLI model lists to ~/.omni/cli_models_cache.json.
func (s *AppState) SaveCachedCLIModels() error {
	cache := map[string][]agent.ModelInfo{}
	_ = store.ReadJSON(cliModelsCachePath(), &cache)
	if cache == nil {
		cache = map[string][]agent.ModelInfo{}
	}
	for _, p := range s.Providers {
		if p.Kind == "cli" && len(p.Models) > 0 {
			cache[p.ID] = p.Models
		}
	}
	return store.WriteJSONAtomic(cliModelsCachePath(), cache)
}

func providerHasModel(p *Provider, modelID string) bool {
	if p == nil || modelID == "" {
		return false
	}
	for _, m := range p.Models {
		if m.ID == modelID {
			return true
		}
	}
	return false
}

// RefreshProviderModelsAsync asynchronously queries the local CLI (e.g. `agy models`, `ollama list`)
// for live available models, updates the provider & active selection if stale, and caches the result.
func (s *AppState) RefreshProviderModelsAsync(provID string, userInitiated bool) {
	prov := s.ProviderByID(provID)
	if prov == nil || prov.Kind != "cli" || prov.Status != "ok" || prov.ModelsLoading {
		return
	}
	binPath := provBinPath(prov)
	if binPath == "" && s.ProbeCLIModelsFunc == nil {
		return
	}
	prov.ModelsLoading = true
	prov.ModelsStatus = i18n.L("正在拉取可用模型…", "Fetching available models…")
	existing := append([]agent.ModelInfo(nil), prov.Models...)
	probeFn := s.ProbeCLIModelsFunc
	s.Notify()

	go func() {
		var discovered []agent.ModelInfo
		var err error
		if probeFn != nil {
			discovered, err = probeFn(provID, binPath)
		} else {
			discovered, err = probeCLIModelsForProvider(provID, binPath, existing)
		}
		s.dispatchAgentUI(func() {
			p := s.ProviderByID(provID)
			if p == nil {
				return
			}
			p.ModelsLoading = false
			p.ModelsProbed = true
			if len(discovered) > 0 {
				p.Models = ConsolidateModelEffortVariants(discovered)
				p.ModelsStatus = fmt.Sprintf(i18n.L("已同步 %d 个可用模型", "Synced %d models"), len(p.Models))
				s.normalizeActiveModelForProvider(p)
				_ = s.SaveCachedCLIModels()
				if userInitiated {
					s.Toast("ok", fmt.Sprintf(i18n.L("已从 %s 同步 %d 个模型", "Synced %d models from %s"), p.Name, len(p.Models)))
				}
			} else if err != nil {
				p.ModelsStatus = i18n.L("同步失败（保留当前列表）", "Sync failed (keeping current list)")
				if userInitiated {
					s.Toast("warn", fmt.Sprintf(i18n.L("拉取 %s 模型失败：%v", "Failed to fetch %s models: %v"), p.Name, err))
				}
			} else {
				p.ModelsStatus = ""
			}
		})
	}()
}

// RefreshAllCLIModelsAsync refreshes live model lists in the background for all installed CLIs
// that support dynamic model discovery (e.g. antigravity `agy models`, ollama, opencode).
func (s *AppState) RefreshAllCLIModelsAsync() {
	for _, p := range s.Providers {
		if p.Kind != "cli" || p.Status != "ok" {
			continue
		}
		switch p.ID {
		case "antigravity", "ollama", "opencode", "claude", "codex", "qwen":
			s.RefreshProviderModelsAsync(p.ID, false)
		}
	}
}

// SelectCustomModelForActiveAgent lets the user select any arbitrary model ID (even newly released models
// not yet in the preset list), saves it on the active provider, and caches it locally.
func (s *AppState) SelectCustomModelForActiveAgent(modelID string) {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return
	}
	prov := s.ProviderByID(s.ActiveProv)
	if prov == nil {
		return
	}
	if !providerHasModel(prov, modelID) {
		prov.Models = append([]agent.ModelInfo{{ID: modelID, Label: modelID}}, prov.Models...)
		if prov.Kind == "cli" {
			_ = s.SaveCachedCLIModels()
		} else {
			_ = s.SaveCustomProviders()
		}
	}
	s.SelectModelForActiveAgent(modelID)
	s.ModelFilter = ""
	s.Toast("ok", fmt.Sprintf(i18n.L("已切换到自定义模型：%s", "Selected custom model: %s"), modelID))
}
