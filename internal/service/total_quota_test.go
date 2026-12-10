package service

import (
	"context"
	"testing"
	"time"

	"github.com/wenwu/saas-platform/fulfillment-service/internal/client"
	"github.com/wenwu/saas-platform/fulfillment-service/internal/models"
)

// 住宅 300G / 6 个月总量套餐(2026-12-10,payment-service docs/DESIGN_2026-11-19_CREDIT_PACKAGE_RESIDENTIAL_300G_6M.md §3.4)。

func totalGiftCard(user, subID string) *models.ProvisionRequest {
	return &models.ProvisionRequest{
		AppSource: "otun", BusinessType: "subscription", Channel: "gift_card", SubscriptionID: subID,
		UserID: user, UserEmail: user + "@example.test", PlanTier: "residential", PurchaseType: "one_time",
		ExpireMonths: 6, ExpireDays: 180, TrafficLimit: 300 * mixGB, QuotaMode: models.QuotaModeTotal,
	}
}

func postNoMonthlyReset(body map[string]interface{}) bool {
	v, _ := body["no_monthly_reset"].(bool)
	return v
}

// 叠加公式:总量套餐只加总量本身,不乘月数。
func TestResolvePaidStacking_TotalQuota(t *testing.T) {
	const gb = int64(1073741824)
	day := 24 * time.Hour
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ts := func(t time.Time) string { return t.Format(time.RFC3339) }

	// 基准:6 个月 × 每月 100G,刚开始(还剩 5 个窗口没清零)→ 100 + 5×100 + 300(总量)
	start := now.Add(-time.Hour)
	live := &client.VPNUserInfo{ExpireAt: ts(addCalendarMonths(start, 6)), TrafficResetAt: ts(start), TrafficLimit: 100 * gb}
	end, limit, stacked := resolvePaidStacking(nil, live, now, expireSpan{Months: 6, TotalQuota: true}, 300*gb)
	if !stacked || limit != 900*gb {
		t.Fatalf("月套餐基准 + 总量:limit=%dG stacked=%v, want 900G", limit/gb, stacked)
	}
	if want := addCalendarMonths(addCalendarMonths(start, 6), 6); !end.Equal(want) {
		t.Fatalf("到期 = %s, want %s", end, want)
	}

	// 基准本身是总量态(reset_at = expire)→ n=0:300 + 300
	exp := now.Add(100 * day)
	live = &client.VPNUserInfo{ExpireAt: ts(exp), TrafficResetAt: ts(exp), TrafficLimit: 300 * gb}
	if _, limit, _ := resolvePaidStacking(nil, live, now, expireSpan{Months: 6, TotalQuota: true}, 300*gb); limit != 600*gb {
		t.Fatalf("总量基准 + 总量:limit=%dG, want 600G", limit/gb)
	}

	// 回归:按月口径仍乘月数
	if _, limit, _ := resolvePaidStacking(nil, live, now, expireSpan{Months: 6}, 100*gb); limit != 900*gb {
		t.Fatalf("总量基准 + 6 个月按月:limit=%dG, want 300+600", limit/gb)
	}
}

// 首购:300G、6 个自然月、下发 no_monthly_reset。
func TestTotalQuota_FirstPurchase(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	user := "u-total-1"
	before := time.Now()
	if _, err := svc.ProvisionVPNUser(context.Background(), totalGiftCard(user, "sub-gc-1")); err != nil {
		t.Fatalf("provision: %v", err)
	}
	body := lastPost(t, stub)
	if got := postLimit(t, body); got != 300*mixGB {
		t.Fatalf("limit = %dG, want 300G", got/mixGB)
	}
	if !postNoMonthlyReset(body) || postPreserve(body) {
		t.Fatalf("首购应 no_monthly_reset=true、preserve=false: %v", body)
	}
	exp := postExpire(t, body)
	if lo, hi := addCalendarMonths(before, 6).Add(-time.Minute), addCalendarMonths(time.Now(), 6).Add(time.Minute); exp.Before(lo) || exp.After(hi) {
		t.Fatalf("到期 %s 不在 6 个自然月附近", exp)
	}
	if row := currentRow(store, user); row == nil || row.TrafficLimit != 300*mixGB || row.Channel != "gift_card" {
		t.Fatalf("投影行: %+v", row)
	}
}

// 已有付费住宅(stripe 每月 100G)未到期时领总量卡:叠加,只加 300G,保留已用,下发 no_monthly_reset。
func TestTotalQuota_StacksOnPaidLine(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	user := "u-total-2"
	if _, err := svc.ProvisionVPNUser(ctx, mixStripe(user, "sub-stripe-1")); err != nil {
		t.Fatalf("stripe: %v", err)
	}
	base := lastPost(t, stub)
	if postNoMonthlyReset(base) {
		t.Fatal("普通月套餐不应带 no_monthly_reset")
	}
	baseExpire := postExpire(t, base)

	if _, err := svc.ProvisionVPNUser(ctx, totalGiftCard(user, "sub-gc-2")); err != nil {
		t.Fatalf("gift card: %v", err)
	}
	body := lastPost(t, stub)
	if got := postLimit(t, body); got != 400*mixGB {
		t.Fatalf("叠加 limit = %dG, want 100+300", got/mixGB)
	}
	if !postPreserve(body) || !postNoMonthlyReset(body) {
		t.Fatalf("叠加应 preserve=true、no_monthly_reset=true: %v", body)
	}
	if want := addCalendarMonths(baseExpire, 6); !postExpire(t, body).Equal(want) {
		t.Fatalf("叠加到期 = %s, want %s", postExpire(t, body), want)
	}
	if row := currentRow(store, user); row == nil || row.TrafficLimit != 400*mixGB {
		t.Fatalf("投影行: %+v", row)
	}
}

// 总量口径只支持住宅:标准线路直接拒绝,不静默按月开。
func TestTotalQuota_RejectsNonResidential(t *testing.T) {
	svc, stub, _, done := newLegacyReassignStack(t)
	defer done()
	req := totalGiftCard("u-total-3", "sub-gc-3")
	req.PlanTier = "basic"
	if _, err := svc.ProvisionVPNUser(context.Background(), req); err == nil {
		t.Fatal("basic + quota_mode=total 应被拒绝")
	}
	if postCount(stub) != 0 {
		t.Fatal("被拒绝的请求不应写 otun")
	}
}
