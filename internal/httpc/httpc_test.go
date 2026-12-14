package httpc

import (
	"strings"
	"testing"
)

func TestFiveLevelResolutionAndPrefix(t *testing.T) {
	src := `@orderId = 10293

### 部分退款
POST /orders/{{orderId}}/refund
Authorization: Bearer {{token}}
X-Tenant: {{tenant}}
X-Req: {{$uuid}}

> {% client.global.set("refundId", response.body.refund_id); %}

### 健康检查
GET {{paymentHost}}/healthz
`
	pf := Parse("api/orders.http", src)
	if len(pf.Requests) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(pf.Requests))
	}
	r := Resolver{
		Runtime: map[string]string{},
		File:    pf.FileVars,
		Env: Environment{
			Name: "dev", Prefix: "https://dev-api.acme.internal/order",
			Vars: map[string]VarValue{
				"tenant":      {Value: "acme-dev"},
				"token":       {Value: "super-secret-xyz", Secret: true},
				"paymentHost": {Value: "https://dev-pay.acme.internal"},
			},
		},
		Shared: map[string]VarValue{"tenant": {Value: "acme-default"}},
	}

	// Request 0: starts with '/' -> prefix prepended; dev overrides shared tenant; token masked
	res0 := r.Resolve(pf.Requests[0])
	if len(res0.Missing) != 0 {
		t.Fatalf("unexpected missing vars: %v", res0.Missing)
	}
	if res0.URL != "https://dev-api.acme.internal/order/orders/10293/refund" {
		t.Fatalf("URL=%q", res0.URL)
	}
	if res0.MaskedHeaders[0][1] != "Bearer ••••" {
		t.Fatalf("secret leaked in MaskedHeaders: %v", res0.MaskedHeaders)
	}
	if res0.Headers[1][1] != "acme-dev" {
		t.Fatalf("env did not override shared tenant: %v", res0.Headers[1])
	}

	// Request 1: full URL -> prefix NOT prepended
	res1 := r.Resolve(pf.Requests[1])
	if res1.URL != "https://dev-pay.acme.internal/healthz" || strings.Contains(res1.URL, "dev-api") {
		t.Fatalf("full URL should not get prefix: %q", res1.URL)
	}

	// Response script variable extraction
	vars := ExtractScriptVars(pf.Requests[0].Script, []byte(`{"refund_id":"rf_90821"}`))
	if vars["refundId"] != "rf_90821" {
		t.Fatalf("expected refundId=rf_90821, got %v", vars)
	}

	// Missing variable blocks sending
	pfMiss := Parse("miss.http", "### T\nGET /refunds/{{undefinedVar}}\n")
	resMiss := r.Resolve(pfMiss.Requests[0])
	if len(resMiss.Missing) != 1 || resMiss.Missing[0] != "undefinedVar" {
		t.Fatalf("expected undefinedVar missing, got %v", resMiss.Missing)
	}
}
