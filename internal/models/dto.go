package models

import (
	"encoding/json"
	"time"
)

// ==================== Internal API DTOs ====================

// ProvisionRequest is sent by subscription-service to create a resource
type ProvisionRequest struct {
	// Three-level classification (new fields, preferred)
	AppSource    string `json:"app_source"`    // otun / obox
	BusinessType string `json:"business_type"` // purchase / subscription / trial / gift
	Channel      string `json:"channel"`       // apple, google, stripe, credit

	// Association
	SubscriptionID string `json:"subscription_id"`
	UserID         string `json:"user_id" binding:"required"`
	UserEmail      string `json:"user_email"`

	// Resource parameters
	ResourceType string `json:"resource_type"` // Legacy: hosting_node, otun_node, vpn_user
	PlanTier     string `json:"plan_tier"`     // basic, standard, premium, unlimited
	// ServiceTier 仅活动面(promo)使用：该活动权益发哪条线路（standard / residential）。
	// 由 campaign-service 从领取时的权益快照带来。空 → standard（活动面一期唯一形态，历史语义）。
	// ★非活动面请求忽略本字段：basic/residential 的线路仍由 MapPlanToServiceTier(plan_tier) 决定。
	ServiceTier  string `json:"service_tier,omitempty"`
	Region       string `json:"region"`
	TrafficLimit int64  `json:"traffic_limit"`
	ExpireDays   int    `json:"expire_days"`
	// ExpireMonths > 0:按自然月开通(月底落当月最后一天),再加 ExpireBonusDays 天;
	// 为 0 时按 ExpireDays。由 subscription-service 对按月一次性购买转来。
	ExpireMonths    int `json:"expire_months,omitempty"`
	ExpireBonusDays int `json:"expire_bonus_days,omitempty"`
	// Environment 平台订阅的环境(Apple/Google:Production / Sandbox),由 subscription-service 转来。
	Environment string `json:"environment,omitempty"`

	// v3.1 新增
	ProductID    string `json:"product_id,omitempty"`
	PurchaseType string `json:"purchase_type,omitempty"` // subscription, one_time

	ChannelSubID string     `json:"channel_sub_id,omitempty"`
	ChannelTxID  string     `json:"channel_tx_id,omitempty"`
	PeriodStart  *time.Time `json:"period_start,omitempty"`
	PeriodEnd    *time.Time `json:"period_end,omitempty"`
	Amount       int64      `json:"amount,omitempty"`
	Currency     string     `json:"currency,omitempty"`
	Quantity     int        `json:"quantity,omitempty"`
	Months       int        `json:"months,omitempty"`
	// QuotaMode 流量口径(2026-12-10,住宅 300G / 6 个月总量套餐):
	//   - 空 / "monthly":TrafficLimit 是每月额度、每 30 天清零(现状);
	//   - "total":TrafficLimit 是整段总量、期内不按月清零;叠加时只加总量本身,不乘月数。只支持住宅。
	QuotaMode string `json:"quota_mode,omitempty"`

	// Trial-specific
	DeviceID string `json:"device_id,omitempty"`

	// 托管机(回执 R-12):
	// DeferProvision 新版 App 购买时带 → 订阅照常生效但不自动建机,等 App 调 POST /my/node。
	DeferProvision bool `json:"defer_provision,omitempty"`
	// OwnerKey 仅 POST /my/node 内部使用,★不入库、不写日志、不接受外部 JSON。
	OwnerKey string `json:"-"`
	// UserInitiated 仅 POST /my/node 内部使用:用户在 App 里主动建机,不受"延迟开通"约束。
	UserInitiated bool `json:"-"`
	// DisplayName 仅 POST /my/node 内部使用:用户填的节点显示名,转交 hosting 落到节点上。
	DisplayName string `json:"-"`
}

// QuotaModeTotal 见 ProvisionRequest.QuotaMode。
const QuotaModeTotal = "total"

