package i18n

import "sync/atomic"

var currentLocale atomic.Value

func init() {
	currentLocale.Store("zh-CN")
}

// Set updates the active UI locale ("zh-CN" or "en").
func Set(loc string) {
	if loc == "en" || loc == "English" || loc == "en-US" {
		currentLocale.Store("en")
		return
	}
	currentLocale.Store("zh-CN")
}

// Current returns "zh-CN" or "en".
func Current() string {
	if v, ok := currentLocale.Load().(string); ok && v != "" {
		return v
	}
	return "zh-CN"
}

// IsEN reports whether the active UI locale is English.
func IsEN() bool {
	return Current() == "en"
}

// Toggle switches between "zh-CN" and "en" and returns the new locale.
func Toggle() string {
	if IsEN() {
		Set("zh-CN")
		return "zh-CN"
	}
	Set("en")
	return "en"
}

// L returns zh when locale is Chinese, or en when locale is English.
func L(zh, en string) string {
	if IsEN() {
		return en
	}
	return zh
}
