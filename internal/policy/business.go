package policy

import (
	"fmt"
	"strings"
)

// BusinessGuardrails defines unbypassable e-commerce and multi-platform publishing safety limits.
// Even in Auto or FullAccess modes, crossing these thresholds forces interactive human approval.
type BusinessGuardrails struct {
	MaxAutoPriceDropPct   float64  `json:"maxAutoPriceDropPct"`   // default 10%: >10% price cut requires approval
	MaxAutoRefundCNY      float64  `json:"maxAutoRefundCny"`      // default 50 CNY: >50 CNY refund requires approval
	MaxDailyAdBudgetCNY   float64  `json:"maxDailyAdBudgetCny"`   // default 500 CNY: >500 CNY daily budget requires approval
	RequireHumanOnPublish bool     `json:"requireHumanOnPublish"` // require approval before publishing to production store/account
	BannedAdWords         []string `json:"bannedAdWords"`         // Advertising Law superlatives & prohibited claims
}

// DefaultBusinessGuardrails returns conservative, safe e-commerce and content publishing defaults.
func DefaultBusinessGuardrails() BusinessGuardrails {
	return BusinessGuardrails{
		MaxAutoPriceDropPct:   10.0,
		MaxAutoRefundCNY:      50.0,
		MaxDailyAdBudgetCNY:   500.0,
		RequireHumanOnPublish: true,
		BannedAdWords: []string{
			"国家级", "世界级", "最高级", "最佳", "第一品牌", "全网第一", "销量第一",
			"绝对", "根治", "包治百病", "永久有效", "100%有效", "史无前例", "绝无仅有",
			"顶级", "极品", "万能", "特效", "零风险", "稳赚不赔",
		},
	}
}

// BusinessAction describes a high-impact e-commerce or multi-platform publishing action
// evaluated against BusinessGuardrails.
type BusinessAction struct {
	Kind          ActionKind // PlatformPublish | PriceOrPromoMod | AdBudgetChange | OrderRefundAct | CustomerReply
	Platform      string
	AccountName   string
	Production    bool
	PublishMode   string  // "draft" | "publish" | "schedule"
	PriceDropPct  float64 // percentage drop (e.g. 15.0 for 15% discount)
	RefundCNY     float64 // refund amount in CNY
	DailyBudget   float64 // new daily ad budget in CNY
	ContentText   string  // listing title / copy / reply text to check against banned ad words
}

// CheckBannedAdWords scans text against default + custom prohibited advertising terms.
func CheckBannedAdWords(text string, extra []string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	words := extra
	if len(words) == 0 {
		words = DefaultBusinessGuardrails().BannedAdWords
	}
	lower := strings.ToLower(text)
	var hits []string
	seen := map[string]bool{}
	for _, w := range words {
		w = strings.TrimSpace(w)
		if w == "" || seen[w] {
			continue
		}
		if strings.Contains(lower, strings.ToLower(w)) {
			seen[w] = true
			hits = append(hits, w)
		}
	}
	return hits
}

// DecideBusiness enforces unbypassable business risk guardrails across all permission modes.
func (p *Policy) DecideBusiness(mode Mode, ba BusinessAction) Verdict {
	g := DefaultBusinessGuardrails()
	if p != nil && p.Business != nil {
		g = *p.Business
	}
	if mode == ReadOnly {
		return DenyVerdict("只读模式下禁止执行平台发布、调价、投放或客服写操作")
	}

	// 1. Advertising Law & prohibited claims compliance check (always blocks auto-publish!)
	if hits := CheckBannedAdWords(ba.ContentText, g.BannedAdWords); len(hits) > 0 {
		return DenyVerdict(fmt.Sprintf("命中广告法/平台违禁词（%s），请修改文案后再发布", strings.Join(hits, "、")))
	}

	// 2. Unbypassable financial thresholds (even under Auto / FullAccess)
	switch ba.Kind {
	case PriceOrPromoMod:
		if ba.PriceDropPct > g.MaxAutoPriceDropPct {
			return AskVerdict(fmt.Sprintf("价格下调 %.1f%% 超过自动红线 (%.1f%%)，必须人工审批", ba.PriceDropPct, g.MaxAutoPriceDropPct))
		}
	case OrderRefundAct:
		if ba.RefundCNY > g.MaxAutoRefundCNY {
			return AskVerdict(fmt.Sprintf("退款金额 ¥%.2f 超过自动红线 (¥%.2f)，必须人工审批", ba.RefundCNY, g.MaxAutoRefundCNY))
		}
	case AdBudgetChange:
		if ba.DailyBudget > g.MaxDailyAdBudgetCNY {
			return AskVerdict(fmt.Sprintf("广告日预算 ¥%.2f 超过自动上限 (¥%.2f)，必须人工审批", ba.DailyBudget, g.MaxDailyAdBudgetCNY))
		}
	case PlatformPublish:
		if strings.EqualFold(ba.PublishMode, "publish") && (ba.Production || g.RequireHumanOnPublish) {
			return AskVerdict(fmt.Sprintf("向正式账号「%s」直接发布内容/商品需人工确认（建议先投递草稿箱）", ba.AccountName))
		}
	}

	if ba.Production && mode == AskMode {
		return AskVerdict("生产账号写操作需要人工审批")
	}
	return AllowVerdict()
}
