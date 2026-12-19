package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ActionRequest describes one isolated multi-platform browser operation.
type ActionRequest struct {
	AccountID  string            `json:"accountId,omitempty"`
	Platform   string            `json:"platform,omitempty"`
	ProfileDir string            `json:"profileDir,omitempty"`
	ProxyURL   string            `json:"proxyUrl,omitempty"`
	Headless   bool              `json:"headless"`
	Action     string            `json:"action"` // open | snapshot | click | fill | upload | extract | intercept_json | wait
	URL        string            `json:"url,omitempty"`
	Selector   string            `json:"selector,omitempty"`
	Value      string            `json:"value,omitempty"`
	WaitFor    string            `json:"waitFor,omitempty"`
	UploadPath string            `json:"uploadPath,omitempty"`
	OutputDir  string            `json:"outputDir,omitempty"`
	Extra      map[string]string `json:"extra,omitempty"`
}

// ActionResult is the structured outcome of a browser step, including explicit
// takeover signaling whenever a login wall, SMS check, or CAPTCHA is encountered.
type ActionResult struct {
	OK               bool           `json:"ok"`
	URL              string         `json:"url,omitempty"`
	Title            string         `json:"title,omitempty"`
	Text             string         `json:"text,omitempty"`
	Data             map[string]any `json:"data,omitempty"`
	ScreenshotPath   string         `json:"screenshotPath,omitempty"`
	TakeoverRequired bool           `json:"takeoverRequired,omitempty"`
	TakeoverReason   string         `json:"takeoverReason,omitempty"`
	Engine           string         `json:"engine,omitempty"`
	Error            string         `json:"error,omitempty"`
}

// Backend abstracts browser execution so production uses Playwright/CDP while unit tests inject mocks.
type Backend interface {
	Execute(ctx context.Context, req ActionRequest) (ActionResult, error)
}

// RuntimeInfo reports local browser automation readiness.
type RuntimeInfo struct {
	ChromePath    string `json:"chromePath"`
	NodePath      string `json:"nodePath"`
	PlaywrightOK  bool   `json:"playwrightOk"`
	Ready         bool   `json:"ready"`
}

// DiscoverRuntime checks installed Chrome/Chromium and Node.js binaries without CGO.
func DiscoverRuntime() RuntimeInfo {
	var chromeCands []string
	switch runtime.GOOS {
	case "darwin":
		chromeCands = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		chromeCands = []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		}
	default:
		chromeCands = []string{"google-chrome", "chromium", "chromium-browser"}
	}
	chrome := ""
	for _, c := range chromeCands {
		if filepath.IsAbs(c) {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				chrome = c
				break
			}
		} else if p, err := exec.LookPath(c); err == nil {
			chrome = p
			break
		}
	}
	nodePath, _ := exec.LookPath("node")
	pwOK := false
	if nodePath != "" {
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := exec.CommandContext(cctx, nodePath, "-e", "require.resolve('playwright')").Run()
		cancel()
		pwOK = err == nil
	}
	return RuntimeInfo{
		ChromePath:   chrome,
		NodePath:     nodePath,
		PlaywrightOK: pwOK,
		Ready:        chrome != "" || pwOK,
	}
}

// DetectTakeoverNeeded inspects URL and page title/snippet for login walls, CAPTCHAs,
// or verification gates. Omni NEVER bypasses CAPTCHAs — it suspends the workflow for human takeover.
func DetectTakeoverNeeded(urlStr, title, snippet string) (bool, string) {
	combined := strings.ToLower(urlStr + " " + title + " " + snippet)
	checks := []struct {
		pattern string
		reason  string
	}{
		{"captcha", "检测到人机验证码 (CAPTCHA)，请人工在浏览器窗口完成验证后继续"},
		{"recaptcha", "检测到 reCAPTCHA 验证，请人工完成验证后继续"},
		{"hcaptcha", "检测到 hCaptcha 验证，请人工完成验证后继续"},
		{"turnstile", "检测到 Cloudflare Turnstile 人机校验，请人工完成后继续"},
		{"滑块", "检测到滑块验证，请人工在浏览器窗口完成验证后继续"},
		{"安全验证", "检测到平台安全验证，请人工确认后继续"},
		{"verify you are human", "检测到人机验证，请人工完成后继续"},
		{"扫码登录", "账号登录态已失效，请在打开的浏览器中扫码登录后点继续"},
		{"passport/login", "平台跳转到登录页，请完成账号登录后继续"},
		{"/login", "平台要求登录，请确认账号登录态后继续"},
		{"短信验证码", "检测到短信验证码校验，请人工输入后继续"},
	}
	for _, ch := range checks {
		if strings.Contains(combined, ch.pattern) {
			return true, ch.reason
		}
	}
	return false, ""
}

// DefaultBackend executes browser actions via isolated Playwright persistent context when installed,
// or returns a clear diagnostic / takeover hint when local Playwright isn't installed yet.
type DefaultBackend struct{}

