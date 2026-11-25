package service

import (
	"context"
	"testing"
	"time"

	"github.com/wenwu/saas-platform/fulfillment-service/internal/models"
)

// 订阅 + 订购混合线路(2026-11-25,设计 document/DESIGN_2026-11-25_MIXED_SOURCE_STACKING.md)的回归用例。
// 锁定生产 1ca477cc 案:Apple 100G 订阅期内官网买 100G 叠加成 214G,3 天后 Apple 重新订阅走"新开一期",
// 上限被重设为 107G,官网那份被覆盖。

const mixGB = int64(1024 * 1024 * 1024)

func mixApple(user string, start, end time.Time) *models.ProvisionRequest {
	return &models.ProvisionRequest{
		AppSource: "otun", BusinessType: "subscription", Channel: "apple", SubscriptionID: "sub-apple",
		UserID: user, UserEmail: user + "@example.test", PlanTier: "residential", PurchaseType: "subscription",
		ChannelSubID: "apple-orig", PeriodStart: &start, PeriodEnd: &end, ExpireDays: 30,
		Environment: "Production", TrafficLimit: 100 * mixGB,
	}
}

func mixStripe(user, subID string) *models.ProvisionRequest {
	return &models.ProvisionRequest{
		AppSource: "otun", BusinessType: "subscription", Channel: "stripe", SubscriptionID: subID,
		UserID: user, UserEmail: user + "@example.test", PlanTier: "residential", PurchaseType: "one_time",
		ExpireMonths: 1, ExpireDays: 30, TrafficLimit: 100 * mixGB,
	}
}

// lastPost 取最近一次写 otun 住宅账号(POST /api/users)的请求体。
func lastPost(t *testing.T, st *otunStub) map[string]interface{} {
	t.Helper()
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.posts) == 0 {
		t.Fatal("no otun upsert recorded")
	}
	return st.posts[len(st.posts)-1]
}

func postCount(st *otunStub) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.posts)
}

func postLimit(t *testing.T, body map[string]interface{}) int64 {
	t.Helper()
	v, ok := body["traffic_limit"].(float64)
	if !ok {
		t.Fatalf("traffic_limit missing in %v", body)
	}
	return int64(v)
}

func postExpire(t *testing.T, body map[string]interface{}) time.Time {
	t.Helper()
	s, _ := body["expire_at"].(string)
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("bad expire_at %q: %v", s, err)
	}
	return v
}

func postPreserve(body map[string]interface{}) bool {
	p, _ := body["preserve_traffic_used"].(bool)
	return p
}

func currentRow(store *fakeVPNStore, user string) *models.VPNProvision {
	for i := len(store.rows) - 1; i >= 0; i-- {
		if r := store.rows[i]; r.UserID == user && r.IsCurrent {
			return r
		}
	}
	return nil
}

// 纯订阅续费:行为不变(新开一期、不保留已用),sources 只有 apple,platform_period_end 跟着走。
func TestMixed_PureSubscriptionRenewalUnchanged(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	p1 := now.Add(20 * 24 * time.Hour)

	if _, err := svc.ProvisionVPNUser(ctx, mixApple("u-pure", now.Add(-10*24*time.Hour), p1)); err != nil {
		t.Fatalf("apple initial: %v", err)
	}
	row := currentRow(store, "u-pure")
	if row.Sources != "apple" || row.PlatformPeriodEnd == nil || !row.PlatformPeriodEnd.Equal(p1) {
		t.Fatalf("initial row sources=%q ppe=%v, want apple/%s", row.Sources, row.PlatformPeriodEnd, p1)
	}

	p2 := p1.Add(30 * 24 * time.Hour)
	if _, err := svc.ProvisionVPNUser(ctx, mixApple("u-pure", p1, p2)); err != nil {
		t.Fatalf("apple renewal: %v", err)
	}
	body := lastPost(t, stub)
	if postPreserve(body) || postLimit(t, body) != 100*mixGB || !postExpire(t, body).Equal(p2) {
		t.Fatalf("pure renewal must be a fresh period (limit 100G, expire=period_end, no preserve), got %v", body)
	}
	row = currentRow(store, "u-pure")
	if row.Sources != "apple" || !row.PlatformPeriodEnd.Equal(p2) {
		t.Fatalf("after renewal sources=%q ppe=%v", row.Sources, row.PlatformPeriodEnd)
	}
}

