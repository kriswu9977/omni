package browser

import (
	"context"
	"testing"
)

func TestDetectTakeoverNeededNeverBypassesCaptchaOrLogin(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		title   string
		snippet string
		want    bool
	}{
		{"normal store dashboard", "https://fxg.jinritemai.com/ffa/morder/order/list", "抖店商家后台", "订单管理", false},
		{"recaptcha gate", "https://example.com/verify", "Security Check", "Please complete reCAPTCHA", true},
		{"turnstile gate", "https://shop.example.com", "Just a moment...", "Cloudflare Turnstile verification", true},
		{"chinese slider captcha", "https://fxg.jinritemai.com/verify", "安全验证", "请拖动滑块完成验证", true},
		{"login wall", "https://passport.jinritemai.com/login", "商家登录", "扫码登录", true},
		{"sms verification", "https://seller.example.com/risk", "风险校验", "请输入短信验证码", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			need, reason := DetectTakeoverNeeded(tc.url, tc.title, tc.snippet)
			if need != tc.want {
				t.Fatalf("DetectTakeoverNeeded(%q,%q,%q) = %v (%q), want %v", tc.url, tc.title, tc.snippet, need, reason, tc.want)
			}
			if tc.want && reason == "" {
				t.Fatalf("expected human-readable takeover reason")
			}
		})
	}
}

func TestDefaultBackendPreflightTakeoverOnLoginURL(t *testing.T) {
	b := &DefaultBackend{}
	res, err := b.Execute(context.Background(), ActionRequest{
		Platform:   "doudian",
		Action:     "open",
		URL:        "https://passport.jinritemai.com/login?captcha=1",
		ProfileDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Execute returned unexpected error: %v", err)
	}
	if !res.TakeoverRequired && res.Engine == "cdp-preflight" {
		t.Fatalf("expected TakeoverRequired=true on login/captcha URL, got %+v", res)
	}
}
