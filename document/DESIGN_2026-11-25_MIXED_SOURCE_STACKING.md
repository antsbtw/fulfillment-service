# 设计稿：订阅与订购混合时不再互相覆盖（按来源分类处理）

> 2026-11-25 · v0.3 · 已实现（分支 `fix/mixed-source-stacking`，未合并、未上线）
> 起因：iOS / macOS 审阅意见（`backend-v3/document/client-integration/FRONTEND_REVIEW_2026-11-25_QUOTA_EXHAUSTED_NOTICE_APPLE.md` 第 1 节）；生产案例 1ca477cc（11-21 在官网叠加 → 11-24 Apple 重新订阅后被覆盖）。
> v0.2（用户 11-25 定）：改为**按来源分类处理**。删掉 v0.1 的"所有平台续费都结转剩余流量"的计算，纯订阅用户的续费行为不变。
> 代码依据：fulfillment origin/main 7f3fa9e（`internal/service/vpn_service.go`）。

---

## 0. 结论

**行为只改一处：Apple / Google 的请求（新订阅或续费）进来时，如果线路还没到期、而且含有订购来源（只有订购，或者混合），就叠加，不再新开一期。** 其余情况都不变：混合线路来订购，和订购后再订购一样，本来就走叠加。

- 开通记录上新加一个**来源标识**。线路里同时有"订阅"和"订购"两组来源时，标为**混合**。
- 线路是混合状态时，Apple / Google 的开通请求（续费或新订阅）**不再新开一期**，改为走现有的叠加逻辑（`resolvePaidStacking`，和 Stripe 再购同一套）。
- 线路只有订阅来源时，Apple / Google 续费**完全不变**。
- 再加一个**本期已处理标记**（平台的 `period_end`），防止重复叠加，也防止真正的续费被误判成重放。
- 只改 fulfillment，外加一个迁移文件。payment、subscription、otun-manager 都不改。

## 1. 现在的问题

来源分两组（免费的试用、活动、赠送不参与本方案，行为不变）：

| 组 | channel |
|---|---|
| 订阅 | `apple`、`google` |
| 订购 | `stripe`、`gift_card`、`credit` 以及其他付费一次性渠道 |

现状（生产代码）：

| 顺序 | 现在的处理 | 结果 |
|---|---|---|
| 订阅 → 订购（Apple 订阅期间去官网买） | default 分支 → `resolvePaidStacking` 叠加 | ✅ 正确 |
| 上面之后，Apple / Google 下次续费 | `case "apple", "google"` 分支新开一期：上限 = 本档每月额度，到期 = 平台 `period_end` | ❌ 叠加部分被覆盖（1ca477cc：214G → 107G） |
| 订购 → 订阅（官网买的还没用完，又在 App 里订阅） | 同上，新开一期 | ❌ 官网买的剩余流量和月份被覆盖 |
| 上面两种情况里，平台新到期**不晚于**线路现有到期 | manager 不清零已用，上限却被砍回每月额度 | ❌ 已用超过新上限时，**一续费就被停**（读代码推出来的，生产上还没发生） |

现在没法区分这些情况，有两个原因：
- **渠道一变就新建一行开通记录**，`channel` 只记得最后一次是谁。1ca477cc 11-24 那一行写的是 `apple`，看不出之前叠加过官网的流量。
- **现有的重放判断**（`isPlatformPeriodReplay`）按"平台 `period_end` 有没有超过线路到期 + 7 天"来判断。叠加后线路到期会跑到平台周期前面，这个判断会把真正的续费也当成重放。

影响面（11-25 生产只读）：开着自动续费的住宅订阅有 Apple 31、Google 5。他们当前的线路都是纯订阅来源，**目前没有人处在混合状态**。只要有人去官网、用礼品卡或积分加流量，或者订购用户转订阅，就会触发。

## 2. 规则

前提：线路没有到期（manager 实时账号的 `expire_at > now`）。已到期的线路一律新开一期，并清掉来源标识里的其他来源。