// 1ca477cc 顺序:Apple 首购 → 官网叠加 → Apple 续费。续费必须叠加,不能把官网那份覆盖掉;
// 同一期重放不能再叠一次;真正的下一期(早于线路到期)不能被当成重放。
func TestMixed_SubscriptionThenPurchaseThenRenewal_1ca477cc(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	const user = "u-1ca4"
	now := time.Now().UTC().Truncate(time.Second)
	p1 := now.Add(1 * time.Hour) // Apple 本期快到期时去官网买(生产:到期前 33 分钟)

	r1, err := svc.ProvisionVPNUser(ctx, mixApple(user, now.Add(-30*24*time.Hour), p1))
	if err != nil {
		t.Fatalf("apple initial: %v", err)
	}
	stub.setUsed(r1.VPNUserID, 100*mixGB)

	// 官网叠加:现有逻辑,上限 200G、到期 + 1 个自然月、保留已用
	if _, err := svc.ProvisionVPNUser(ctx, mixStripe(user, "sub-stripe")); err != nil {
		t.Fatalf("stripe purchase: %v", err)
	}
	body := lastPost(t, stub)
	stackedExpire := postExpire(t, body)
	if !postPreserve(body) || postLimit(t, body) != 200*mixGB {
		t.Fatalf("stripe on top of apple must stack to 200G with used preserved, got %v", body)
	}
	row := currentRow(store, user)
	if row.Channel != "stripe" || row.Sources != "apple,stripe" {
		t.Fatalf("after purchase: channel=%q sources=%q, want stripe / apple,stripe", row.Channel, row.Sources)
	}
	if row.PlatformPeriodEnd == nil || !row.PlatformPeriodEnd.Equal(p1) {
		t.Fatalf("purchase stacking must carry platform_period_end %s, got %v", p1, row.PlatformPeriodEnd)
	}
	stub.setUsed(r1.VPNUserID, 190*mixGB)

	// Apple 下一期(平台到期早于叠加后的到期):必须叠加,不能新开一期
	p2 := p1.Add(30 * 24 * time.Hour)
	if !p2.Before(stackedExpire.Add(24 * time.Hour)) {
		t.Fatalf("test setup: p2 %s should not be later than stacked expiry %s", p2, stackedExpire)
	}
	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, p1, p2)); err != nil {
		t.Fatalf("apple renewal on mixed line: %v", err)
	}
	body = lastPost(t, stub)
	if !postPreserve(body) {
		t.Fatalf("renewal on mixed line must preserve used (otherwise 190G used vs 100G limit = stopped), got %v", body)
	}
	if got := postLimit(t, body); got != 300*mixGB {
		t.Fatalf("renewal on mixed line must add the monthly quota: want 300G, got %dG", got/mixGB)
	}
	renewedExpire := postExpire(t, body)
	if want := addCalendarMonths(stackedExpire, 1); !renewedExpire.Equal(want) {
		t.Fatalf("renewal on mixed line must extend expiry by one month from %s: want %s got %s", stackedExpire, want, renewedExpire)
	}
	row = currentRow(store, user)
	if row.Channel != "apple" || row.Sources != "apple,stripe" || !row.PlatformPeriodEnd.Equal(p2) {
		t.Fatalf("after renewal: channel=%q sources=%q ppe=%v", row.Channel, row.Sources, row.PlatformPeriodEnd)
	}

	// 同一期重放(恢复购买重发):不写 otun
	before := postCount(stub)
	r, err := svc.ProvisionVPNUser(ctx, mixApple(user, p1, p2))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if r.Message != "Already provisioned (idempotent)" || postCount(stub) != before {
		t.Fatalf("same-period replay must be idempotent, msg=%q posts %d→%d", r.Message, before, postCount(stub))
	}
	// 更早一期的迟到通知:同样不写
	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, now.Add(-30*24*time.Hour), p1)); err != nil {
		t.Fatalf("stale replay: %v", err)
	}
	if postCount(stub) != before {
		t.Fatalf("stale period replay must not write otun")
	}

	// 真正的下一期:平台到期仍早于线路到期,不能被当成重放
	p3 := p2.Add(30 * 24 * time.Hour)
	if !p3.Before(renewedExpire) {
		t.Fatalf("test setup: p3 %s should be before line expiry %s", p3, renewedExpire)
	}
	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, p2, p3)); err != nil {
		t.Fatalf("next renewal: %v", err)
	}
	if postCount(stub) != before+1 {
		t.Fatalf("next real renewal must be applied, posts %d→%d", before, postCount(stub))
	}
	body = lastPost(t, stub)
	if got := postLimit(t, body); got != 400*mixGB || !postPreserve(body) {
		t.Fatalf("next renewal must stack again to 400G with used preserved, got %v", body)
	}
}