// IsTotalQuota 本次开通的流量是否为整段总量。
func (r *ProvisionRequest) IsTotalQuota() bool { return r != nil && r.QuotaMode == QuotaModeTotal }

// ProvisionResponse is returned after starting provisioning
type ProvisionResponse struct {
	ResourceID            string `json:"resource_id"`
	Status                string `json:"status"`
	EstimatedReadySeconds int    `json:"estimated_ready_seconds,omitempty"`
	VPNUserID             string `json:"vpn_user_id,omitempty"` // For VPN user, the UUID in otun-manager
	Message               string `json:"message"`
}

// DeprovisionRequest is sent to delete a resource
type DeprovisionRequest struct {
	SubscriptionID string `json:"subscription_id" binding:"required"`
	ResourceID     string `json:"resource_id"`
	Reason         string `json:"reason"`
}

type OBoxDeprovisionRequest struct {
	UserID string `json:"user_id" binding:"required"`
	VPSID  string `json:"vps_id" binding:"required"`
	Reason string `json:"reason"`
}

type OBoxSuspendRequest struct {
	UserID       string `json:"user_id" binding:"required"`
	VPSID        string `json:"vps_id" binding:"required"`
	Reason       string `json:"reason"`
	TrafficUsed  int64  `json:"traffic_used"`
	TrafficLimit int64  `json:"traffic_limit"`
}

