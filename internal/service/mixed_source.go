package service

import (
	"context"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/wenwu/saas-platform/fulfillment-service/internal/client"
	"github.com/wenwu/saas-platform/fulfillment-service/internal/models"
)

// 订阅与订购混合的线路(2026-11-25,设计 document/DESIGN_2026-11-25_MIXED_SOURCE_STACKING.md)。
//
// 行为只改一处:Apple / Google 的请求(新订阅或续费)进来时,如果线路还没到期、而且含有订购来源
// (只有订购,或者订阅+订购混合),就走叠加(resolvePaidStacking,与 Stripe 再购同一套),不再新开一期。
// 其余情况不变:混合线路来订购本来就走叠加;纯订阅续费照旧新开一期。
//
// 生产案例 1ca477cc:Apple 100G 订阅期内官网买 100G → 叠加成 214G;3 天后 Apple 重新订阅走"新开一期",
// 上限被重设为 107G,官网那份没了。读代码另有更坏的一种:平台新到期不晚于叠加后的到期时,
// otun-manager 不清零已用、上限却被砍回每月额度 → 续完费立刻超额停线。

// platformChannel:订阅组(平台自动续订)。
func platformChannel(ch string) bool {
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case "apple", "google":
		return true
	}
	return false
}

// freeChannel:免费来源,不算"订购"(试用/赠送/活动)。
func freeChannel(ch string) bool {
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case "", "trial", "gift", "promo", "campaign":
		return true
	}
	return false
}

// lineSources 返回线路的来源集合;Sources 为空(迁移 014 前的存量行)时视为只有 Channel。
func lineSources(vp *models.VPNProvision) []string {
	if vp == nil {
		return nil
	}
	var out []string
	for _, s := range strings.Split(vp.Sources, ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 && strings.TrimSpace(vp.Channel) != "" {
		out = []string{strings.ToLower(strings.TrimSpace(vp.Channel))}
	}
	return out
}

// hasPurchaseSource:线路里有没有订购来源(非平台、非免费的付费渠道)。
func hasPurchaseSource(vp *models.VPNProvision) bool {
	for _, s := range lineSources(vp) {
		if !platformChannel(s) && !freeChannel(s) {
			return true
		}
	}
	return false
}

// mergeSources 把 add 并入 base 的来源集合,去重排序后逗号连接。
func mergeSources(base []string, add string) string {
	set := map[string]struct{}{}
	for _, s := range base {
		if s != "" {
			set[s] = struct{}{}
		}
	}
	if a := strings.ToLower(strings.TrimSpace(add)); a != "" {
		set[a] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// nextSources 本次开通后线路的来源:叠加(含混合平台叠加)= 原来源 + 本次渠道;否则(新开一期)只剩本次渠道。
func nextSources(existing *models.VPNProvision, channel string, stacked bool) string {
	if stacked {
		return mergeSources(lineSources(existing), channel)
	}
	return mergeSources(nil, channel)
}

// nextPlatformPeriodEnd 本次开通后要记下的平台周期:平台请求记本次 period_end(按秒截断);
// 订购叠加沿用原值(这样叠加之后同一期的平台重放仍能识别);新开一期的订购清空。
func nextPlatformPeriodEnd(existing *models.VPNProvision, req *models.ProvisionRequest, stacked bool) *time.Time {
	if platformChannel(req.Channel) && req.PeriodEnd != nil && !req.PeriodEnd.IsZero() {
		t := req.PeriodEnd.UTC().Truncate(time.Second)
		return &t
	}
	if stacked && existing != nil && existing.PlatformPeriodEnd != nil {
		t := *existing.PlatformPeriodEnd
		return &t
	}
	return nil
}

// lineStillActive:线路还没到期。优先看 otun-manager 实时账号,取不到退回投影行。
func lineStillActive(existing *models.VPNProvision, live *client.VPNUserInfo, now time.Time) bool {
	if live != nil && live.ExpireAt != "" {
		if t, err := time.Parse(time.RFC3339, live.ExpireAt); err == nil {
			return t.After(now)
		}
	}
	return existing != nil && existing.ExpireAt != nil && existing.ExpireAt.After(now)
}

// mixedPlatformReplay 判断一次平台请求在含订购来源的线路上是不是重放(同一期再来一次)。
//   - 线路记过 platform_period_end:本次 period_end 不晚于它 = 重放(恢复购买重发、或迟到的旧通知)。
//   - 没记过(迁移 014 前开通的):退回按订阅号找该订阅最近一条记录,用原有的 isPlatformPeriodReplay 判。
//     ★不能拿当前行判:叠加后线路到期会跑到平台周期前面,会把真正的下一次续费也当成重放。
//   - 没带 period_end:无法判断,按不是重放处理(与原逻辑一致)。
func (s *VPNService) mixedPlatformReplay(ctx context.Context, req *models.ProvisionRequest, existing *models.VPNProvision, face string) bool {
	if req.PeriodEnd == nil || req.PeriodEnd.IsZero() {
		return false
	}
	pe := req.PeriodEnd.UTC().Truncate(time.Second)
	if existing != nil && existing.PlatformPeriodEnd != nil {
		return !pe.After(existing.PlatformPeriodEnd.UTC())
	}
	if req.SubscriptionID == "" {
		return false
	}
	prior, err := s.vpnRepo.GetLatestBySubscriptionIDAndFace(ctx, req.SubscriptionID, face)
	if err != nil || prior == nil || prior.UserID != req.UserID {
		return false
	}
	return isPlatformPeriodReplay(req, prior)
}

// platformStackSpan 平台请求在混合线路上叠加时给的时长:1 个自然月(平台订阅都是月订阅)。
// 不能用 expireSpanOf:平台请求带 PlatformEnd,endFrom 会直接返回平台 period_end,等于没叠加。
func platformStackSpan() expireSpan {
	return expireSpan{Months: 1}
}

func logMixedStack(req *models.ProvisionRequest, uuid string, existing *models.VPNProvision, expireAt time.Time, limit int64) {
	log.Printf("[VPNService] mixed-source stacking: %s request on line with purchase source (sources=%q) uuid=%s → expire=%s limit=%d (used preserved)",
		req.Channel, strings.Join(lineSources(existing), ","), uuid, expireAt.Format(time.RFC3339), limit)
}
