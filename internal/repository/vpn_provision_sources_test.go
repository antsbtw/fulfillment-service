package repository

import (
	"context"
	"testing"
	"time"

	"github.com/wenwu/saas-platform/fulfillment-service/internal/db"
	"github.com/wenwu/saas-platform/fulfillment-service/internal/models"
)

// 真 PG:迁移 014(vpn_provisions.sources / platform_period_end)读写往返 + 存量行默认值。
// 未配 TEST_DATABASE_URL 则 skip。前置:目标库已有 fulfillment schema(生产 pg_dump -s 即可)。
func TestVPNProvisionRepo_SourcesAndPlatformPeriodEnd(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	// 启动路径幂等:跑两次不报错
	for i := 0; i < 2; i++ {
		if err := db.EnsureMixedSourceSchema(ctx, pool); err != nil {
			t.Fatalf("ensure #%d: %v", i, err)
		}
	}
	repo := NewVPNProvisionRepository(pool)
	const userID = "mixed-source-test-user"
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM fulfillment.vpn_provisions WHERE user_id = $1`, userID)
	}
	cleanup()
	t.Cleanup(cleanup)

	exp := time.Now().UTC().Add(30 * 24 * time.Hour).Truncate(time.Microsecond)
	ppe := time.Date(2026, 12, 24, 2, 39, 44, 0, time.UTC)
	otun := "otun-mixed"
	vp := &models.VPNProvision{
		ID: "22222222-2222-2222-2222-000000000001", UserID: userID, SubscriptionID: "sub-stripe", Channel: "stripe",
		BusinessType: "subscription", ServiceTier: models.ServiceTierResidential, OtunUUID: &otun, PlanTier: "residential",
		Status: "active", TrafficLimit: 214, ExpireAt: &exp, IsCurrent: true,
		Sources: "apple,stripe", PlatformPeriodEnd: &ppe,
	}
	if err := repo.Create(ctx, vp); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.GetCurrentByUserAndFace(ctx, userID, models.ProductFaceResidential)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Sources != "apple,stripe" || got.PlatformPeriodEnd == nil || !got.PlatformPeriodEnd.Equal(ppe) {
		t.Fatalf("round trip: sources=%q ppe=%v", got.Sources, got.PlatformPeriodEnd)
	}

	ppe2 := ppe.Add(30 * 24 * time.Hour)
	got.Channel, got.Sources, got.PlatformPeriodEnd = "apple", "apple,stripe", &ppe2
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	again, err := repo.GetByID(ctx, vp.ID)
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}
	if again.Channel != "apple" || again.PlatformPeriodEnd == nil || !again.PlatformPeriodEnd.Equal(ppe2) {
		t.Fatalf("update round trip: channel=%q ppe=%v", again.Channel, again.PlatformPeriodEnd)
	}

	// 存量行(老代码写入,不带这两列):读出来是 "" / nil
	if _, err := pool.Exec(ctx, `INSERT INTO fulfillment.vpn_provisions
		(id, user_id, subscription_id, channel, business_type, service_tier, otun_uuid, plan_tier, status,
		 traffic_limit, traffic_used, expire_at, email, device_id, granted_by, note, is_current, product_face)
		VALUES ('22222222-2222-2222-2222-000000000002', $1, 'sub-old', 'apple', 'subscription', 'residential', 'otun-old',
		 'residential', 'active', 1, 0, $2, '', '', '', '', false, 'residential')`, userID, exp); err != nil {
		t.Fatalf("legacy insert: %v", err)
	}
	old, err := repo.GetByID(ctx, "22222222-2222-2222-2222-000000000002")
	if err != nil {
		t.Fatalf("legacy get: %v", err)
	}
	if old.Sources != "" || old.PlatformPeriodEnd != nil {
		t.Fatalf("legacy row defaults: sources=%q ppe=%v", old.Sources, old.PlatformPeriodEnd)
	}
}
