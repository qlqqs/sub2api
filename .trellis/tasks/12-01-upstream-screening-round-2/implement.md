# 第二轮上游维护执行记录

## 前三项

上游目标 `f53641e53`，custom HEAD `c859fa1e3`。独立候选分支 `upstream-sync/2026-12-01-round2` 基于同一 HEAD，并逐文件恢复已验证的第一轮 117 文件。第一轮候选工作区保留。第二轮本批覆盖 9 个 Go 文件，与这 117 个路径无交集。[候选指纹](verification/first-three-files.json)

| 来源 | 采用的行为及 custom 适配 |
| --- | --- |
| `5146728d2` | Claude OAuth 遇到 401 时比对实际发送的令牌与仓库中的最新凭据。账号仍可调度且令牌已轮换时，使用新令牌重放至多一次。原生 Messages、Chat Completions 和 Responses 均补上重读期间的取消检查；请求取消时释放响应体并返回，不处罚账号。 |
| `63751ea4d` | count_tokens API Key 透传按实际大小写读取头部，补默认值后再应用账号覆写。补充测试验证允许覆写 Anthropic-Version、被阻止的 Content-Type 覆写不起效、凭据经过日志脱敏。 |
| `1cae79565` | 远端哈希领先于正文时，以已下载正文的哈希作为同步依据；正文追上后停止重复下载。保持 custom 的热重载逻辑和价格表内容。 |

在第一轮生产代码上运行新增测试，分别复现了令牌轮换后请求失败、同名请求头重复和旧正文被标为最新。另在上游未经适配的 OAuth 补丁上复现重读时取消后仍重放。最终候选的四个定向测试（含子测试共 79 个）通过，取消场景覆盖三条入口的流式与非流式模式。

Go 1.27.4 全量 unit（58 个含测试包）和 integration（52 个含测试包）通过。最终 integration 复用了 45 个未受影响包的结果，服务包重新执行。隔离容器的定向 race 通过 79 项，go vet 全量通过，服务包 golangci-lint v2.14.0 为 0 issues。[验证摘要](verification/first-three-validation.json)

9 个文件已同步至 custom 工作区，并与候选逐项校验；第一轮的 117 个文件也全部匹配原指纹。custom 上重新运行定向用例通过 79 项。索引为空，尚未提交、推送或部署。本轮为后端改动，未重建镜像或重跑前端。11 项推荐中还剩 8 项，下一组按计划为 `86bae77da`、`1134f5dff` 和 `51a0e89b8`。

## 第四至六项

候选分支 `upstream-sync/2026-12-01-round2b` 从同一 custom HEAD 恢复前两批 126 个已验证文件。新增批次涉及 8 个文件，只有 `apicompat/types.go` 与第一轮重叠。该文件保留首轮 URL 图片字段，同时更新历史工具调用参数的反序列化。[修改前后指纹](verification/next-three-files.json)

| 来源 | 改动和验收 |
| --- | --- |
| `86bae77da`（部分选入） | Responses 历史工具调用现在接受对象参数。转换为 Anthropic 后，工具结果仍能匹配调用 ID。保留字符串、null 和省略字段的行为；未采用上游对数组、数字和布尔值的原文回退。旧实现的 3 个回归用例失败，移植后协议包通过 627 个测试及子测试。 |
| `1134f5dff` | 模型 Tokens/s 按有正输出且有正耗时的样本计算。真实 PostgreSQL 中，两次各输出 100 token、用时 1 秒和 4 秒的请求从 62.5 修正为 40。无有效样本返回 null；混合样本的总请求数为 5、总输出为 217。 |
| `51a0e89b8` | 后台刷新时旧账号行与 Claude 配额保留；首次加载仍显示骨架屏。手动刷新失败时提示错误并恢复交互，旧账号晚到的批量响应不覆盖新账号。修复前 2 项前端回归失败，最终两个相关测试文件全部 71 项通过。 |

全量后端 unit 和 integration 分别有 58、52 个包运行测试；两个改动包的 vet 与 lint 通过。前端全量 456 个文件、3,616 项测试全部通过，ESLint、含类型检查的生产构建、后端静态资源嵌入测试通过。8 文件已移入 custom，按最新指纹核对累计 133 个产品文件，复跑 custom 协议与 PostgreSQL 专项通过。未做浏览器 E2E、产品提交、推送或部署。[验证摘要](verification/next-three-validation.json)

第二轮已实施 6/11 项。剩余 `51e76a46c` → `6f34149c1` 的粘性会话写回应成组验证，另有 `2ee66a660`、`b62833998` 和 `a912d13e6` 需要适配。

## 最后五项

