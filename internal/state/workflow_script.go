package state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"omni/internal/policy"
	"omni/internal/workflow"
)

// cappedBuffer writes up to maxBytes and cleanly drops overflow while flagging Truncated.
type cappedBuffer struct {
	buf       bytes.Buffer
	maxBytes  int
	Truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.maxBytes <= 0 {
		c.maxBytes = 2 * 1024 * 1024
	}
	remain := c.maxBytes - c.buf.Len()
	if remain <= 0 {
		c.Truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = c.buf.Write(p[:remain])
		c.Truncated = true
		return len(p), nil
	}
	return c.buf.Write(p)
}

func (c *cappedBuffer) String() string {
	s := c.buf.String()
	if c.Truncated {
		s += "\n…[输出超过上限已截断]"
	}
	return s
}

// WorkflowScriptResult captures structured execution output of a Custom Script workflow node.
type WorkflowScriptResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
	JSON     any
	Fields   map[string]any // lifted top-level JSON object fields (when JSON is an object)
	Output   string
	OK       bool
}

// ExecuteWorkflowScript runs a Custom Script node (inline code or workspace script file) with
// 3-channel structured I/O (stdin JSON, OMNI_INPUTS_JSON/OMNI_IN_*/OMNI_INPUTS_FILE, OMNI_OUTPUT_FILE),
// policy gating, cross-platform UTF-8 & HideWindow, bounded stdout/stderr, and process-tree cleanup.
func (s *AppState) ExecuteWorkflowScript(
	ctx context.Context,
	cfg *workflow.ToolConfig,
	workDir string,
	inputs map[string]any,
	scope *workflow.EvalScope,
	curNodeID string,
	timeoutSec int,
	perm policy.Mode,
) (WorkflowScriptResult, error) {
	if cfg == nil {
		return WorkflowScriptResult{ExitCode: 1}, fmt.Errorf("script node missing ToolCfg")
	}
	lang := strings.ToLower(strings.TrimSpace(cfg.ScriptLang))
	if lang == "" {
		lang = "python"
	}
	source := strings.ToLower(strings.TrimSpace(cfg.ScriptSource))
	if source == "" {
		if strings.TrimSpace(cfg.ScriptPath) != "" && strings.TrimSpace(cfg.ScriptCode) == "" {
			source = "file"
		} else {
			source = "inline"
		}
	}

	// Policy execution gate
	pol := s.Policy
	if pol == nil {
		pol = policy.DefaultPolicy()
	}
	if perm == "" {
		perm = policy.Auto
	}
	actionDesc := fmt.Sprintf("workflow script (%s %s)", lang, source)
	if source == "file" {
		actionDesc = fmt.Sprintf("workflow script (%s): %s", lang, cfg.ScriptPath)
	}
	if dec := pol.Decide(perm, policy.Action{Kind: policy.Exec, RawCommand: actionDesc, Path: workDir}); dec.Deny {
		return WorkflowScriptResult{ExitCode: 1, Stderr: dec.Reason}, fmt.Errorf("policy denied script execution: %s", dec.Reason)
	}

	// Prepare temp directory for inputs/outputs and inline script
	tmpDir, err := os.MkdirTemp("", "omni-wf-script-*")
	if err != nil {
		return WorkflowScriptResult{ExitCode: 1}, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Resolve script file path
	var scriptFile string
	if source == "file" {
		p := strings.TrimSpace(workflow.RenderTemplate(cfg.ScriptPath, scope, curNodeID))
		if p == "" {
			return WorkflowScriptResult{ExitCode: 1}, fmt.Errorf("自定义脚本节点缺少脚本文件路径")
		}
		if !filepath.IsAbs(p) && workDir != "" {
			p = filepath.Join(workDir, filepath.FromSlash(p))
		}
		if _, statErr := os.Stat(p); statErr != nil {
			return WorkflowScriptResult{ExitCode: 1}, fmt.Errorf("脚本文件不存在: %s", p)
		}
		scriptFile = p
	} else {
		code := cfg.ScriptCode
		if strings.TrimSpace(code) == "" {
			return WorkflowScriptResult{ExitCode: 1}, fmt.Errorf("自定义脚本节点缺少内联代码")
		}
		ext := scriptFileExt(lang)
		scriptFile = filepath.Join(tmpDir, "script"+ext)
		content := code
		if lang == "powershell" {
			// Ensure UTF-8 I/O on Windows PowerShell 5.1
			content = "[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new()\n" + content
		}
		if err := os.WriteFile(scriptFile, []byte(content), 0o700); err != nil {
			return WorkflowScriptResult{ExitCode: 1}, err
		}
	}

	// Prepare structured input payload
	if inputs == nil {
		inputs = map[string]any{}
	}
	inBytes, err := json.Marshal(inputs)
	if err != nil {
		inBytes = []byte("{}")
	}
	inFile := filepath.Join(tmpDir, "inputs.json")
	outFile := filepath.Join(tmpDir, "output.json")
	if err := os.WriteFile(inFile, inBytes, 0o600); err != nil {
		return WorkflowScriptResult{ExitCode: 1}, err
	}

	// Resolve interpreter + command args
	interp, baseArgs, err := resolveScriptInterpreter(lang, strings.TrimSpace(cfg.Interpreter), scriptFile)
	if err != nil {
		return WorkflowScriptResult{ExitCode: 1}, err
	}
	extraArgsStr := strings.TrimSpace(workflow.RenderTemplate(cfg.ScriptArgs, scope, curNodeID))
	cmdArgs := append([]string(nil), baseArgs...)
	if extraArgsStr != "" {
		cmdArgs = append(cmdArgs, splitScriptArgs(extraArgsStr)...)
	}

	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, interp, cmdArgs...)
	configureProcessGroup(cmd)
	if workDir != "" {
		if fi, serr := os.Stat(workDir); serr == nil && fi.IsDir() {
			cmd.Dir = workDir
		}
	}
	cmd.Stdin = bytes.NewReader(inBytes)

	env := append([]string(nil), os.Environ()...)
	env = append(env,
		"PYTHONIOENCODING=utf-8",
		"PYTHONUTF8=1",
		"OMNI_INPUTS_JSON="+string(inBytes),
		"OMNI_INPUTS_FILE="+inFile,
		"OMNI_OUTPUT_FILE="+outFile,
	)
	for k, v := range inputs {
		envKey := "OMNI_IN_" + sanitizeEnvName(k)
		env = append(env, envKey+"="+formatAnyPlain(v))
	}
	for k, v := range cfg.ScriptEnv {
		k = strings.TrimSpace(k)
		if k != "" {
			env = append(env, k+"="+workflow.RenderTemplate(v, scope, curNodeID))
		}
	}
	cmd.Env = env

	stdoutBuf := &cappedBuffer{maxBytes: 2 * 1024 * 1024}
	stderrBuf := &cappedBuffer{maxBytes: 2 * 1024 * 1024}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		return WorkflowScriptResult{ExitCode: 1, Stderr: err.Error()}, fmt.Errorf("启动脚本解释器 %q 失败: %w", interp, err)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-runCtx.Done():
		if cmd.Process != nil {
			terminateProcessTree(cmd.Process.Pid)
		}
		waitErr = <-waitCh
		if runCtx.Err() != nil {
			waitErr = runCtx.Err()
		}
	}

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}

	stdoutStr := strings.TrimSpace(stdoutBuf.String())
	stderrStr := strings.TrimSpace(stderrBuf.String())

	res := WorkflowScriptResult{
		ExitCode: exitCode,
		Stdout:   stdoutStr,
		Stderr:   stderrStr,
		OK:       waitErr == nil && exitCode == 0,
	}

	// Parse structured JSON: prefer OMNI_OUTPUT_FILE, then stdout fallback
	if rawOut, rerr := os.ReadFile(outFile); rerr == nil && len(bytes.TrimSpace(rawOut)) > 0 {
		var parsed any
		if err := json.Unmarshal(bytes.TrimSpace(rawOut), &parsed); err == nil {
			res.JSON = parsed
			if m, ok := parsed.(map[string]any); ok {
				res.Fields = m
			}
		}
	}
	if res.JSON == nil && stdoutStr != "" {
		var parsed any
		if err := json.Unmarshal([]byte(stdoutStr), &parsed); err == nil {
			res.JSON = parsed
			if m, ok := parsed.(map[string]any); ok {
				res.Fields = m
			}
		} else if obj, ok := workflow.ExtractJSONObject(stdoutStr); ok {
			res.JSON = obj
			res.Fields = obj
		}
	}

	if res.JSON != nil {
		if b, err := json.Marshal(res.JSON); err == nil {
			res.Output = string(b)
		}
	}
	if res.Output == "" {
		if stdoutStr != "" {
			res.Output = stdoutStr
		} else if stderrStr != "" {
			res.Output = stderrStr
		} else if res.OK {
			res.Output = "(exit 0)"
		}
	}

	if waitErr != nil {
		if errors.Is(waitErr, context.DeadlineExceeded) {
			return res, fmt.Errorf("脚本执行超时 (%ds)", timeoutSec)
		}
		if stderrStr != "" {
			return res, fmt.Errorf("脚本退出码 %d: %s", exitCode, firstLineSummary(stderrStr, 180))
		}
		return res, fmt.Errorf("脚本退出码 %d: %v", exitCode, waitErr)
	}
	return res, nil
}

