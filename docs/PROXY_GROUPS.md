# Mapi 原生代理组与推理出口

本分支基于 Sub2API v0.2.33。管理员可以直接给 OpenAI OAuth 账号设置推理代理组，无需安装或启用任何传输插件。已分配的推理请求由主程序直接发往指定节点，即使已有插件覆盖该账号也不会把请求或节点凭据交给插件。未分配账号继续执行原有转发策略。登录、令牌刷新、额度查询、模型列表、账号测试和令牌计数保持原有路径。账号凭据、并发上限及原代理配置保持不变。

## 上线前验证

1. 在隔离环境为测试账号配置可区分的原代理和两个节点。观察实际出口，确认推理走指定节点，非推理流量继续使用原策略。
2. 交替使用两个节点，确认连接复用不会串到另一个出口。修改节点地址或认证后，确认新请求采用更新的配置。
3. 固定一个显式会话，切断该会话的节点。检查其他节点和上游的请求数，确认当前请求直接失败，没有重放。恢复后同一会话应回到原节点。
4. 核对 Responses、Chat、Messages、图片和 WebSocket 多轮请求。检查流式取消后的活跃数、响应续接、缓存用量和计费。启用 Live 时一并检查控制连接。

## 管理操作

[桌面预览](screenshots/proxy-groups.png) · [手机预览](screenshots/proxy-groups-mobile.png)　两张截图使用浏览器渲染的管理页面、简化布局和本地模拟数据。

- 管理接口为 `/api/v1/admin/proxy-groups` 和 `/api/v1/admin/inference-exits`。写操作和连通性检测需要管理员二次验证。
- 打开「代理组」，创建组并新增或导入节点。每批最多 500 行有效节点。每行一个完整地址，必须显式指定端口。示例为 `http://proxy.example:8080` 和 `socks5h://[2001:db8::1]:1080`。有认证时使用 `https://user:password@proxy.example:443`，特殊字符需 URL 编码。
- 支持 HTTP、HTTPS、SOCKS5、SOCKS5H。连通性测试复用宿主的代理探测目标，成功仅代表宿主探测通过。密码加密保存，留空保留，修改地址、端口、协议或用户名需重新填写密码或显式清除认证。节点保存请求体从审计中排除。
- 在「账号管理」的 OpenAI OAuth 账号行或批量操作栏选择「推理出口」。批量默认不修改，每次最多 5000 个账号。选择已启用且有启用节点的组，或选「沿用原代理策略」解除关联。混入不受支持的账号时，整批设置代理组会被拒绝。
- 组或节点发生并发改动时刷新后重试。停用节点保留绑定。删除节点前先停用，核对影响，明确确认重置绑定后再删除。重置将使旧响应 ID 无法续接。切组会更新目标账号的绑定范围，重复保存同一组保持绑定。

## 调度与故障

原调度先选账号。新会话在该账号所在组的启用节点中选择本账号活跃请求数最少的节点，平局按节点 ID 顺序轮询。探测不会改变启用状态、活跃数、游标或绑定。未提供明确会话标识和响应链的请求逐次均衡。提示内容、请求 ID 和 prompt_cache_key 不用作会话。

会话与响应 ID 按用户和 API Key 做摘要，并由账号的出口关联隔离。已绑定会话只使用原节点。节点停用、组停用、无启用节点、代理连接或认证失败、无法验证响应链、分配或状态查询失败时直接拒绝。流开始前返回 HTTP 503，错误标识为 `inference_exit_unavailable`。已开始的流使用对应协议的错误事件。出口故障不会触发换节点、换账号、换模型、回退原代理、直连或重放。正常上游 HTTP 业务错误仍由原有规则处理。没有配置代理组的 OpenAI OAuth 账号也会查询关联，PostgreSQL 查询失败时无法确定是否已配置，按拒绝处理。

原生推理使用按账号与节点隔离的 HTTP/1.1 连接池，防止 HTTP/2 内部自动重发。节点地址或凭据变更后，下次使用该节点时重建对应连接池。推理请求禁止自动跟随重定向。Responses WebSocket 在建立连接时检查分配，已配置的账号使用 HTTP Bridge，每轮独立分配。在原生 WebSocket 连接期间新增分配后，下一轮将被拒绝，需要重连才能切换到 Bridge。Live 通话的控制连接只允许使用创建时的节点，组或节点停用、关联失效时拒绝新建控制连接。控制连接本身不计入活跃推理数，媒体传输保持原路径。

迁移文件为 `backend/migrations/255_proxy_groups.sql`，创建 `proxy_groups`、`proxy_nodes`、`inference_exits` 和 `proxy_bindings` 四张表。该迁移面向原版数据库，未上线的插件版草稿表不在迁移范围内。多副本需共享 PostgreSQL、Redis 和宿主加密密钥。Redis 租约有效期为 3 分钟，每分钟续租，轮询游标空闲 30 天过期。请求结束、关闭或取消时释放租约。管理页活跃数是各账号的合计快照，手动刷新更新。绑定数包含显式会话和响应 ID 关联，保存在 PostgreSQL 中，独立于租约。当前没有按时间自动清理绑定，需关注表增长。解除关联、切组或显式重置会清理相应绑定。

## 开发验收

在 backend 目录运行下列测试。真实数据库测试要求专用 PostgreSQL 测试库与 Redis Unix socket。未设置两个环境变量时会跳过该项。测试会在测试库创建、删除独立 schema。集成用例通过本地 HTTP 代理模拟 HTTPS CONNECT 认证失败，验证连续两次请求都到达原绑定节点，每次只尝试一次，其他节点和账号原代理均未收到请求。

```bash
export POOL_TEST_PG='host=/path/to/test/socket port=5432 dbname=test sslmode=disable'
export POOL_TEST_REDIS='/path/to/test/redis.sock'
go test ./internal/service ./internal/repository ./internal/server/routes -run '^TestNativeProxy' -count=1 -v
```

在 frontend 目录执行 `pnpm exec vitest run src/views/admin/__tests__/ProxyGroups.spec.ts` 和 `pnpm build`。构建嵌入前端的服务器时，在前端构建完成后于 backend 目录运行 `go build -tags embed -o /tmp/sub2api-pool ./cmd/server`。

回滚前暂停相关流量，等待存量流结束，确认并清除账号推理出口后再切回旧版。旧版无法执行已有的节点绑定约束。保留新增表用于核对。