// DeprovisionResponse is returned after starting deprovisioning
type DeprovisionResponse struct {
	ResourceID string `json:"resource_id"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}

// ResourceStatusResponse is the detailed resource status
type ResourceStatusResponse struct {
	ResourceID     string  `json:"resource_id"`
	SubscriptionID string  `json:"subscription_id"`
	UserID         string  `json:"user_id"`
	ResourceType   string  `json:"resource_type"`
	Provider       string  `json:"provider"`
	Region         string  `json:"region"`
	Status         string  `json:"status"`
	PublicIP       *string `json:"public_ip,omitempty"`
	APIPort        int     `json:"api_port,omitempty"`
	APIKey         *string `json:"api_key,omitempty"`
	VlessPort      int     `json:"vless_port,omitempty"`
	SSPort         int     `json:"ss_port,omitempty"`
	PublicKey      *string `json:"public_key,omitempty"`
	ShortID        *string `json:"short_id,omitempty"`
	PlanTier       string  `json:"plan_tier"`
	TrafficLimitGB float64 `json:"traffic_limit_gb"`
	TrafficUsedGB  float64 `json:"traffic_used_gb"`
	TrafficPercent float64 `json:"traffic_percent"`
	ReadyAt        *string `json:"ready_at,omitempty"`
	CreatedAt      string  `json:"created_at"`
	ErrorMessage   *string `json:"error_message,omitempty"`
}

// ==================== User API DTOs ====================

// HostingStatus represents different hosting states for frontend
type HostingStatus string

const (
	HostingStatusNoSubscription      HostingStatus = "no_subscription"      // 无订阅
	HostingStatusSubscribedNoNode    HostingStatus = "subscribed_no_node"   // 有订阅无节点
	HostingStatusNodeCreating        HostingStatus = "node_creating"        // 节点创建中
	HostingStatusNodeActive          HostingStatus = "node_active"          // 节点正常运行
	HostingStatusNodeFailed          HostingStatus = "node_failed"          // 节点创建失败
	HostingStatusSubscriptionExpired HostingStatus = "subscription_expired" // 订阅已过期
)

// UserNodeStatusResponse is returned to users querying their node
type UserNodeStatusResponse struct {
	// 主状态字段 - 前端根据此字段决定显示逻辑
	HostingStatus HostingStatus `json:"hosting_status"`

	// 订阅信息 (如果有)
	HasSubscription bool              `json:"has_subscription"`
	Subscription    *SubscriptionInfo `json:"subscription,omitempty"`

	// 节点信息 (如果有)
	HasNode bool          `json:"has_node"`
	Node    *UserNodeInfo `json:"node,omitempty"`

	// 节点创建进度 (创建中时使用)
	CreationProgress *NodeCreationProgress `json:"creation_progress,omitempty"`

	// 友好提示
	Message string `json:"message,omitempty"`
}

// SubscriptionInfo contains subscription details
type SubscriptionInfo struct {
	SubscriptionID string `json:"subscription_id"`
	Status         string `json:"status"`
	PlanTier       string `json:"plan_tier"`
	ExpiresAt      string `json:"expires_at,omitempty"`
	AutoRenew      bool   `json:"auto_renew"`
}

// NodeCreationProgress tracks node creation steps
type NodeCreationProgress struct {
	CurrentStep int    `json:"current_step"` // 1-4
	TotalSteps  int    `json:"total_steps"`  // 4
	StepName    string `json:"step_name"`    // 当前步骤名称
	Steps       []NodeCreationStep `json:"steps"`
}

// NodeCreationStep represents a single creation step
type NodeCreationStep struct {
	Step      int    `json:"step"`
	Name      string `json:"name"`
	Status    string `json:"status"` // pending, in_progress, completed, failed
	StartedAt string `json:"started_at,omitempty"`
}

// UserNodeInfo contains node info visible to users
type UserNodeInfo struct {
	ResourceID     string  `json:"resource_id"`
	Region         string  `json:"region"`
	RegionName     string  `json:"region_name"`
	Status         string  `json:"status"`
	PublicIP       *string `json:"public_ip,omitempty"`
	APIPort        int     `json:"api_port,omitempty"`
	APIKey         *string `json:"api_key,omitempty"`
	VlessPort      int     `json:"vless_port,omitempty"`
	SSPort         int     `json:"ss_port,omitempty"`
	PublicKey      *string `json:"public_key,omitempty"`
	ShortID        *string `json:"short_id,omitempty"`
	PlanTier       string  `json:"plan_tier"`
	TrafficLimitGB float64 `json:"traffic_limit_gb"`
	TrafficUsedGB  float64 `json:"traffic_used_gb"`
	TrafficPercent float64 `json:"traffic_percent"`
	CreatedAt      string  `json:"created_at"`

	// 回执 R-12 ②:机器类型与 hosting 节点 id(防火墙等 /obox/nodes/{node_id}/… 接口用)
	NodeKind     string `json:"node_kind"`
	NodeID       string `json:"node_id,omitempty"`
	NeedsRebuild bool   `json:"needs_rebuild"`
}

// RegionListResponse is the list of available regions
type RegionListResponse struct {
	Regions []RegionInfo `json:"regions"`
}

// RegionInfo is a single region entry
type RegionInfo struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Available bool   `json:"available"`
}

// CreateNodeRequest is for user-initiated node creation
type CreateNodeRequest struct {
	Region string `json:"region" binding:"required"`
	// OwnerKey 新版 App 带设备公钥 → 新式托管机;缺省 → 老式(老 App 兼容)。
	OwnerKey string `json:"owner_key,omitempty"`
	// DisplayName 可选:用户给新机器起的名字(1–40 字符),只用于展示,多设备同步。
	DisplayName string `json:"display_name,omitempty"`
}

// RecreateNodeRequest is for user-initiated node recreation
type RecreateNodeRequest struct {
	Region string `json:"region" binding:"required"`
}

// DeleteNodeResponse is returned after node deletion
type DeleteNodeResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// CreateNodeResponse is returned after starting node creation
type CreateNodeResponse struct {
	Success          bool                  `json:"success"`
	ResourceID       string                `json:"resource_id,omitempty"`
	Status           string                `json:"status"` // creating, failed
	NodeKind         string                `json:"node_kind,omitempty"` // hosted_v2 / hosted_legacy
	CreationProgress *NodeCreationProgress `json:"creation_progress,omitempty"`
	Message          string                `json:"message"`
}

// ==================== Callback DTOs ====================

// NodeReadyCallback is sent by node agent when ready
type NodeReadyCallback struct {
	ResourceID string `json:"resource_id" binding:"required"`
	PublicIP   string `json:"public_ip" binding:"required"`
	APIPort    int    `json:"api_port"`
	APIKey     string `json:"api_key"`
	VlessPort  int    `json:"vless_port"`
	SSPort     int    `json:"ss_port"`
	PublicKey  string `json:"public_key"`
	ShortID    string `json:"short_id"`
}

// NodeFailedCallback is sent when node creation fails
type NodeFailedCallback struct {
	ResourceID   string `json:"resource_id" binding:"required"`
	ErrorMessage string `json:"error_message"`
}

// ==================== Subscription Service Callback ====================

// SubscriptionCallback is sent to subscription-service on status changes (v3.1 简化版)
type SubscriptionCallback struct {
	SubscriptionID string `json:"subscription_id" binding:"required"`
	App            string `json:"app" binding:"required"`    // otun, obox
	Status         string `json:"status" binding:"required"` // active, failed, deleted
	Reason         string `json:"reason,omitempty"`          // 删除原因：user_initiated（用户主动删除VPS）, subscription_cancelled（订阅取消）
	Error          string `json:"error,omitempty"`
	Message        string `json:"message,omitempty"`
	// ★叠加购买回写(2026-11-18,subscription-service docs/DESIGN_2026-11-18_EFFECTIVE_SUBSCRIPTION_CONSISTENCY.md B2):
	// 同渠道叠加后线路实际到期 + 被并入的基准订单,让订单表与线路一致(has_active / 官网订阅页)。
	EffectivePeriodEnd *time.Time `json:"effective_period_end,omitempty"`
	MergedFrom         string     `json:"merged_from,omitempty"`
}

// ==================== VPN User DTOs ====================

// VPNStatus represents different VPN states for frontend
type VPNStatus string

const (
	VPNStatusNoSubscription      VPNStatus = "no_subscription"      // 无订阅
	VPNStatusActive              VPNStatus = "active"               // VPN 正常可用
	VPNStatusExpired             VPNStatus = "expired"              // 已过期
	VPNStatusDisabled            VPNStatus = "disabled"             // 已禁用
)

// VPNStatusResponse is returned to users querying their VPN status
type VPNStatusResponse struct {
	// 主状态字段 - 前端根据此字段决定显示逻辑
	VPNStatus VPNStatus `json:"vpn_status"`

	// 订阅信息 (如果有)
	HasSubscription bool              `json:"has_subscription"`
	Subscription    *SubscriptionInfo `json:"subscription,omitempty"`

	// VPN 用户信息 (如果有)
	HasVPNUser bool         `json:"has_vpn_user"`
	VPNUser    *VPNUserInfo `json:"vpn_user,omitempty"`

	// 友好提示
	Message string `json:"message,omitempty"`
}

// VPNUserInfo contains VPN user info visible to users
type VPNUserInfo struct {
	ResourceID     string  `json:"resource_id"`
	VPNUserID      string  `json:"vpn_user_id"`      // UUID in otun-manager
	Status         string  `json:"status"`
	PlanTier       string  `json:"plan_tier"`
	TrafficLimitGB float64 `json:"traffic_limit_gb"`
	TrafficUsedGB  float64 `json:"traffic_used_gb"`
	TrafficPercent float64 `json:"traffic_percent"`
	ExpireAt       string  `json:"expire_at,omitempty"`
	CreatedAt      string  `json:"created_at"`
}

// VPNSubscribeResponse is returned when getting VPN subscription config
type VPNSubscribeResponse struct {
	Status       string        `json:"status"`
	Channel      string        `json:"channel"`
	PlanTier     string        `json:"plan_tier"`
	ServiceTier  string        `json:"service_tier"`
	// ★BACKEND_ANSWERS_VPN_ALL_FIELDS §1（2026-08-20，方案 a）：该面 otun 账号 uuid。
	// 此前本结构体【从未定义过】该字段（非 omitempty 未输出），导致端上四个面的账号 uuid
	// 全部落盘为空串——不阻塞功能（服务端所有取配置的口都按 JWT/user_id，无一需要端上回传
	// uuid），但排障时无法把一次投诉对应到具体 otun 账号。
	//
	// 为何不让端上从 protocols[] URL 解析（方案 b）：那会把 uuid 的真源移到客户端，且实际
	// 走不通——shadowsocks 的用户段 base64 解开是 method:password，压根不含 uuid；vmess 要
	// 先 base64 解 JSON 取 id；tuic 后面还跟 :password。若某用户套餐只含 ss，方案 b 直接失效。
	//
	// omitempty：uuid 缺失（provision 尚未拿到 otun 账号，如 status=provisioning）时不输出键，
	// 与端上可选字段声明一致；有值时三个面（basic/residential/promo）都填。
	VPNUserID    string        `json:"vpn_user_id,omitempty"`
	// omitempty：★契约 Q7——活动面(campaign/promo)不下发本字段（该口不分面、恒返回 basic 配置，
	// 端上拿它刷活动配置必然刷错）。basic/residential 恒有值，键位与现网逐字节一致（golden 锁定）。
	SubscribeURL string        `json:"subscribe_url,omitempty"`
	DeviceID     string        `json:"device_id"`
	Protocols    []VPNProtocol `json:"protocols,omitempty"`
	TrafficLimit int64         `json:"traffic_limit"`
	TrafficUsed  int64         `json:"traffic_used"`
	ExpireAt     string        `json:"expire_at,omitempty"`
	Message      string        `json:"message,omitempty"`
	// P0：出口国家 + 客户端分流策略。【仅 residential(realm) 分支填充】，标准套餐留空
	//（omitempty 不输出），前端对标准分支按"无此字段"降级。SmartStrategy 用 RawMessage
	// 原样透传 otun-manager 下发的结构，fulfillment 不解析其内部。
	ExitCountry   string          `json:"exit_country,omitempty"`
	SmartStrategy json.RawMessage `json:"smart_strategy,omitempty"`
	// ★2c：N=2 出口摘要（primary/backup 各一，region 挂出口级）。仅 realm 分支填，标准 omitempty 不输出。
	// 前端按 protocol.node == nodes[].role 匹配取 region。单出口只 1 个 node。
	Nodes []RealmNodeSummary `json:"nodes,omitempty"`
	// ★Batch 3（§8.3）：config_version = protocols + smart_strategy 的稳定 hash。
	// 前端轻量拉此值（前台/建连前/30min），变了才拉全量 + 静默重连。
	// 遵防 churn 铁律（§5.2）：只纳变了才需刷新的字段 + 集合排序，traffic_used 等实时值不纳入。
	// ★阶段2（契约 §2.4）：覆盖面扩大——授权集内任何结构性变化（准入/撤销/租期回收/
	// 任一区域换节点/策略变更）都翻转它；is_current/last_used_at 等使用漂移值不纳入（防 churn）。
	ConfigVersion string `json:"config_version,omitempty"`
	// ★阶段2（契约 §2.1）：授权集全量（每项一个自包含区域包）。仅 residential 面填充，
	// 标准面 nil→omitempty 不输出；不读新字段的老客户端行为不变（顶层字段 = 最近使用区域）。
	Regions []VPNRegion `json:"regions,omitempty"`
	// ★订阅/订购 profile（VPN_PROFILES_CONTRACT_DRAFT v0.2 §2，字段名冻结 §7）。仅
	// ENTITLEMENT_PROFILES_ENABLED=true 时填充；false 时零值 omitempty 不输出（与改动前逐字节一致）。
	// active_class：subscription | purchase | trial | none（服务端唯一裁决，端上只读，H5）。
	// profiles[]：该面存在的 profile；端上不得依赖新增字段决定连接。既有 16 个字段一个不删（H9）。
	ActiveClass string           `json:"active_class,omitempty"`
	Profiles    []VPNProfileView `json:"profiles,omitempty"`
	// ★活动 profile（CAMPAIGN_PROFILE_CLIENT_CONTRACT §3，字段名冻结 §8）。仅 campaign 元素填充
	//（且仅在请求带 X-Client-Capabilities: campaign-profile 时该元素才出现）；basic/residential 元素
	// 零值 omitempty 不输出（与改动前逐字节一致，golden 锁定）。
	ProfileClass string        `json:"profile_class,omitempty"` // "campaign"（冗余分键）
	Campaign     *CampaignInfo `json:"campaign,omitempty"`
}

// CampaignInfo 是 campaign 元素的 campaign{} 子对象（契约 §3；全部可缺，端上不得依赖它决定连接）。
type CampaignInfo struct {
	ClaimsActive        int                `json:"claims_active"`
	GrantedDaysTotal    int                `json:"granted_days_total"`
	GrantedTrafficTotal int64              `json:"granted_traffic_total"`
	LastClaimAt         string             `json:"last_claim_at,omitempty"`
	StackLimit          *CampaignStackLimit `json:"stack_limit,omitempty"`
}

// CampaignStackLimit 全局叠加硬上限（fulfillment env；批次级上限在 campaign-service）。
type CampaignStackLimit struct {
	MaxDays    int   `json:"max_days"`
	MaxTraffic int64 `json:"max_traffic"`
}

// VPNRegion 是 /vpn/all 下发的一个授权区域包（契约 §2.1）。
// ★方向性红线（契约 §3.2）：protocols 与 smart_strategy 必须整包使用，严禁跨区域混装。
type VPNRegion struct {
	Country       string             `json:"country"`
	State         string             `json:"state"` // active | switching
	IsCurrent     bool               `json:"is_current"`
	Nodes         []RealmNodeSummary `json:"nodes,omitempty"`
	Protocols     []VPNProtocol      `json:"protocols,omitempty"`
	SmartStrategy json.RawMessage    `json:"smart_strategy,omitempty"`
}

// VPNQuickStatus is a lightweight status response without protocols
type VPNQuickStatus struct {
	Status       string `json:"status"`
	Channel      string `json:"channel"`
	PlanTier     string `json:"plan_tier"`
	TrafficLimit int64  `json:"traffic_limit"`
	TrafficUsed  int64  `json:"traffic_used"`
	ExpireAt     string `json:"expire_at,omitempty"`
	// ★entitlement profiles（契约 §5，可选）：仅开关 true 时填充。
	ActiveClass string `json:"active_class,omitempty"`
	// /status-all 元素补 service_tier（变更清单 §2.4 低优先，H8 非依赖）；仅开关 true 时填充。
	ServiceTier string `json:"service_tier,omitempty"`
	// InactiveReason 该面被线路服务停用的原因(2026-11-18,Windows 停用后无限重连案):
	// traffic_exhausted / subscription_expired / user_disabled。只在 otun-manager 明确回 403 时填,
	// 其余(正常、取不到、按 entitlement 判到期)不输出。客户端据此区分「流量用完」和「到期」。
	InactiveReason string `json:"inactive_reason,omitempty"`
}

// VPNProtocol represents a single VPN protocol configuration.
//
// 序列化时【同时】输出 "protocol" 与 "protocol_name" 两个 key（值相同）。
// 已发布客户端里存在两套解码结构体，分别认不同字段名：
//   - ProtocolConfig.CodingKeys      认 "protocol"
//   - VPNResourceProtocol.CodingKeys 认 "protocol_name"
// 历史上在 protocol ↔ protocol_name 之间来回改，必然破坏其中一套。双 key 输出对两套都兼容，
// 是唯一不会再回归的形态。不要再删任何一个 key。改动只在序列化层，不影响任何后端消费者。
type VPNProtocol struct {
	Protocol string `json:"-"` // vless, shadowsocks（MarshalJSON 同时写出 protocol + protocol_name）
	URL      string `json:"url"`
	Node     string `json:"node"` // primary, backup

	// NodeID 标准面稳定节点标识（otun-manager 08-29 起下发，此前在这里被丢掉）。不透明字符串，
	// 禁止望文生义推地理。住宅面不填，omitempty 不输出。
	NodeID string `json:"node_id,omitempty"`
	// URLV6 basic IPv6 方案 A（otun-manager docs/design/BASIC_NODES_IPV6_DELIVERY_DESIGN.md §11–12）：
	// 同一条目只把连接地址换成 [v6] 的完整链接，原样透传。只有名单用户的 vless 才有，omitempty 不输出。
	URLV6 string `json:"url_v6,omitempty"`
}

// MarshalJSON 同时输出 protocol 与 protocol_name（值相同），兼容前端两套解码结构体。
// ★2c：region 不挂 protocol（出口级归属，出现 N 次冗余）——改由 response 顶层 nodes[] 摘要
// 表达（每出口 1 次），前端按 protocol.node 匹配 nodes[].role 取 region。protocols[] 回归纯协议列表。
func (p VPNProtocol) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Protocol     string `json:"protocol"`
		ProtocolName string `json:"protocol_name"`
		URL          string `json:"url"`
		Node         string `json:"node"`
		NodeID       string `json:"node_id,omitempty"`
		URLV6        string `json:"url_v6,omitempty"`
	}{
		Protocol:     p.Protocol,
		ProtocolName: p.Protocol,
		URL:          p.URL,
		Node:         p.Node,
		NodeID:       p.NodeID,
		URLV6:        p.URLV6,
	})
}

// RealmNodeSummary 是 N=2 出口摘要块（response 顶层 nodes[]，§2c region 结构）。
// region 挂在出口级（每出口 1 次），前端按 protocol.node == nodes[].role 匹配取 region。
// 单出口(N=1)时只 1 个 node，前端不读 nodes 也不坏（零回归）。
type RealmNodeSummary struct {
	Role     string `json:"role"` // primary / backup
	Region   string `json:"region,omitempty"`
	EgressID string `json:"egress_id"`
}

// UpdateVPNUserRequest is for updating VPN user (extend/upgrade)
type UpdateVPNUserRequest struct {
	TrafficLimit int64  `json:"traffic_limit,omitempty"` // New traffic limit in bytes
	ExtendDays   int    `json:"extend_days,omitempty"`   // Days to extend
	PlanTier     string `json:"plan_tier,omitempty"`     // New plan tier
}

// ConsumptionResponse GET /api/internal/consumption 的返回:某一笔 Apple 交易交付了没有、用了多少。
// 供 payment-service 回报 Apple 退款申请(docs/APPLE_CONSUMPTION_RESPONSE_DESIGN.md §4.2)。
// Supported=false 表示这种商品 fulfillment 答不了(如 OBox Pro 不在本服务开通),调用方不应回报。
type ConsumptionResponse struct {
	ResourceType      string     `json:"resource_type"` // otun_basic | otun_residential | obox_hosting | obox_pro
	Supported         bool       `json:"supported"`
	Delivered         bool       `json:"delivered"`
	DeliveredAt       *time.Time `json:"delivered_at,omitempty"`
	UndeliveredReason string     `json:"undelivered_reason,omitempty"` // not_provisioned | no_node | node_never_ready
	UsedBytes         int64      `json:"used_bytes"`
	LimitBytes        int64      `json:"limit_bytes"`
	UsagePercent      float64    `json:"usage_percent"`
	ActiveDays        int        `json:"active_days"`
	Detail            string     `json:"detail,omitempty"`
}
