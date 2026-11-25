-- 014: 线路来源 + 平台周期去重(2026-11-25)
--
-- 背景:订阅(Apple/Google)与订购(Stripe 一次性/礼品卡/积分)叠在同一条线路上后,平台续费走"新开一期",
-- 把订购叠加的流量/月份覆盖掉(生产 1ca477cc:11-21 官网叠加 214G → 11-24 Apple 重新订阅后变 107G)。
-- 设计:document/DESIGN_2026-11-25_MIXED_SOURCE_STACKING.md。
--
--   sources              这条线由哪些渠道组成(去重排序、逗号连接);空 = 只有 channel 一个来源,存量不回填。
--   platform_period_end  最近一次处理过的 Apple/Google 周期结束时间;混合线路按它判重放。
--
-- 服务启动时由 db.EnsureMixedSourceSchema 幂等执行,手工再跑也无害。只加列,老代码不读这两列,可回滚。
ALTER TABLE fulfillment.vpn_provisions ADD COLUMN IF NOT EXISTS sources VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE fulfillment.vpn_provisions ADD COLUMN IF NOT EXISTS platform_period_end TIMESTAMPTZ;