// 订购转订阅:官网买的还没用完,又在 App 里订阅 → 叠加,不覆盖。
func TestMixed_PurchaseThenSubscription(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	const user = "u-p2s"
	now := time.Now().UTC().Truncate(time.Second)

	r1, err := svc.ProvisionVPNUser(ctx, mixStripe(user, "sub-stripe"))
	if err != nil {
		t.Fatalf("stripe: %v", err)
	}
	purchaseExpire := postExpire(t, lastPost(t, stub))
	stub.setUsed(r1.VPNUserID, 40*mixGB)
	row := currentRow(store, user)
	if row.Sources != "stripe" || row.PlatformPeriodEnd != nil {
		t.Fatalf("purchase row sources=%q ppe=%v", row.Sources, row.PlatformPeriodEnd)
	}

	p1 := now.Add(30 * 24 * time.Hour)
	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, now, p1)); err != nil {
		t.Fatalf("apple initial on purchase line: %v", err)
	}
	body := lastPost(t, stub)
	if !postPreserve(body) || postLimit(t, body) != 200*mixGB {
		t.Fatalf("subscription on purchase line must stack to 200G with used preserved, got %v", body)
	}
	if want := addCalendarMonths(purchaseExpire, 1); !postExpire(t, body).Equal(want) {
		t.Fatalf("subscription on purchase line must extend %s by a month, got %s", purchaseExpire, postExpire(t, body))
	}
	row = currentRow(store, user)
	if row.Sources != "apple,stripe" || row.PlatformPeriodEnd == nil || !row.PlatformPeriodEnd.Equal(p1) {
		t.Fatalf("after subscribe: sources=%q ppe=%v", row.Sources, row.PlatformPeriodEnd)
	}
}

// 迁移 014 前的存量行(sources 为空):按 channel 判断,stripe 行同样算"含订购来源"。
func TestMixed_LegacyRowWithoutSources(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	const user = "u-legacy"
	now := time.Now().UTC().Truncate(time.Second)

	if _, err := svc.ProvisionVPNUser(ctx, mixStripe(user, "sub-stripe")); err != nil {
		t.Fatalf("stripe: %v", err)
	}
	currentRow(store, user).Sources = "" // 模拟存量行

	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, now, now.Add(30*24*time.Hour))); err != nil {
		t.Fatalf("apple: %v", err)
	}
	if body := lastPost(t, stub); !postPreserve(body) || postLimit(t, body) != 200*mixGB {
		t.Fatalf("legacy stripe row must be treated as purchase source and stacked, got %v", body)
	}
}

// 混合线路已到期:平台请求新开一期,来源只剩本次渠道。
func TestMixed_ExpiredMixedLineStartsFresh(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	const user = "u-expired"
	now := time.Now().UTC().Truncate(time.Second)

	r1, err := svc.ProvisionVPNUser(ctx, mixStripe(user, "sub-stripe"))
	if err != nil {
		t.Fatalf("stripe: %v", err)
	}
	row := currentRow(store, user)
	row.Sources = "apple,stripe"
	past := now.Add(-time.Hour)
	row.ExpireAt = &past
	stub.mu.Lock()
	stub.accounts[r1.VPNUserID]["expire_at"] = past.Format(time.RFC3339)
	stub.mu.Unlock()

	p1 := now.Add(30 * 24 * time.Hour)
	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, now, p1)); err != nil {
		t.Fatalf("apple: %v", err)
	}
	body := lastPost(t, stub)
	if postPreserve(body) || postLimit(t, body) != 100*mixGB || !postExpire(t, body).Equal(p1) {
		t.Fatalf("expired mixed line must start a fresh platform period, got %v", body)
	}
	if row := currentRow(store, user); row.Sources != "apple" {
		t.Fatalf("fresh period must reset sources to apple, got %q", row.Sources)
	}
}