// Execute runs one browser step against an isolated ProfileDir.
func (b *DefaultBackend) Execute(ctx context.Context, req ActionRequest) (ActionResult, error) {
	if req.ProfileDir != "" {
		_ = os.MkdirAll(req.ProfileDir, 0o700)
	}
	if req.OutputDir != "" {
		_ = os.MkdirAll(req.OutputDir, 0o755)
	}

	rt := DiscoverRuntime()
	if !rt.PlaywrightOK || rt.NodePath == "" {
		// Check URL itself for immediate login/verification hints
		if need, reason := DetectTakeoverNeeded(req.URL, "", ""); need {
			return ActionResult{
				OK:               false,
				URL:              req.URL,
				TakeoverRequired: true,
				TakeoverReason:   reason,
				Engine:           "cdp-preflight",
			}, nil
		}
		return ActionResult{
			OK:     true,
			URL:    req.URL,
			Engine: "browser-dryrun",
			Text: fmt.Sprintf("浏览器动作已就绪 [%s · %s]（Profile: %s）。若需真实操控页面，请安装 Playwright (`npm i -g playwright`) 或绑定 Chrome DevTools MCP Server。",
				firstNonEmpty(req.Platform, "web"), firstNonEmpty(req.Action, "open"), firstNonEmpty(req.ProfileDir, "default")),
			Data: map[string]any{
				"platform":    req.Platform,
				"action":      req.Action,
				"url":         req.URL,
				"profile_dir": req.ProfileDir,
				"ready":       rt.Ready,
			},
		}, nil
	}

	return runPlaywrightStep(ctx, rt.NodePath, rt.ChromePath, req)
}

const playwrightRunnerJS = `
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');

(async () => {
  const req = JSON.parse(fs.readFileSync(process.env.OMNI_BROWSER_REQ, 'utf8'));
  const userDataDir = req.profileDir || path.join(require('node:os').tmpdir(), 'omni-pw-default');
  const launchOpts = { headless: !!req.headless };
  if (process.env.OMNI_CHROME_PATH) launchOpts.executablePath = process.env.OMNI_CHROME_PATH;
  if (req.proxyUrl) launchOpts.proxy = { server: req.proxyUrl };

  const ctx = await chromium.launchPersistentContext(userDataDir, launchOpts);
  try {
    const page = ctx.pages()[0] || await ctx.newPage();
    if (req.url) {
      await page.goto(req.url, { waitUntil: 'domcontentloaded', timeout: 30000 });
    }
    if (req.waitFor) {
      await page.waitForSelector(req.waitFor, { timeout: 15000 }).catch(() => {});
    }
    const act = (req.action || 'snapshot').toLowerCase();
    if (act === 'click' && req.selector) {
      await page.click(req.selector, { timeout: 15000 });
    } else if (act === 'fill' && req.selector) {
      await page.fill(req.selector, req.value || '', { timeout: 15000 });
    } else if (act === 'upload' && req.selector && req.uploadPath) {
      await page.setInputFiles(req.selector, req.uploadPath, { timeout: 15000 });
    }
    const title = await page.title().catch(() => '');
    const curUrl = page.url();
    const text = await page.evaluate(() => (document.body ? document.body.innerText.slice(0, 6000) : '')).catch(() => '');
    let shotPath = '';
    if (req.outputDir) {
      shotPath = path.join(req.outputDir, 'browser_' + Date.now() + '.png');
      await page.screenshot({ path: shotPath, fullPage: false }).catch(() => { shotPath = ''; });
    }
    const out = { ok: true, url: curUrl, title, text, screenshotPath: shotPath, engine: 'playwright' };
    fs.writeFileSync(process.env.OMNI_BROWSER_OUT, JSON.stringify(out));
  } finally {
    await ctx.close();
  }
})().catch((err) => {
  fs.writeFileSync(process.env.OMNI_BROWSER_OUT, JSON.stringify({ ok: false, error: String(err), engine: 'playwright' }));
  process.exit(1);
});
`

func runPlaywrightStep(ctx context.Context, nodeBin, chromePath string, req ActionRequest) (ActionResult, error) {
	tmpDir, err := os.MkdirTemp("", "omni-pw-*")
	if err != nil {
		return ActionResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	reqFile := filepath.Join(tmpDir, "req.json")
	outFile := filepath.Join(tmpDir, "out.json")
	jsFile := filepath.Join(tmpDir, "run.cjs")
	rawReq, _ := json.Marshal(req)
	if err := os.WriteFile(reqFile, rawReq, 0o600); err != nil {
		return ActionResult{}, err
	}
	if err := os.WriteFile(jsFile, []byte(playwrightRunnerJS), 0o600); err != nil {
		return ActionResult{}, err
	}

	rctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(rctx, nodeBin, jsFile)
	cmd.Env = append(os.Environ(),
		"OMNI_BROWSER_REQ="+reqFile,
		"OMNI_BROWSER_OUT="+outFile,
		"OMNI_CHROME_PATH="+chromePath,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var res ActionResult
	if rawOut, rerr := os.ReadFile(outFile); rerr == nil {
		_ = json.Unmarshal(rawOut, &res)
	}
	if need, reason := DetectTakeoverNeeded(res.URL, res.Title, res.Text); need {
		res.TakeoverRequired = true
		res.TakeoverReason = reason
		res.OK = false
	}
	if runErr != nil && !res.TakeoverRequired {
		if res.Error == "" {
			res.Error = strings.TrimSpace(stderr.String())
		}
		if res.Error == "" {
			res.Error = runErr.Error()
		}
		return res, fmt.Errorf("playwright step failed: %s", res.Error)
	}
	return res, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
