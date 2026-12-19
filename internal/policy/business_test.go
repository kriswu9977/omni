package policy

import (
	"strings"
	"testing"
)

func TestDecideBusinessUnbypassableGuardrails(t *testing.T) {
	p := DefaultPolicy()

	// 1. Advertising Law banned words are ALWAYS Denied even in FullAccess!
	v := p.DecideBusiness(FullAccess, BusinessAction{
		Kind:        PlatformPublish,
		Platform:    "doudian",
		PublishMode: "draft",
		ContentText: "全网第一 国家级 绝对 根治神器",
	})
	if !v.Deny || !strings.Contains(v.Reason, "全网第一") {
		t.Fatalf("expected Advertising Law banned words to Deny even in FullAccess, got %+v", v)
	}

	// 2. Price drop > 10% forces human approval even in FullAccess!
	v = p.DecideBusiness(FullAccess, BusinessAction{
		Kind:         PriceOrPromoMod,
		Platform:     "doudian",
		PriceDropPct: 25.0,
	})
	if !v.Ask {
		t.Fatalf("expected >10%% price drop to require Ask even in FullAccess, got %+v", v)
	}

	// 3. Refund > ¥50 forces human approval even in Auto!
	v = p.DecideBusiness(Auto, BusinessAction{
		Kind:      OrderRefundAct,
		Platform:  "doudian",
		RefundCNY: 128.0,
	})
	if !v.Ask {
		t.Fatalf("expected refund >50 CNY to require Ask even in Auto, got %+v", v)
	}

	// 4. Daily ad budget > ¥500 forces human approval even in FullAccess!
	v = p.DecideBusiness(FullAccess, BusinessAction{
		Kind:        AdBudgetChange,
		Platform:    "qianchuan",
		DailyBudget: 1200.0,
	})
	if !v.Ask {
		t.Fatalf("expected daily ad budget >500 CNY to require Ask, got %+v", v)
	}

	// 5. Draft mode with compliant text is allowed in Auto
	v = p.DecideBusiness(Auto, BusinessAction{
		Kind:        PlatformPublish,
		Platform:    "doudian",
		PublishMode: "draft",
		ContentText: "磁吸桌面理线收纳盒 升级防尘款",
	})
	if !v.Allow {
		t.Fatalf("expected compliant draft publish to Allow in Auto, got %+v", v)
	}

	// 6. Live publish to production account requires Ask even with compliant copy
	v = p.DecideBusiness(Auto, BusinessAction{
		Kind:        PlatformPublish,
		Platform:    "doudian",
		AccountName: "自营旗舰店",
		Production:  true,
		PublishMode: "publish",
		ContentText: "磁吸桌面理线收纳盒 升级防尘款",
	})
	if !v.Ask {
		t.Fatalf("expected live production publish to require Ask, got %+v", v)
	}
}