在独立候选 `upstream-sync/2026-12-01-round2c` 上叠加此前 133 个文件，联合移植 5 项。25 个改动路径中，`apicompat/types.go`、`service/auth_service.go` 和 `service/gateway_service.go` 与前批重叠。回写前校验 custom 基线，回写后两个工作区的 155 个产品文件逐项匹配。[文件指纹](verification/last-five-files.json)

| 来源 | 合入行为与验证 |
| --- | --- |
| `51e76a46c`、`6f34149c1` | Messages 已成功转发时，客户端断开后仍可在 5 秒内写回会话。Redis 原子比较当前绑定，同账号续期，其他请求的改绑保留。利润门仅将同一分组内成功写入后又转发失败的账号列为可替换；切换兜底分组后重新记录。旧版本 12 个回归场景失败，修复后使用独立 Redis 8.4 验证流式与非流式共 32 个网关场景以及 5 个仓储场景。 |
| `2ee66a660`、`b62833998` | 统一输出消息、流式分段、输出项和 completed 的序列化，保留拒绝文本、URL 引用、必需的空数组和工具搜索字段。Chat 与 Anthropic 非流式转换对每个 reasoning 项优先取摘要，为空时取 reasoning_text，并保留签名、公开模型名和用量。旧实现复现 11 个独立失败场景，修复后协议包 642 项测试及子测试、两个网关入口均通过。 |
| `a912d13e6` | 后台建普通用户与自助注册共用默认限额快照写入，显式零值保留；管理员跳过，未配置限额不建行。后台读取系统默认值，自助注册仍可按注册来源覆盖。写入失败保留用户和订阅，Wire 已重新生成。旧实现 2 项回归失败，修复后 26 个服务用例、3 个真实 PostgreSQL 返利用例及 8 个文案用例通过。 |

Go 1.27.4 全量 unit 和 integration 分别通过 58、52 个含测试包。全量 vet、golangci-lint、前端 ESLint、3,616 项前端测试、生产构建及后端静态资源嵌入通过。custom 上另行复测了四个包的专项用例以及真实 Redis、PostgreSQL 集成场景。本批未运行浏览器 E2E，未构建发布镜像。[验证摘要](verification/last-five-validation.json)

第二轮 11/11 项推荐均已移入 custom 工作区。259 项范围内完整选入 31 项、部分选入 8 项、暂缓 180 项、模型专项 23 项、跳过 17 项。索引为空，尚未提交、推送或部署。

## 本地提交与清理

两轮共 39 项（完整选入 31 项、部分选入 8 项）已在 `sub2api-custom` 提交为 `a1c1d4d86adc1989533f4296f0bc3de85f585c12`，父提交为 `c859fa1e3`。暂存区及提交中的 155 个产品文件均逐项匹配四份依次叠加的验收指纹。提交时复核了文件内容和差异范围，沿用此前测试结果。

清理前已检查四个候选工作区各自的 117、126、133、155 文件快照，索引为空，分支无独有提交。已删除本地 `upstream-sync/2026-12-01`、`-round2`、`-round2b`、`-round2c` 对应的分支与工作区。保留 `sub2api-custom` 和纯上游 `main` 镜像。未推送或部署。

## 推送记录

远端 `origin/sub2api-custom` 已从 `c859fa1e3` 快进到 `7f7215f7a`，包含 39 项上游更新的产品提交 `a1c1d4d86`。已通过 Git 远端引用和 GitHub API 核验。本次仅推送 custom 分支，未部署。

GitHub 未为该提交创建 `Custom Image` 运行。手动触发返回 HTTP 422（`Actions has been disabled for this repository.`），镜像构建未启动。

## 一号机部署

[安全扫描](https://github.com/qlqqs/sub2api/actions/runs/46661400010) 与 [Custom Image](https://github.com/qlqqs/sub2api/actions/runs/46662204653) 均通过。固定镜像 `ghcr.io/qlqqs/sub2api:custom-444594a` 的 OCI revision 为 `444594aa2b54ce1073da44f3cbdd35f8dcc43d35`，摘要为 `sha256:5d80acc2b10b27070ce928134a6f33434f71650d80c8f0f8eeee94679a0c99d9`。前端审计沿用两项 xlsx 既有例外。

2026-12-01，一号机主应用从 `91a7e363b` 更新到该镜像。14:32:33 UTC 开始停服，14:33:31 UTC 确认健康。两版之间无迁移文件变更，发布前无活动财务重算。清理本机 Go 编译缓存后，根盘可用空间从 403 MB 增至 44 GB。

备份位于 `/root/sub2api-custom/backups/pre-upstream-maintenance-20261201T143233Z`。数据库和 data 备份可读，SHA256 校验通过，旧镜像已保留。发布后 compose 和环境配置匹配备份，主应用健康、重启 0 次，其他 33 个运行容器 ID 一致。回环端口 48080 的只读检查覆盖健康、首页、Nova、17 个同源静态资源、财务页面资源及未登录接口鉴权。未执行付费业务请求。
