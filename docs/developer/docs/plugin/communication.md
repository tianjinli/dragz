# 跨插件通信

在 dragz 中，**插件不能直接 import 另一个插件的 Go 包**（`scripts/check-imports.sh` 强制拦截 `plugins/foo` 引用 `plugins/bar`）。如果两个插件需要协作（例如「商城插件」支付成功后通知「会员插件」加积分），通过以下三种合规方式进行：

1. **进程内事件总线 `platform/eventbus`**（最常用，解耦发布者与订阅者）；
2. **`app.Context` 共享上下文中的平台能力**（数据库连接、Redis、WebSocket、插件启用态查询、公开配置等）；
3. **直接读写共享的平台基础表**（如 `sys_file`、`sys_notification` 等平台公共基础设施）或调用平台层暴露的服务接口（`platform/...` 包）。

本文重点讲事件总线与跨插件异步/同步协作的工程实践。

## 1. `platform/eventbus` API 参考

源码：`backend/platform/eventbus/bus.go`。这是一个**进程内（in-process）同步 pub/sub 总线**，纯内存 map + `sync.RWMutex` 实现，支持多 goroutine 并发安全使用。

### 1.1 结构定义

```go
type Event struct {
	Name    string // 事件类型名，例如 "mall.order.paid"、"member.points_changed"
	Source  string // 生产者的插件 ID（或 "platform" / "system"）
	Payload any    // 不透明载荷：官方推荐用 map[string]any 传 JSON 风格字段
}

type Handler func(ctx context.Context, ev Event) error
```

### 1.2 总线方法

```go
bus := eventbus.New() // app.Context 初始化时已自动创建：ctx.Bus = eventbus.New()

// 订阅（name 为空或 h 为 nil 静默忽略；nil 的 bus 调用也是安全 no-op）
bus.Subscribe(name string, h Handler)

// 发布（nil bus 或空 name 为 no-op；同步调用所有 handler）
err := bus.Publish(ctx, ev)
```

### 1.3 三个关键语义（务必牢记，不然会写出坑）

#### ① 同步执行（不是异步队列！）

`bus.Publish` 会在**调用者所在的 goroutine 里按注册顺序逐个调用 Handler**（在 `RLock` 下拷贝 handler 切片后立即 `RUnlock` 再遍历执行，因此 handler 内部再订阅/发布不会死锁读锁，但同步长耗时会阻塞发布者！）。

推论：
- 如果你在 `POST /api/orders/pay` 的 HTTP 请求里调 `ctx.Bus.Publish`，订阅者的执行时间**算在这次 HTTP 请求耗时里**，订阅者报错时错误会汇总进 `Publish` 的返回值（但业务是否回滚取决于你怎么处理）。
- **跨进程不共享内存**：`admin-api` 和 `jobs-runner` 是**两个不同进程**，各自有各自独立的 `ctx.Bus` 实例！在 `admin-api` 内存里 `Publish` 的事件**不会**直接触发 `jobs-runner` 进程里的 `Subscribe` 回调（两个进程间的异步协作请走 Asynq 队列或数据库轮询）。

#### ② 单个 Handler 出错不阻断其它订阅者

`Publish` 遍历所有订阅者，**某一个 Handler 返回 `err` 不会中断后续 Handler 执行**，它会继续调用剩下的 Handler，最后把所有错误用 `; ` 拼接成一个 `multiError`（单错误直接返回原错误，0 个错误返回 `nil`）返回给发布者。

#### ③ 订阅是无取消的进程级注册

`Subscribe` 返回 `void`（没有 unsubscribe handle），重复订阅同一个 Handler 会被 append 进列表调用多次。因此订阅动作应该只在 `Runner.Start`（进程生命周期内只调用一次）中做，**不要在每次 HTTP 请求或 `Start` 循环里重复 `Subscribe`**。

## 2. 在插件里实现发布与订阅的标准姿势

参考内置 `member` 插件的真实写法（`plugins/member/service.go`）：

### 2.1 订阅：通过 `Runner.Start` 挂载

在 `plugin.go` 中实现 `Start(ctx *app.Context) func()`：

```go
func (Plugin) Start(ctx *app.Context) func() {
	if ctx == nil {
		return nil // 返回 nil 表示无需在停机时额外执行清理
	}
	svc := NewService(ctx, ctx.DB)
	svc.SubscribeEvents()
	return nil
}
```

在 `service.go` 中集中声明订阅关系与事件常量：

```go
const (
	EventOrderPaid     = "mall.order.paid"
	EventOrderRefunded = "mall.order.refunded"

	// 本插件向外发布的事件名
	EventUserCreated   = "member.user_created"
	EventTenantJoined  = "member.tenant_joined"
	EventLevelChanged  = "member.level_changed"
	EventPointsChanged = "member.points_changed"
)

func (s *Service) SubscribeEvents() {
	if s.app == nil || s.app.Bus == nil {
		return
	}
	s.app.Bus.Subscribe(EventOrderPaid, s.onOrderPaid)
	s.app.Bus.Subscribe(EventOrderRefunded, s.onOrderRefunded)
}
```

### 2.2 处理接收事件：错误隔离 + 多租户事务显式处理

`member` 的注释专门说明了一个非常重要的设计原则：

> 「Eventbus 调用 handlers synchronously; they swallow their own errors so a member failure never breaks checkout or refund.」
> （Eventbus 同步调用处理器；它们吞掉自己的错误，绝不让会员模块的故障打断商城结账或退款主流程。）

**订阅方守则**：

