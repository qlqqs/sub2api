# MAPI 平滑发布

`release.py` 管理 MAPI 与测试站的发布状态。普通程序和内嵌前端更新使用 `hot`。Node、Chromium 或依赖变化时使用 `bluegreen`。授权脚本的依赖未变化时，可随 `hot` 版本化发布。

脚本沿用宿主程序的 Supervisor、现有 Docker Compose、数据库、Redis 和 Nginx。发布目录中的状态、备份及操作日志权限为仅当前用户可读。数据库备份和日志可能包含私密信息，请勿公开。

## 日常发布

以下命令在仓库根目录运行。脚本需要 Docker 组权限和 Python 的 PyYAML 模块。

```bash
python3 deploy/mapi-release/release.py --profile deploy/mapi-release/mapi.json status
python3 deploy/mapi-release/release.py --profile deploy/mapi-release/mapi.json hot \
  --binary /path/to/release/sub2api \
  --migrations /path/to/release/backend/migrations
```

默认 `hot` 仅替换程序文件。前端必须已经编译并嵌入程序。脚本先备份数据库和旧程序，生成可持久化的新镜像，再原子替换程序并发送 HUP。只有新进程的健康状态、进程标识和运行文件摘要均通过检查，才更新持久化镜像配置。相同程序文件直接跳过更新。

有头 OAuth 执行器需要镜像包含 `xvfb` 和 `xauth`，首次安装使用 `bluegreen`。后续 `hot --oauth-worker-dir` 会检查运行依赖，并将 `headed-browser.mjs` 纳入版本化资源。

授权脚本更新时，在 `hot` 命令中增加 `--oauth-worker-dir tools/oauth-import`。脚本会比对运行容器中的 `package.json` 和 `package-lock.json`，依赖有变化时使用完整镜像切换。依赖一致时，先写入以内容摘要命名的独立目录，再原子替换入口。已启动的任务继续使用其原有模块，新任务加载完整的新版本。新镜像同时保存对应脚本，失败回退会恢复原入口。此过程不会运行账号登录。

宿主程序默认允许旧 HTTP、SSE 和 WebSocket 请求继续运行 600 秒，超时仍可能断开。这个时间来自运行配置的 `server.graceful_reload_timeout_seconds`，本次沿用原值。无需重启数据库、Redis 或应用容器。

需要完整镜像切换时运行以下命令。镜像须事先构建并在测试站验证。

```bash
python3 deploy/mapi-release/release.py --profile deploy/mapi-release/mapi.json bluegreen \
  --image local/sub2api-pool:release-version \
  --migrations /path/to/release/backend/migrations
```

脚本在另一个本地端口启动候选容器，沿用应用配置和数据挂载。候选通过健康检查后，修改本站的 Nginx 上游并平滑加载配置，再核对域名入口的进程标识。原容器会等本轮旧 Nginx 工作进程全部退出后才停止。

同一个 Nginx 工作进程也可能持有其他站点的长连接。因此等待超过命令的 `--wait` 时间后，脚本会保留旧容器并记录为待退出，当前新版本继续服务。已安装的用户级 systemd timer 每分钟自动检查一次，也可以使用 `reap` 立即检查。仍有旧连接时不会强制关闭，也不会占用旧容器端口发布下一次完整镜像。

```bash
python3 deploy/mapi-release/release.py --profile deploy/mapi-release/mapi.json reap --wait 60
```

普通发布与双容器切换都会同步原部署目录的 `.env` 和 `docker-compose.yml`。活动服务为默认服务，旧服务放在 `retired` profile 中，镜像固定为之前的版本。容器使用自动重启策略，宿主机重启后可恢复活动版本。

上述连接保留机制面向 Nginx 域名入口。直接连接应用内部端口的客户端应迁移到域名入口。

## 失败处理

候选启动失败时保留原服务。切换后的校验失败时先将域名入口恢复到原容器，并保留可能仍有连接的候选容器。热更新失败时恢复旧程序。回退保留当前数据库，不用备份覆盖发布期间的新业务数据。

进程中断或主机掉电会保留 `pending.json`。下一次发布会提示恢复，运行以下命令完成回退后再发布。

```bash
python3 deploy/mapi-release/release.py --profile deploy/mapi-release/mapi.json recover
```

## 数据库兼容性

迁移目录必须对应本次程序。脚本检查所有已执行迁移的名称与摘要，拒绝丢失或被改写的历史迁移。

新增迁移在新旧程序并存期间必须保持兼容。先增加字段或表，再在后续版本移除旧结构，避免重命名、删除旧字段或长时间持有表锁。完成实际 SQL 兼容性审查后，可使用 `--backward-compatible-migrations`。这个参数记录发布者已经审查的事实，脚本不能证明 SQL 语义兼容。

## 测试站与验证

将 profile 替换为 `deploy/mapi-release/pooltest.json` 即可使用同一流程发布测试站。正式站与测试站的状态、备份、端口、Compose 项目和数据库分开保存。

`test_release.py` 验证锁、配置修改和连接保留。`smoke.py` 使用 `backend/cmd/release-fixture` 构建的模拟服务，验证持续请求、完整流式输出、热更新、容器切换、候选失败回退和端口再次使用。模拟服务不读取账号资料，不调用上游模型。

```bash
python3 -m unittest discover -s deploy/mapi-release -p 'test_*.py'
# 本机集成测试需要 Go 工具链、Docker 组权限及脚本中指定的本地基础镜像
sg docker -c 'python3 deploy/mapi-release/smoke.py'
```

Nginx 配置启用 `proxy_buffering off`，上游读写空闲超时为 3600 秒。该超时是两次读写之间的等待上限，不能保证无限期保留连接。

用户级 `sub2api-release-reap@mapi.timer` 和 `sub2api-release-reap@pooltest.timer` 已启用，当前用户已开启 linger，退出登录后仍会检查。检查与发布使用同一把锁，发布正在进行或存在未恢复的记录时跳过清理。

## 本次验收

2026 年 12 月 29 日完成部署流程接入。模拟发布连续 2,653 次请求零失败，热更新与容器切换期间的 SSE 输出完整，错误候选自动回退，旧端口可再次使用。原生 Supervisor 的 WebSocket 与 HTTP/2 排空测试通过。正式站仅登记状态并平滑加载代理配置，30 次健康检查零失败，应用、PostgreSQL 和 Redis 容器及业务程序保持原样。测试站同版本容器切换的 55 次检查零失败，当前活动服务和端口以各站点的 `state.json` 为准。验证记录位于 `/home/qlqq/workspace/work/mapi-release/verification.json`。