func scriptFileExt(lang string) string {
	switch lang {
	case "python", "py":
		return ".py"
	case "javascript", "js", "node":
		return ".mjs"
	case "powershell", "ps1":
		return ".ps1"
	default:
		if runtime.GOOS == "windows" {
			return ".cmd"
		}
		return ".sh"
	}
}

func resolveScriptInterpreter(lang, customInterp, scriptFile string) (string, []string, error) {
	if customInterp != "" {
		return customInterp, []string{scriptFile}, nil
	}
	look := func(names ...string) string {
		if _, full := findCLIBinary(names, cliSearchDirs()); full != "" {
			return full
		}
		for _, name := range names {
			if p, err := exec.LookPath(name); err == nil && p != "" {
				return p
			}
		}
		return ""
	}
	switch lang {
	case "python", "py":
		if bin := look("python3", "python"); bin != "" {
			return bin, []string{scriptFile}, nil
		}
		return "", nil, fmt.Errorf("未找到 Python 解释器 (python3/python)")
	case "javascript", "js", "node":
		if bin := look("node", "bun"); bin != "" {
			return bin, []string{scriptFile}, nil
		}
		return "", nil, fmt.Errorf("未找到 JavaScript 运行时 (node/bun)")
	case "powershell", "ps1":
		if bin := look("pwsh", "powershell.exe", "powershell"); bin != "" {
			return bin, []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptFile}, nil
		}
		return "", nil, fmt.Errorf("未找到 PowerShell 解释器 (pwsh/powershell)")
	default: // shell
		if runtime.GOOS == "windows" {
			if bin := look("bash", "sh"); bin != "" {
				return bin, []string{scriptFile}, nil
			}
			return "cmd.exe", []string{"/C", scriptFile}, nil
		}
		if bin := look("zsh", "bash", "sh"); bin != "" {
			return bin, []string{scriptFile}, nil
		}
		return "/bin/sh", []string{scriptFile}, nil
	}
}

func sanitizeEnvName(k string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(k)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	if sb.Len() == 0 {
		return "VAR"
	}
	return sb.String()
}

func formatAnyPlain(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

func splitScriptArgs(raw string) []string {
	var out []string
	var cur strings.Builder
	inS, inD, has := false, false, false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case inS:
			if ch == '\'' {
				inS = false
			} else {
				cur.WriteByte(ch)
			}
		case inD:
			if ch == '"' {
				inD = false
			} else {
				cur.WriteByte(ch)
			}
		default:
			switch ch {
			case ' ', '\t':
				if has {
					out = append(out, cur.String())
					cur.Reset()
					has = false
				}
			case '\'':
				inS, has = true, true
			case '"':
				inD, has = true, true
			default:
				cur.WriteByte(ch)
				has = true
			}
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}