1. **业务解耦的事件不要向上抛错炸主流程**：如果会员加积分失败，商城订单已经支付成功了，不应该因为积分加失败就让订单支付接口报错回滚（那样用户付了钱订单却提示失败）。推荐在订阅 Handler 内部 `defer recover()` 防 panic，出错时记 `logx.Errorf(...)` 持久化失败原因，并**返回 `nil`**（或用补偿任务/重试队列兜底），只把内部调用记录给 `Publish` 调用方参考（发布方自身决定忽略 `Publish` 返回的错误）。
2. **正确解析 `Payload`**：`eventbus.Payload` 类型是 `any`。官方插件之间约定用 **`map[string]any`**，数字键可能是 `uint64`、`int`、`int64` 或 JSON 反序列化来的 `float64`（如跨 RPC 转发时），务必写类型 switch 兼容转换（参考 `member/service.go` 的 `eventUint(payload, key)` 辅助函数），不要写死 `payload["tenant_id"].(uint64)` 导致类型断言 panic。
3. **自己处理 RLS 事务**：事件处理可能发生在没有 HTTP `Tenant` 事务的上下文里（例如来自后台任务或公开回调发布）。处理多租户数据时用 RLS 旁路显式开启事务，并用 payload 里带进来的 `tenant_id` 限定本次操作的租户范围：

```go
func (s *Service) onOrderPaid(ctx context.Context, ev eventbus.Event) (err error) {
	// 防御性 recover，避免订阅方 bug panic 传染给主流程调用栈
	defer func() {
		if r := recover(); r != nil {
			logx.Errorf("member: onOrderPaid panic: %v", r)
			err = nil
		}
	}()

	payload, ok := ev.Payload.(map[string]any)
	if !ok {
		return nil
	}
	tenantID := eventUint(payload, "tenant_id")
	memberUserID := eventUint(payload, "member_user_id")
	payFen := eventUint(payload, "pay_amount_fen")
	if tenantID == 0 || memberUserID == 0 || payFen == 0 {
		return nil
	}

	// 显式开启带 RLS 旁路的事务，业务 SQL 内显式带 tenant_id 条件
	return s.withTenantBypassTx(ctx, tenantID, func(txCtx context.Context) error {
		return s.applyOrderPaid(txCtx, tenantID, memberUserID, payFen)
	})
}
```

### 2.3 发布：封装统一 `publish` 方法

同样参考 `member` 的写法：判空 `Bus`、填好 `Source`（固定为自己的插件 ID，方便订阅方溯源和排查）、记日志不 panic：

```go
func (s *Service) publish(ctx context.Context, name string, payload map[string]any) {
	if s.app == nil || s.app.Bus == nil {
		return
	}
	if err := s.app.Bus.Publish(ctx, eventbus.Event{
		Name:    name,
		Source:  "member", // 自己的插件 ID
		Payload: payload,
	}); err != nil {
		// 发布方根据事件性质选择只记日志还是向上返回错误
		logx.Errorf("member: publish %s: %v", name, err)
	}
}
```

## 3. 官方内置事件清单

项目中实际使用的跨插件/领域事件名称：

### `member` 插件订阅的外部事件

| 事件名 `Name` | 发布方 | `Payload`（`map[string]any`）关键字段 | 作用 |
| --- | --- | --- | --- |
| `mall.order.paid` | 商城插件（预留契约，当前仓库未内置商城插件） | `tenant_id`、`member_user_id`、`pay_amount_fen`（分） | 会员消费获得积分与成长值 |
| `mall.order.refunded` | 商城插件 | `tenant_id`、`member_user_id`、`refund_amount_fen`（分） | 退款扣回积分 |

### `member` 插件向外发布的事件

| 事件名 | `Payload` 示例字段 | 触发时机 |
| --- | --- | --- |
| `member.user_created` | 会员用户 ID 等 | 平台会员账号创建成功 |
| `member.tenant_joined` | 租户 ID、会员 ID、等级 ID 等 | 会员加入某租户 |
| `member.level_changed` | `tenant_id`、`member_user_id`、变更后等级等 | 成长值变化触发等级调整或人工调整等级 |
| `member.points_changed` | `tenant_id`、`member_user_id`、`points_delta`、`points_after`、`growth_after` | 积分/成长值变动（人工 `adjust` 也会发，payload 见 `handlers.go` 中的 `adjust` 调用点） |

`Source` 统一为 `"member"`。其它插件想订阅这些事件扩展自己的业务（例如通知中心监听 `member.level_changed` 自动推送升级祝贺消息），只需在自己的 `Start` 中 `ctx.Bus.Subscribe("member.level_changed", ...)` 即可，零代码耦合。

## 4. 什么时候不该用 Eventbus？

事件总线只适合「松耦合、可容忍最终一致、不需要同步返回结果」的场景。以下情况请选其它机制：

| 需求场景 | 推荐方式 |
| --- | --- |
| 跨进程后台任务（HTTP 进程投递，希望 `jobs-runner` 进程执行） | **Asynq 队列**或写 `sys_scheduled_job` / 自定义任务表让 `jobs-runner` 处理（见 [定时任务全解](/backend/jobs)） |
| 实时推送浏览器通知（即使 `notice` 插件停了，底层连接也在） | 使用 `app.Context.WS` WebSocket Hub 或写核心 `sys_notification` 表（通知铃铛通过核心通道收发） |
| 需要同步查询另一个模块的数据（如校验部门是否存在） | 使用 `app.Context` 上共享的平台 Repository（例如 `ctx.Auth` 等核心 store 服务，参照 `notice` 调用 `ctx.Auth.ValidateNoticeTargets`），或在 `platform/` 下提供无插件依赖的服务接口 |
| 检查目标插件当前是否启用 | `ctx.Plugins`（`pluginstate.Runtime` 快照），先判断启用再决定推送/发事件，避免给停用插件制造脏数据 |