| 当前线路的来源 | 进来的请求 | 处理 | 来源标识变成 |
|---|---|---|---|
| 只有订阅 | 同一个订阅续费 | **不变**：新开一期 | 订阅 |
| 只有订阅 | 订购 | **不变**：叠加（现在就是这样） | 混合 |
| 只有订购 | 订阅（新订阅） | **改**：叠加 | 混合 |
| 混合 | 订阅续费 | **改**：叠加 | 混合 |
| 混合 | 订购 | 不变：叠加 | 混合 |
| 只有订购 | 订购 | 不变：叠加 | 订购 |
| 已到期（任何来源） | 任何请求 | 不变：新开一期 | 只剩本次请求的来源 |

"叠加"完全复用 `resolvePaidStacking`：
- 新上限 = 现有上限 + 本次额度（多月单还要加上没清零的月份，现有逻辑已经处理）；
- 到期 = 现有到期 + 本次时长（自然月）；
- 已用保留。

平台订阅的本次时长按 1 个月算，本次额度按这一档的每月额度算。

因为叠加只会往上加额度，"一续费就被停"不会再发生，不需要额外的兜底计算。

混合线路的"已用"会一直累加、不按月清零。App 上会显示类似"已用 450 / 600G"，和现在 Stripe 叠加用户的显示方式一样。

## 3. 数据：一次迁移，两个字段

迁移 `014_vpn_provisions_sources.sql`：

```sql
ALTER TABLE fulfillment.vpn_provisions
    ADD COLUMN sources              varchar     NOT NULL DEFAULT '',
    ADD COLUMN platform_period_end  timestamptz;
```

- **`sources`**：这条线现在由哪些渠道组成，渠道名去重排序后用逗号连接，例如 `apple`、`apple,stripe`、`stripe`。"混合" = 里面同时有订阅组和订购组的渠道。
  - 渠道变化时新建的那一行，**继承旧行的 `sources` 再加上本次渠道**。这是这个字段存在的原因：靠它跨过"渠道一变就新建一行"。
  - 已到期后新开一期时，重置为只有本次渠道。
  - **存量不回填**：空值一律当作"只有 `channel` 一个来源"（`lineSources`）。11-25 生产核对，自动续费住宅用户的当前行都是纯订阅来源，不回填结果相同。
- **`platform_period_end`**：最近一次处理过的 Apple / Google 周期结束时间，按秒截断。
  - Apple / Google 请求进来时，如果 `period_end` 等于这个值，就是重放：**不写 manager**，直接返回现状。
  - 如果不同，才处理，处理成功后写入新值。
  - 判法：本次 `period_end` **不晚于**记下的值就是重放（同一期重发，或者更早一期的迟到通知）。
  - 只在混合路径上用它判断。纯订阅路径继续用现有的 `isPlatformPeriodReplay`，行为不变。混合路径**不拿当前行**套 `isPlatformPeriodReplay`，因为叠加后到期已经跑到平台周期前面，它会把真正的续费误判成重放。
  - 迁移前已经混合、没有记录这个值的线路：退回按订阅号找这个订阅最近的一条记录，再用 `isPlatformPeriodReplay` 判断。
  - 订购叠加时沿用原值，这样叠加之后，同一期的平台重放仍然能识别出来。

## 4. 代码改动点（fulfillment）

都在 `ProvisionVPNUser` 里：

1. **开头的幂等短路**（按订阅号查当前行那段）：当前行是混合时，先按 `platform_period_end` 判断是不是重放；不是重放就跳过后面那段 `isPlatformPeriodReplay` 和"套餐没变、到期没延长"的短路，往下走。
2. **`switch req.Channel` 的 `case "apple", "google"`**：当前行没到期，而且（当前行是混合，或者只有订购来源）→ 调 `resolvePaidStacking`，`stacked = true`。其他情况保持原样。`resolvePeriodInheritance`（换绑沿用）优先级不变，仍在最前面。
3. **写开通记录**：渠道变化新建行，或同渠道原地更新时，按第 3 节维护 `sources`。Apple / Google 请求成功后写 `platform_period_end`。
4. **`notifyVPNStacked`（叠加回写 subscription-service）**：实现时核实了，它会做两件事：把本单的 `current_period_end` 延到叠加后的到期日，并把基准订单标为 `merged`。生产上 1ca477cc 11-21 官网叠加时，他的 **Apple 订阅被标成了 merged**（11-24 Apple 重新订阅后才改回 active）。所以：
   - 平台请求的混合叠加**不回写**。平台订阅的账期以 Apple / Google 为准，不能被延到我们叠加算出来的日期。
   - 订购叠加到平台订阅上时，**不把平台订阅标为 merged**（`baseSubscriptionID` 置空）。平台订阅还在由平台续费，标了会让它退出"活跃订阅"判定。