// 迁移 014 前已混合、没记 platform_period_end:按该订阅最近一条记录判重放(同一期不再叠加)。
func TestMixed_ReplayFallbackWithoutPlatformPeriodEnd(t *testing.T) {
	svc, stub, store, done := newLegacyReassignStack(t)
	defer done()
	ctx := context.Background()
	const user = "u-fallback"
	now := time.Now().UTC().Truncate(time.Second)
	start, p1 := now.Add(-5*24*time.Hour), now.Add(25*24*time.Hour)

	if _, err := svc.ProvisionVPNUser(ctx, mixApple(user, start, p1)); err != nil {
		t.Fatalf("apple: %v", err)
	}
	if _, err := svc.ProvisionVPNUser(ctx, mixStripe(user, "sub-stripe")); err != nil {
		t.Fatalf("stripe: %v", err)
	}
	for _, r := range store.rows { // 模拟存量:两列都没有
		if r.UserID == user {
			r.Sources = ""
			r.PlatformPeriodEnd = nil
			if r.Channel == "apple" {
				r.IsCurrent = false // 生产里渠道变化会把旧行标为非 current(fake 的 MarkNotCurrent 是空操作)
			}
		}
	}

	before := postCount(stub)
	r, err := svc.ProvisionVPNUser(ctx, mixApple(user, start, p1))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if r.Message != "Already provisioned (idempotent)" || postCount(stub) != before {
		t.Fatalf("replay on legacy mixed line must be idempotent, msg=%q posts %d→%d", r.Message, before, postCount(stub))
	}
}

func TestMixedSourceHelpers(t *testing.T) {
	row := func(ch, src string) *models.VPNProvision { return &models.VPNProvision{Channel: ch, Sources: src} }
	cases := []struct {
		vp       *models.VPNProvision
		purchase bool
	}{
		{row("apple", ""), false},
		{row("google", "google"), false},
		{row("trial", ""), false},
		{row("stripe", ""), true},
		{row("gift_card", ""), true},
		{row("credit", ""), true},
		{row("apple", "apple,stripe"), true},
		{row("apple", "apple,trial"), false},
		{nil, false},
	}
	for _, c := range cases {
		if got := hasPurchaseSource(c.vp); got != c.purchase {
			t.Errorf("hasPurchaseSource(%+v)=%v want %v", c.vp, got, c.purchase)
		}
	}
	if got := mergeSources([]string{"stripe", "apple"}, "Apple"); got != "apple,stripe" {
		t.Errorf("mergeSources dedupe/sort: %q", got)
	}
	if got := nextSources(row("apple", ""), "stripe", true); got != "apple,stripe" {
		t.Errorf("nextSources stacked: %q", got)
	}
	if got := nextSources(row("apple", "apple,stripe"), "apple", false); got != "apple" {
		t.Errorf("nextSources fresh: %q", got)
	}

	pe := time.Date(2026, 12, 24, 2, 39, 44, 900_000_000, time.UTC)
	got := nextPlatformPeriodEnd(nil, &models.ProvisionRequest{Channel: "apple", PeriodEnd: &pe}, false)
	if got == nil || !got.Equal(pe.Truncate(time.Second)) {
		t.Errorf("platform request must record truncated period_end, got %v", got)
	}
	carried := nextPlatformPeriodEnd(&models.VPNProvision{PlatformPeriodEnd: &pe}, &models.ProvisionRequest{Channel: "stripe"}, true)
	if carried == nil || !carried.Equal(pe) {
		t.Errorf("purchase stacking must carry platform_period_end, got %v", carried)
	}
	if v := nextPlatformPeriodEnd(&models.VPNProvision{PlatformPeriodEnd: &pe}, &models.ProvisionRequest{Channel: "stripe"}, false); v != nil {
		t.Errorf("fresh purchase period must clear platform_period_end, got %v", v)
	}
}
