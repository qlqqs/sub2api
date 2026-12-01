# 2026-12-01 上游主线范围清单

按 `d851a3847..f53641e53` 的第一父顺序排列，每个合并节点只计一次。类别表示首先由哪条业务链路评估。源摘要取自 Git 提交。

“可应用”和“需适配”是单个第一父差异在 `c859fa1e3` 的 `git apply --check` 结果，分别对应退出码 0 和 1。空白项只做了范围分类。联合应用、依赖完整性和运行测试留待候选验证。

| 顺序 | 来源 | 审查方向 | 单补丁检查 | 源摘要 |
| ---: | --- | --- | --- | --- |
| 1 | `4a4a83ee5` #8476 | 可选功能与行为调整 | 需适配 | 完善管理员 API Key 权限并新增需确认的全权兼容模式 |
| 2 | `45b51a8ac` #8465 | 供应商专属兼容与配额 |  | fix(grok): normalize delegated message input for Responses |
| 3 | `ccc2c161b` #8503 | 供应商专属兼容与配额 |  | fix(kimi): use short cooldown for concurrency-limit 403 |
| 4 | `393167ea9` #8436 | 管理界面与工作台 | 可应用 | fix(usage): 用户导出 CSV 每页取 1000 条，遇面板限流 429 按 Retry-After 等待后重试 |
| 5 | `e320a1500` #8318 | 供应商专属兼容与配额 |  | fix(antigravity): neutralize stale system identities on forwarding |
| 6 | `ee74473e0` #8499 | 流式转发与协议转换 |  | fix(openai): 透传放行空 instructions，响应回显按客户端原值还原 |
| 7 | `6f92090d7` #8462 | 模型、定价与目录 |  | feat(openai): 生图账号按 1K/2K/4K 尺寸档位分流 |
| 8 | `b9d6ff5ca` #8504 | 可选功能与行为调整 |  | feat(auth): 注册邮箱精确黑名单，保存时可批量禁用命中的已注册用户 |
| 9 | `e353c8322` | 发布、文档及回退 |  | chore: update sponsors |
| 10 | `251094436` | 发布、文档及回退 |  | chore: update sponsors |
| 11 | `876b96d20` | 发布、文档及回退 |  | chore: update sponsors |
| 12 | `503617a82` #8484 | 工具链与入口防护 | 需适配 | fix(backend): bound gateway resources and background work |
| 13 | `8e92c892b` #8495 | 模型、定价与目录 |  | fix: GPT-5.5已不提供服务，默认导出模型改为GPT5.6-SOL |
| 14 | `25608d216` | 发布、文档及回退 |  | chore: update sponsors |
| 15 | `9432aa05f` #8549 | 可选功能与行为调整 |  | fix(openai): 按已屏蔽前缀长度精确匹配 cyber transcript，修复长会话误拦 (#8519) |
| 16 | `c5ca149a3` #8543 | 账号、OAuth 与故障恢复 |  | feat(openai): allow disabling transport error cooldown |
| 17 | `0eee80ba8` #8518 | 性能与后台资源 |  | perf(gateway): reduce JSON copies and repeated request parsing |
| 18 | `e6c19082f` | 发布、文档及回退 |  | chore: update sponsors |
| 19 | `b62833998` #8563 | 流式转发与协议转换 |  | fix(apicompat): preserve buffered reasoning content |
| 20 | `2ee66a660` #8429 | 流式转发与协议转换 |  | fix(responses): preserve message content fields in completed responses |
| 21 | `c70ef412e` #8531 | 供应商专属兼容与配额 |  | fix(antigravity): 账号测试发送管理员输入的提示词并允许模型作答 / Account test sends the admin's prompt and lets the model answer |
| 22 | `c86645c3b` #8521 | 供应商专属兼容与配额 |  | fix(antigravity): INTERNAL 500 只冷却出错的图像模型，账号惩罚档位可配置 / Scope INTERNAL 500 penalties to image models; configurable account tiers |
| 23 | `1209e71e6` #8437 | 流式转发与协议转换 |  | fix(openai): let error passthrough rules override the built-in body-limit 413 |
| 24 | `9aaa72cab` #8430 | 供应商专属兼容与配额 |  | fix(gemini): preserve tool media in native function responses |
| 25 | `0ff31d7a9` #8557 | 模型、定价与目录 |  | fix(openai): 打通 GPT Image 2.6 原生图片链路 |
| 26 | `72c2acdcb` #8457 | 工具链与入口防护 | 需适配 | fix(gateway): report request body read timeouts as 408 and log read failures |
| 27 | `3c46c1283` #8522 | 可选功能与行为调整 |  | feat(antigravity): 按配额分组显示真实的 5 小时与每周窗口 / Show each quota group's real 5-hour and weekly window |
| 28 | `66ea4d311` #8553 | 账号、OAuth 与故障恢复 |  | fix(anthropic): preserve setup-token weekly usage without 5h limits |
| 29 | `52c83021e` #8441 | 供应商专属兼容与配额 |  | fix(antigravity): preserve direct Gemini streaming responses |
| 30 | `38029f3d2` #8432 | 供应商专属兼容与配额 |  | fix(openai): omit response_format from GPT Image account tests |
| 31 | `e479d5d24` #8445 | 账号、OAuth 与故障恢复 |  | fix(openai): skip responses probe when routing mode is forced |
| 32 | `ec5ee14ca` #8520 | 流式转发与协议转换 |  | fix(openai-ws): record first token time for every passthrough turn |
| 33 | `a2f7c12cd` #8464 | 流式转发与协议转换 |  | fix(openai): apply Codex fingerprint convergence in the WebSocket HTTP bridge so multi-turn requests hit the prompt cache |
| 34 | `c0a3ce60b` #8471 | 账号、OAuth 与故障恢复 | 需适配 | fix(auth): stop reporting client disconnects and malformed keys as 500 |
| 35 | `2fcd47aa1` #8409 | 供应商专属兼容与配额 |  | fix(antigravity): Gemini 原生请求的 responseJsonSchema 改写为 responseSchema |
| 36 | `2c93aea9f` #8420 | 供应商专属兼容与配额 |  | fix(anthropic): omit beta query for Cloudflare REST messages |
| 37 | `d22e0724d` #8380 | 管理界面与工作台 |  | fix(frontend): improve Codex image and live-search exports |
| 38 | `dab829a4e` #8365 | 模型、定价与目录 |  | fix(openai): complete GPT-6.1 Terra Codex metadata, validation and billing |
| 39 | `6b4b37db4` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.20 [skip ci] |
| 40 | `d7c050538` #8610 | 工具链与入口防护 | 需适配 | fix(gateway): auto-size request body memory budget from the memory limit |
| 41 | `8e649dd65` #8607 | 发布、文档及回退 |  | docs(images): explain upstream output format mismatches |
| 42 | `27ef2a713` #8603 | 性能与后台资源 |  | test(openai): isolate orphan precheck allocation test |
| 43 | `8ca1a613e` #8590 | 可选功能与行为调整 |  | feat(antigravity): 用量格子加查询按钮，强制查询跳过缓存 / Query button for antigravity usage; force skips the cache |
| 44 | `ee58c0013` #8606 | 计费、退款与用量归属 |  | fix(openai): preserve cache-write TTLs in usage and billing |
| 45 | `722bbf6db` #8381 | 模型、定价与目录 |  | fix: correct Sonnet 5.5 cache read fallback pricing |
| 46 | `1cae79565` #8384 | 计费、退款与用量归属 | 可应用 | fix(pricing): retry sync after catalog hash mismatch |
| 47 | `d216e4215` #8634 | 模型、定价与目录 |  | fix(pricing): add Claude Fable and Mythos 5.2 fallback rates |
| 48 | `2fd34acc1` #8564 | 流式转发与协议转换 |  | fix(openai): stop native WS later-turn first-frame replay |
| 49 | `9725718e1` #8358 | 流式转发与协议转换 |  | fix(openai-ws): reconnect pooled OAuth sockets before search activation |
| 50 | `32d0576ed` #8565 | 流式转发与协议转换 |  | fix(openai-ws): follow the TTFT mode for WebSocket first token |
| 51 | `fc9d81138` #8576 | 流式转发与协议转换 |  | fix(openai): keep Codex metadata events retry-safe |
| 52 | `6e128ba40` #8579 | 账号、OAuth 与故障恢复 |  | fix(openai): honor explicit model cooldowns for capacity errors |
| 53 | `aa56a4606` #8585 | 流式转发与协议转换 |  | fix(apicompat): preserve sealed function call metadata |
| 54 | `73e75a18d` #8386 | 流式转发与协议转换 |  | fix(apicompat): skip foreign CC Switch reasoning envelopes |
| 55 | `f7ddfb823` #8589 | 流式转发与协议转换 |  | fix(openai): stabilize Responses session seeds across tool loops |
| 56 | `9de6dd766` #8385 | 流式转发与协议转换 |  | fix(gateway): honor account error policies in compatibility paths |
| 57 | `350c80044` #8584 | 供应商专属兼容与配额 |  | fix(gemini): 兼容入口非流式响应不再把思考摘要混入正文 |
| 58 | `6f6b54d31` #8621 | 供应商专属兼容与配额 |  | fix(antigravity): keep parallel tool functionResponses contiguous before media |
| 59 | `968c1022e` #8568 | 供应商专属兼容与配额 |  | fix(antigravity): isolate Pro Argon quota cooldowns |
| 60 | `d18e1dff6` #8566 | 计费、退款与用量归属 | 可应用 | fix(payment): configure EasyPay refund success codes per instance |
| 61 | `b455228b4` #8631 | 调度与登录会话 | 可应用 | fix(scheduling): release acquired slot when account hydration fails |
| 62 | `efdc399ec` #8637 | 调度与登录会话 | 可应用 | fix(auth): consume refresh tokens atomically during rotation |
| 63 | `5fe13c3c4` #8161 | 流式转发与协议转换 |  | fix(openai): apply mappings to synthesized reasoning effort |
| 64 | `a87083659` #8346 | 性能与后台资源 |  | perf(keys): API 密钥列表不再等待 30 天用量统计，并为其加覆盖索引 |
| 65 | `51a0e89b8` #8581 | 管理界面与工作台 | 可应用 | fix(accounts): retain rows and quota values while refreshing |
| 66 | `48b11bf74` #8642 | 计费、退款与用量归属 |  | fix(payment): support up to 6 decimals for balance recharge multiplier |
| 67 | `41e4a6b10` #8367 | 可选功能与行为调整 |  | feat(settings): 系统设置保存按钮改为底部吸附浮标 |
| 68 | `b045db4a4` #8622 | 流式转发与协议转换 |  | fix(openai): normalize Codex Desktop page context before tool validation |
| 69 | `e6981f0ff` #8379 | 流式转发与协议转换 |  | fix(openai): preserve native Codex image error statuses |
| 70 | `2cc43fdef` #8575 | 工具链与入口防护 |  | fix(openai): reject invalid UTF-8 Responses bodies |
| 71 | `e2c981219` #8357 | 性能与后台资源 |  | fix(securityaudit): 审计任务入队后立即唤醒本进程 worker |
| 72 | `10ba8f9b4` #8639 | 模型、定价与目录 |  | feat: add Claude Fable 5.2 and Mythos 5.2 support |
| 73 | `6dd5a045b` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.21 [skip ci] |
| 74 | `530c5e3a4` | 发布、文档及回退 |  | chore: update sponsors |
| 75 | `e3151c520` #8767 | 工具链与入口防护 | 需适配 | chore(ci): bump Go toolchain to 1.27.4 for GO-2026-6859 |
| 76 | `a81a345a1` #8644 | 账号、OAuth 与故障恢复 |  | fix(usage): read Fable weekly quotas from scoped limits |
| 77 | `d7d45924e` #8649 | 计费、退款与用量归属 | 可应用 | fix(payment): make Alipay refund request id stable across retries |
| 78 | `314de5d0c` #8651 | 计费、退款与用量归属 | 需适配 | fix(billing): scope RPM override to the group it belongs to |
| 79 | `83a1f5dbe` #8653 | 性能与后台资源 |  | perf(gateway): skip JSON decode for forwarded Anthropic stream events |
| 80 | `0c641e5ed` #8659 | 计费、退款与用量归属 | 可应用 | fix(billing): make group rate/RPM sync transactional |
| 81 | `980ddd942` #8662 | 供应商专属兼容与配额 |  | fix(gemini): 兼容入口 chat 请求转发 response_format 结构化输出 |
| 82 | `a6e02a37a` #8664 | 流式转发与协议转换 |  | fix(openai): keep Codex forks on their parent's prompt cache key |
| 83 | `41c567b38` #8667 | 性能与后台资源 |  | perf(gateway): trim per-request JSON work on the Anthropic request path |
| 84 | `8da038854` #8673 | 供应商专属兼容与配额 |  | fix(antigravity): stream Gemini compat thoughts and anchor pre-content timeout after headers |
| 85 | `0ebc8b2fd` #8675 | 供应商专属兼容与配额 |  | fix(bedrock): 按错误语义区分封号、用例缺失、限流与内容过滤，流中断保留 usage |
| 86 | `bd3a878ef` #8678 | 可选功能与行为调整 |  | fix: allow disabling concurrency wait pings |
| 87 | `89fce5446` #8682 | 流式转发与协议转换 |  | fix(apicompat): retain encrypted function call content |
| 88 | `910d4d86b` #8684 | 账号、OAuth 与故障恢复 | 可应用 | fix(auth): 登录回填 email 身份失败时不再 panic |
| 89 | `fde504e34` #8693 | 计费、退款与用量归属 |  | fix(usage): 分组日汇总重建与保留期清理不阻塞 usage_logs 写入 |
| 90 | `2df3dbcfb` #8698 | 账号、OAuth 与故障恢复 |  | fix(usage): advance five-hour window start on active quota sync |
| 91 | `0b473ad60` #8703 | 流式转发与协议转换 |  | fix(apicompat): send mid-conversation system messages to Responses as developer |
| 92 | `90eb1744d` #8723 | 账号、OAuth 与故障恢复 |  | fix(anthropic): keep weekly usage readings across 5h rollovers |
| 93 | `51e76a46c` #8726 | 账号、OAuth 与故障恢复 |  | fix(gateway): retain sticky writes after client disconnects |
| 94 | `32e428389` #8727 | 计费、退款与用量归属 |  | fix(usage): retain native Anthropic response observations |
| 95 | `a38ffc305` #8728 | 计费、退款与用量归属 |  | fix(usage): retain response models through Chat fallbacks |
| 96 | `c6d9d48f9` #8729 | 账号、OAuth 与故障恢复 | 可应用 | fix(scheduler): recover snapshot accounts after cooldown expiry |
| 97 | `eb25511c7` #8735 | 性能与后台资源 |  | perf(openai): avoid repeated full-body copies during OAuth metadata cleanup |
| 98 | `472ea5752` #8736 | 账号、OAuth 与故障恢复 |  | fix(accounts): reject wildcard model whitelist entries |
| 99 | `5146728d2` #8737 | 账号、OAuth 与故障恢复 | 可应用 | fix(claude): recover requests after concurrent token rotation |
| 100 | `d7ae0544e` #8738 | 管理界面与工作台 |  | fix(cn-quota): refresh usage cells with account snapshots |
| 101 | `c782537ee` #8739 | 流式转发与协议转换 |  | fix(gateway): enforce effort policies on Anthropic compatibility routes |
| 102 | `0563176a5` #8740 | 管理界面与工作台 |  | fix(accounts): keep Gemini usage bars visible during refetch |
| 103 | `e54a18654` #8741 | 账号、OAuth 与故障恢复 |  | fix(gateway): record native Anthropic endpoints on error paths |
| 104 | `6fd905f30` #8742 | 流式转发与协议转换 |  | fix(gateway): preserve message output config with per-turn beta |
| 105 | `6247d33eb` #8743 | 计费、退款与用量归属 |  | test(billing): make peak-rate usage tests independent of wall clock |
| 106 | `8a585c914` #8745 | 计费、退款与用量归属 |  | fix(gateway): record Anthropic response models in compatibility routes |
| 107 | `e16a349eb` #8754 | 流式转发与协议转换 |  | fix(codex): preserve and normalize additional_tools IDs |
| 108 | `3b5310c5d` #8757 | 模型、定价与目录 |  | fix(claude): default account tests to claude-sonnet-4-6 |
| 109 | `202740441` #8759 | 供应商专属兼容与配额 |  | fix(antigravity): match schema items to the selected type |
| 110 | `4763569af` #8761 | 流式转发与协议转换 |  | fix(apicompat): default json_schema strict=false when converting CC to Responses |
| 111 | `56848016c` #8763 | 供应商专属兼容与配额 |  | fix(kimi): 解析新套餐月度额度并清理缺席窗口快照 |
| 112 | `d31a87a4e` #8769 | 流式转发与协议转换 |  | fix(openai): normalize additional Codex context on HTTP Responses |
| 113 | `c7df3b693` #8775 | 管理界面与工作台 | 需适配 | fix(web): stop caching settings-injected HTML |
| 114 | `4cebc098c` #8779 | 账号、OAuth 与故障恢复 |  | fix(ratelimit): lift Anthropic Fable model limit when the 7d_oi window recovers |
| 115 | `1d585c94f` #8786 | 流式转发与协议转换 |  | fix(gateway): keep client metadata.user_id in Chat Completions to Anthropic |
| 116 | `63751ea4d` #8788 | 流式转发与协议转换 |  | fix(gateway): stop duplicating headers on count_tokens passthrough |
| 117 | `97957edd9` #8790 | 供应商专属兼容与配额 |  | fix(websearch): honor account mode on every channel-toggle platform |
| 118 | `470c02b39` #8796 | 流式转发与协议转换 |  | fix(gateway): restore public model in composite-routed responses |
| 119 | `857ab9508` #8798 | 计费、退款与用量归属 |  | fix(pricing): check remote hash in background at startup |
| 120 | `119b04f94` #8800 | 账号、OAuth 与故障恢复 |  | fix(upstream): detect dead upstream connections in about 30s |
| 121 | `568db32f2` #8806 | 计费、退款与用量归属 | 需适配 | fix(usage): 按账户筛选时模型与端点分布的实际扣费不再替换为账号成本 |
| 122 | `9750f8e03` #8808 | 流式转发与协议转换 |  | fix(openai): fall back to memory when first-output spool creation fails |
| 123 | `1ca302abf` #8811 | 流式转发与协议转换 |  | fix(openai): fail over Messages bridge errors before first content |
| 124 | `101c2462d` #8813 | 流式转发与协议转换 |  | fix(openai): forward upstream keepalive events before first output |
| 125 | `992ac6330` #8814 | 流式转发与协议转换 |  | fix(openai): apply account side effects to stream errors after output on compat paths |
| 126 | `f2eaed31c` #8825 | 模型、定价与目录 |  | fix(pricing): honor explicit DeepSeek token price overrides |
| 127 | `4f3f91631` #8826 | 供应商专属兼容与配额 |  | fix(antigravity): keepalive 后空流释放会话粘性账号 / Release the sticky account after a committed empty compat stream |
| 128 | `46b879265` #8828 | 供应商专属兼容与配额 |  | fix(gemini): separate same-name parallel tool calls in streams |
| 129 | `6b7cbc63b` #8837 | 调度与登录会话 | 可应用 | fix(scheduler): keep openai_capabilities in the scheduler metadata projection so Seedance accounts stay schedulable |
| 130 | `d70676756` #8840 | 供应商专属兼容与配额 |  | fix(channels): persist Bedrock compatibility as a boolean |
| 131 | `1cf7eb48c` #8746 | 模型、定价与目录 |  | feat(gemini): 补齐 Gemini 4 Hydrogen 计费 |
| 132 | `f242a6ea2` #8827 | 模型、定价与目录 |  | feat(gemini): Vertex 账号支持 us/eu 多区域端点，并按实际请求区域计价 |
| 133 | `04503e001` #8822 | 供应商专属兼容与配额 |  | fix(gemini): 原生请求按稳定前缀生成粘性会话哈希，换号按上游实际用量计费 |
| 134 | `b140d5db8` #8816 | 性能与后台资源 |  | perf: 同一用户的扣费按用户通道合并结算，请求体热点路径改用零拷贝读取 |
| 135 | `8ed701382` #8833 | 性能与后台资源 |  | perf(scheduler): 调度快照加载与数据库回源按 bucket 合并，减少大分组选号的整组复制 |
| 136 | `03c17491b` #8661 | 模型、定价与目录 |  | feat(gemini): add Gemini 4 Carbon support |
| 137 | `4328510f2` #8834 | 供应商专属兼容与配额 |  | fix(grok): keep xAI server-side search calls out of tool calls |
| 138 | `7a19bbef7` #8748 | 可选功能与行为调整 |  | feat(openai): optionally filter passthrough accounts by model |
| 139 | `f8d891d6f` #8724 | 流式转发与协议转换 |  | fix(gateway): emit SSE errors after queue keepalives |
| 140 | `3e8e3254d` #8772 | 流式转发与协议转换 |  | fix(openai): drop tool schema patterns Python re rejects |
| 141 | `7e4c614bc` #8669 | 供应商专属兼容与配额 |  | fix(grok): preserve upstream media error messages and codes |
| 142 | `ef2920300` #8747 | 账号、OAuth 与故障恢复 |  | fix(openai): preserve quota freshness when refresh fails |
| 143 | `9cd1a1eb2` | 发布、文档及回退 |  | chore: update sponsors |
| 144 | `8b13851ac` #8812 | 模型、定价与目录 |  | feat(groups): 分组支持强制 OpenAI Ultra Fast 档位 |
| 145 | `b0fa9f3e6` #7540 | 模型、定价与目录 |  | fix(billing): 为硅基流动 Qwen3-Embedding/Reranker 系列补兜底定价 |
| 146 | `15871f904` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.22 [skip ci] |
| 147 | `a4d3103cd` #8906 | 模型、定价与目录 |  | feat(openai): 接入 GPT-6.2 Sol 和 Astra |
| 148 | `45632495f` #8904 | 性能与后台资源 |  | perf(openai): DeepSeek reasoning 占位与 Ollama Cloud reasoning 回填改为单遍改写请求体 |
| 149 | `69d2fae91` #8903 | 性能与后台资源 |  | perf(openai): 原生 Chat Completions 流式透传在等待上游前才 flush |
| 150 | `4e10912b4` #8598 | 性能与后台资源 |  | test(billing): reuse rate resolver and isolate heap checks |
| 151 | `9e9ca6fe9` #8914 | 模型、定价与目录 |  | fix(channels): support configurable Ultra Fast pricing |
| 152 | `19d4cb222` #8577 | 流式转发与协议转换 | 可应用 | fix(openai): enforce stream idle deadlines and pre-output failover |
| 153 | `2354c7828` #8174 | 计费、退款与用量归属 | 需适配 | Preserve Anthropic cache creation TTL details |
| 154 | `5af9afb58` #8920 | 流式转发与协议转换 | 需适配 | fix(openai): bound pre-output idle failover to the first-output switch budget |
| 155 | `2af3f1e15` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.23 [skip ci] |
| 156 | `16b53b60a` #8982 | 账号、OAuth 与故障恢复 |  | fix(openai): stop alpha/search tool-level 403s from benching OAuth accounts |
| 157 | `c38a534be` #8671 | 账号、OAuth 与故障恢复 | 可应用 | fix(openai): protect rotated oauth credentials from enrichment timeout and race conditions |
| 158 | `302700192` #8794 | 可选功能与行为调整 |  | feat(gateway): write Claude Code compaction requests at 5m cache TTL |
| 159 | `fb60f0417` #8801 | 可选功能与行为调整 |  | feat(websearch): add Exa as a web search emulation provider |
| 160 | `d36670a04` #8803 | 可选功能与行为调整 |  | feat(apicompat): return web_search sources in web_search_tool_result blocks |
| 161 | `135aff88e` #8804 | 流式转发与协议转换 |  | fix(apicompat): map ToolSearch to native tool_search for Codex OAuth |
| 162 | `600e1e188` #8820 | 流式转发与协议转换 |  | fix(openai): rebuild empty buffered output from done items |
| 163 | `84a293056` #8845 | 性能与后台资源 |  | perf(scheduler): omit expanded groups from account cache |
| 164 | `29d9fe2ad` #8858 | 账号、OAuth 与故障恢复 |  | fix(accounts): refresh Claude and Gemini usage snapshots |
| 165 | `3ad84e133` #8859 | 模型、定价与目录 |  | fix(composite): adapt thinking to the Claude 5.5 model a route rewrites to |
| 166 | `998d1c8e2` #8862 | 性能与后台资源 |  | perf(gateway): skip the cache_control TTL walk when no 1h breakpoint exists |
| 167 | `9cf9921eb` #8864 | 计费、退款与用量归属 |  | fix(grok): bill search calls from xAI usage success counts |
| 168 | `50c802c51` #8866 | 性能与后台资源 |  | perf(openai): stop re-validating the same body when classifying image intent |
| 169 | `a437224cd` #8868 | 性能与后台资源 |  | perf(gateway): parse the request body once instead of eight times |
| 170 | `67b2df8d9` #8870 | 性能与后台资源 |  | perf(openai): stop copying the whole input array when stripping namespaces |
| 171 | `356cdccbe` #8872 | 性能与后台资源 |  | perf(openai): stop walking every request body in the tool-schema sanitizer |
| 172 | `fb7d8fc7b` #8875 | 性能与后台资源 |  | fix(openai): stop pinning large request bodies after the handler |
| 173 | `490af330d` #8883 | 模型、定价与目录 |  | fix(anthropic): expose metadata-backed long-context models |
| 174 | `fe2d953f5` #8893 | 账号、OAuth 与故障恢复 |  | fix(openai): skip foreign-vendor models on ChatGPT OAuth accounts, passthrough included |
| 175 | `6eb32ab44` #8899 | 可选功能与行为调整 |  | fix(accounts): preserve model filters during bulk passthrough edits |
| 176 | `88ff563f7` #8900 | 可选功能与行为调整 |  | feat(accounts): estimate Claude OAuth and setup-token window costs |
| 177 | `2f49048cb` #8902 | 可选功能与行为调整 |  | feat(frontend): warn on frequent manual token refreshes |
| 178 | `69237d2eb` #8911 | 供应商专属兼容与配额 |  | fix(accounts): omit temperature from account tests for models that reject it |
| 179 | `a912d13e6` #8918 | 账号、OAuth 与故障恢复 | 需适配 | fix(admin): 后台创建用户初始化默认平台限额 |
| 180 | `16b67d9af` #8923 | 供应商专属兼容与配额 |  | fix(gemini): keep trailing parts out of the final tool-result turn |
| 181 | `a64189740` #8929 | 流式转发与协议转换 |  | fix(openai): preserve VS Code IDE context in HTTP Responses |
| 182 | `fe1f2b6d7` #8931 | 计费、退款与用量归属 |  | fix(usage): record per-turn Responses reasoning effort |
| 183 | `320695ae7` #8932 | 模型、定价与目录 |  | fix(codex): preserve native audio input capabilities |
| 184 | `1134f5dff` #8937 | 管理界面与工作台 |  | fix(ops): 按累计请求耗时计算模型平均 Tokens/秒 |
| 185 | `50dc3141e` #8943 | 供应商专属兼容与配额 |  | fix(gateway): 补齐 DeepSeek Anthropic 工具续接历史缺失的 thinking 块 |
| 186 | `55898028a` #8946 | 供应商专属兼容与配额 |  | fix(antigravity): preserve upstream Gemini SSE comment frames |
| 187 | `c03fc529b` #8962 | 供应商专属兼容与配额 |  | fix(grok): accept five edit sources and preserve validation errors |
| 188 | `ba5ddded9` #8963 | 流式转发与协议转换 |  | fix(gateway): preserve stop sequences and Kimi tool definitions across protocol conversions |
| 189 | `58659ec57` #8968 | 流式转发与协议转换 |  | fix(openai): fail over upstream request timeouts |
| 190 | `cdf3af4b8` #8972 | 供应商专属兼容与配额 |  | fix(typesafe): apply account model mapping to System One |
| 191 | `242556f97` #8973 | 供应商专属兼容与配额 |  | fix(antigravity): 一个请求的裸 429 最多冷却一个账号 / A bare 429 cools at most one account per request |
| 192 | `1eea0d750` #8976 | 可选功能与行为调整 |  | feat(model-plaza): add copy button for model IDs |
| 193 | `eb9143956` #8979 | 供应商专属兼容与配额 |  | fix(antigravity): query quota from the account's forward endpoint |
| 194 | `62cebadf5` #8886 | 流式转发与协议转换 |  | fix(openai): keep relayed image usage on a single SSE data line |
| 195 | `5c2982a81` | 工具链与入口防护 | 需适配 | fix(gateway): reject request bodies whose duplicate fields disagree |
| 196 | `328db26f4` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.24 [skip ci] |
| 197 | `4d4433df0` #9008 | 可选功能与行为调整 |  | feat(accounts): 支持从上游分组同步账号名称与备注 |
| 198 | `00c51f07d` #9045 | 流式转发与协议转换 |  | fix(openai): preserve invalid_encrypted_content and apply error passthrough rules in passthrough mode |
| 199 | `348997267` #9052 | 可选功能与行为调整 |  | feat(accounts): 请求头覆写支持身份上报变量 |
| 200 | `0f6671457` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.25 [skip ci] |
| 201 | `4ecec232d` #8860 | 供应商专属兼容与配额 |  | fix(accounts): refetch Gemini usage when the account's quota tier changes |
| 202 | `e3eb96c0b` #8994 | 流式转发与协议转换 |  | fix(openai): normalize standalone terminal context |
| 203 | `ddc855a51` #8995 | 可选功能与行为调整 |  | fix(ops): show requester in request error details |
| 204 | `6f34149c1` #9004 | 账号、OAuth 与故障恢复 | 需适配 | fix(gateway): do not overwrite a sticky rebind after a long forward |
| 205 | `d081e563f` #9012 | 流式转发与协议转换 | 需适配 | fix(gateway): restore tool names split across stream deltas |
| 206 | `a55adce0a` #9034 | 账号、OAuth 与故障恢复 |  | fix(openai): recover sooner after transport reachability failures |
| 207 | `62b3fa1aa` #9046 | 供应商专属兼容与配额 |  | fix(ratelimit): 智谱平台过载 429 改用秒级冷却 |
| 208 | `8ace90b8d` #9060 | 供应商专属兼容与配额 |  | fix(gemini): preserve stream usage after empty metadata |
| 209 | `f3ea22ec9` #9064 | 可选功能与行为调整 |  | feat(accounts): 在账号今日统计和用量趋势中展示上游错误次数 |
| 210 | `be8dfee8b` #9069 | 管理界面与工作台 |  | fix(accounts): show proxy account counts in account dialogs |
| 211 | `2c5325ace` #9076 | 可选功能与行为调整 |  | feat(antigravity): let upstream choose Gemini stream summaries |
| 212 | `3dd9a2495` #9079 | 供应商专属兼容与配额 |  | fix(antigravity): handle versionless system identity openers |
| 213 | `e55f9db05` #9080 | 性能与后台资源 |  | fix(moderation): allocate async moderation queue on demand |
| 214 | `bb7fb85cd` #9081 | 流式转发与协议转换 | 可应用 | fix(openai): account SSE keepalive bytes across failover attempts |
| 215 | `ab00fef98` #9084 | 模型、定价与目录 |  | fix(codex): include Command Code image capabilities in model catalogs |
| 216 | `821701e45` #9085 | 可选功能与行为调整 |  | fix(opencode): 上游 User-Agent 版本更新至 1.19.6 并支持环境变量覆盖 |
| 217 | `7b2a5f5d4` #9087 | 管理界面与工作台 |  | fix(frontend): keep help tooltips aligned after scrolling |
| 218 | `164d7056e` #9088 | 可选功能与行为调整 |  | feat(proxy): 代理列表显示出口 IP 与最后检测时间 |
| 219 | `3db575364` #9093 | 可选功能与行为调整 |  | feat(openai): let API-key accounts opt into reasoning_content on raw Chat Completions |
| 220 | `76d8d976d` #9095 | 供应商专属兼容与配额 |  | fix(openai): default DeepSeek effort to high in the Anthropic bridge |
| 221 | `eef63ee7c` #9099 | 可选功能与行为调整 |  | feat(channel): 渠道支持向用户显示实际响应模型 |
| 222 | `81ce8356d` #9094 | 模型、定价与目录 |  | feat(codex): let accounts declare image-input models |
| 223 | `8ac5f4de7` #8987 | 供应商专属兼容与配额 |  | fix(antigravity): honor final retry reset when cooling models |
| 224 | `ca236afc8` #9001 | 供应商专属兼容与配额 |  | fix(antigravity): skip SSE comment keepalives for js-genai < 1.32 (Gemini CLI) |
| 225 | `07c52fe25` #9005 | 性能与后台资源 |  | test(gateway): measure signed-history allocations in a child process |
| 226 | `3273ae991` #9027 | 可选功能与行为调整 |  | fix(frontend): theme the MCP consent dropdowns with the common Select |
| 227 | `8feae1b49` #9042 | 可选功能与行为调整 |  | feat(usage): add toggleable username column to admin usage table and export |
| 228 | `187d8e5bb` #9049 | 计费、退款与用量归属 |  | fix(gateway): report Anthropic thinking_tokens as reasoning_tokens |
| 229 | `212f5e5dc` #9105 | 供应商专属兼容与配额 |  | fix(antigravity): honor group mcp_xml_inject in Claude transform options |
| 230 | `dedeb65c1` #9107 | 模型、定价与目录 |  | feat(openai): 同步 Codex v0.172.0 内置基础提示词并补齐 5.6/6.0 模板 |
| 231 | `96148ee93` #9117 | 可选功能与行为调整 |  | fix(risk-control): 生图安全系统拒绝纳入风控中心（仅留证） |
| 232 | `e38f8ad78` #9118 | 管理界面与工作台 |  | fix(accounts): 代理下拉框右侧显示账号数并在打开弹窗时刷新 |
| 233 | `2b47d8a36` #7672 | 发布、文档及回退 |  | fix(update): 在线更新强制校验 checksum，缺失时拒绝安装 |
| 234 | `eaf4521e7` #8217 | 流式转发与协议转换 |  | fix(responses): include model in compact failure events |
| 235 | `18f8813da` #8245 | 供应商专属兼容与配额 |  | fix(accounts): show local Antigravity usage statistics |
| 236 | `6215b9fe5` #8246 | 供应商专属兼容与配额 |  | fix(antigravity): keep parallel tool results contiguous across notices |
| 237 | `6e537028d` #8254 | 管理界面与工作台 |  | fix(frontend): keep long quota labels clear of progress bars |
| 238 | `1d65de5ca` #8295 | 流式转发与协议转换 |  | fix(openai): fail over Sol/Terra tool requests on Chat-only accounts |
| 239 | `25a65452f` #8312 | 流式转发与协议转换 | 可应用 | fix(apicompat): preserve Anthropic URL image sources |
| 240 | `f7e0191ac` #8355 | 模型、定价与目录 |  | fix(kimi): add K3.1 Pro routing, Codex reasoning and default pricing |
| 241 | `7c6cbda97` #8596 | 供应商专属兼容与配额 |  | test(grok): synchronize free-quota refresh tests |
| 242 | `affdc20c0` #8705 | 性能与后台资源 | 需适配 | fix(gateway): 减少长会话请求的内存分配与持有 |
| 243 | `d3ae7a17a` #8756 | 流式转发与协议转换 |  | test(openai): synchronize WebSocket TTFT fixtures |
| 244 | `a2df5a86e` #8839 | 供应商专属兼容与配额 |  | test(antigravity): stabilize repeated pre-content keepalives |
| 245 | `aaec3887d` #8843 | 账号、OAuth 与故障恢复 |  | test(oauth): make late refresh deadline deterministic |
| 246 | `8aa4d3928` #9115 | 计费、退款与用量归属 |  | fix: sample Claude usage on chat completions |
| 247 | `4233cc3d8` #9121 | 可选功能与行为调整 | 可应用 | fix(moderation): moderate Anthropic URL image sources |
| 248 | `099818d16` #8244 | 供应商专属兼容与配额 |  | fix(antigravity): preserve fractional quota utilization |
| 249 | `8fbc09675` #8704 | 管理界面与工作台 |  | fix(frontend): keep info tooltips inside the viewport on mobile |
| 250 | `60793b1bd` #9124 | 流式转发与协议转换 | 可应用 | fix(apicompat): Chat→Responses 流在 length 截断时以 response.incomplete 收尾 |
| 251 | `5b2498bac` #9125 | 计费、退款与用量归属 | 需适配 | fix(gateway): 原生 Anthropic 流保留 message_start 已上报的 output_tokens |
| 252 | `2eaf0e645` #9126 | 账号、OAuth 与故障恢复 | 可应用 | fix(auth): 第三方首登建号表单不再按全局邮箱验证开关隐藏验证码 |
| 253 | `a23366801` #9127 | 供应商专属兼容与配额 |  | fix(antigravity): QUOTA_EXHAUSTED 429 立即冷却并切换账号，不再同号退避重试 |
| 254 | `86bae77da` #9129 | 流式转发与协议转换 |  | fix(apicompat): ResponsesInputItem.Arguments 兼容 JSON 对象格式 / Accept JSON object arguments in ResponsesInputItem |
| 255 | `8d5b3fda3` #9130 | 流式转发与协议转换 |  | fix(apicompat): 合并紧跟在 tool_call 后的 assistant 文本消息 / Merge assistant commentary after tool calls |
| 256 | `122cda989` #9131 | 流式转发与协议转换 | 可应用 | fix(apicompat): 无 index 的并行 tool_calls 不再合并为同一项 / Keep index-less parallel tool calls separate |
| 257 | `cd3a99843` #9132 | 供应商专属兼容与配额 |  | fix(openai): 为发往 AI Studio 的历史 tool_calls 补齐 Gemini thought_signature / Add Gemini thought signatures to AI Studio tool-call history |
| 258 | `9494105c7` #7672 | 发布、文档及回退 |  | 回退 #7672 在线更新强制 checksum 校验 |
| 259 | `f53641e53` | 发布、文档及回退 |  | chore: sync VERSION to 0.2.26 [skip ci] |