5. **otun 写入失败**：混合路径写 otun 失败时直接返回错误，**不记** `platform_period_end`。否则平台重发这一期时会被当成重放，这个月就白付了。原有路径仍然只记 warning，行为不变。

## 5. 测试

单元测试，用现有 `vpn_service` 的测试替身：

1. 纯订阅续费：行为和现在逐字节一致（新开一期，`sources = apple`）。
2. 订阅 → 订购：叠加（现状不变），`sources` 变成 `apple,stripe`。
3. 接着 Apple 续费：叠加，上限 + 每月额度，到期 + 1 个月，已用保留；`platform_period_end` 写入。
4. 同一个 `period_end` 再来一次（恢复购买重放）：不写 manager，额度和到期不变。
5. 下一期 `period_end`（早于线路到期）：正常叠加，**不被当成重放**。
6. 订购 → 订阅（Apple 首购）：叠加，`sources = apple,stripe`。
7. 混合线路已到期后 Apple 续费：新开一期，`sources` 只剩 `apple`。
8. Google 走同样的 3–7。
9. 旧数据 `sources` 为空：按 `channel` 判断，结果和第 1、2 条一致。
10. 换绑沿用（`resolvePeriodInheritance` 命中）：行为不变。

集成测试：用生产 `pg_dump -s` 起一个临时库，走完整的 `ProvisionVPNUser`，复现 1ca477cc 的顺序（Apple 首购 → Stripe 叠加 → Apple 重新订阅），确认最终上限 = 214G + 107G、到期顺延、已用保留。

## 6. 上线

1. 加列由服务启动时的 `db.EnsureMixedSourceSchema` 幂等执行（和迁移 010、013 一样），加列失败服务不会启动。新代码一定在列存在之后才开始读写。迁移文件 `migrations/014_vpn_provisions_sources.sql` 内容相同，手工跑也无害。
2. 发布 fulfillment（推 main → 自动部署）。fulfillment 是控制面，发布不会断用户连接，但仍挑北京低峰。
3. 不设开关。改动只作用在混合线路上，当前生产上没有混合线路，纯订阅路径行为不变。
4. 上线后每天巡检加一项：列出 `sources` 为混合的线路，以及它们最近一次续费前后的上限和到期，人工核对前几例。
5. 回滚：回退 fulfillment 镜像即可。两个新列留着不影响旧代码。

## 7. 实现与验证（v0.3）

- 代码：`internal/service/mixed_source.go`（判断与来源维护）、`vpn_service.go` 三处接入（短路旁路、apple/google 分支叠加、写开通记录）、`models` / `repository` 两列、`db.EnsureMixedSourceSchema` + `cmd` 启动调用、迁移 014。
- 单元测试 `mixed_source_test.go`：纯订阅续费不变；1ca477cc 顺序（叠加到 300G、到期 + 1 个月、已用保留，同一期重放和更早一期都不写，真正的下一期叠加到 400G）；订购转订阅；存量行 `sources` 为空；混合线路过期后新开一期；没有 `platform_period_end` 时的重放兜底；辅助函数。
- 反向验证：分别关掉"混合叠加"和"短路旁路"，对应用例都会失败。
- 真库：用生产 `pg_dump -s` 起临时 PG，`TestVPNProvisionRepo_SourcesAndPlatformPeriodEnd` 验证了启动加列幂等、两列读写往返、老代码写入的行读出来是空值。同时证实：列不存在时，新代码的写入会报错。所以加列必须在启动时先完成，这一点已经由第 6 节第 1 条保证。
- 全量 `go test ./...`、`go vet` 通过。

## 8. 不在本稿范围

- 纯订阅用户月底剩余流量结转（v0.1 的方案）：不做，月订阅照常每期重置。
- `/vpn/status/all` 加 `resume_at`：单独决定。
- 订阅期内换档（`DID_CHANGE_RENEWAL_PREF`）：11-25 定不改。
- 试用到期公告跳官网的按钮：属于 subscription-service，另行决定。
