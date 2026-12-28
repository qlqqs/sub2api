# 一号机 v0.2.33 发布与备份

本次只推送 `sub2api-custom`，只更新一号机 `/root/sub2api-custom` 的主应用。时间均为 UTC。产品合并为 `cc1477f69f1982a9c590d8e6b4c76be250fa654d`，发布版本为 `599b77c0bdb1e03dc9263601153af647e810c9db`。两者只相差合并记录。后续纯文档提交不改变运行镜像。

## 版本和流水线

- 旧运行版本 `9bd5c5952eec15e5ecd80646d35dde3e12340a1f`。原远端分支 `9df510a47` 比它多两次文档提交。
- [Custom Image](https://github.com/qlqqs/sub2api/actions/runs/52251098308) 的后端测试、静态检查、前端测试、镜像构建均成功。[Custom Security Scan](https://github.com/qlqqs/sub2api/actions/runs/52251056001) 的前后端检查均成功。前端仍使用两条 xlsx 高危告警的已有例外。
- 固定镜像 `ghcr.io/qlqqs/sub2api:custom-599b77c`，仓库摘要 `sha256:02bd0e621601edf19593def9e8b2c8c0d405b44f3d3fce39ee690d96b8c561ca`，本地镜像 ID `sha256:02bd0e621601edf19593def9e8b2c8c0d405b44f3d3fce39ee690d96b8c561ca`。拉取后和容器启动后均核对完整 OCI revision。

## 首次切换中止

08:10:35 UTC 请求停止主应用。数据库恢复、Redis 和归档校验完成后，文件系统同步返回 I/O 错误。在启动新镜像和执行迁移前中止，08:11:18 UTC 确认旧应用恢复健康，28 项只读检查通过。保留首次备份 `/root/sub2api-custom/backups/pre-full-v0.2.33-20261228T075204Z`。

复查 ext4 错误计数为 0，内核日志未发现对应磁盘报错。后续多次文件系统同步成功，逐文件 fsync 后绕过页缓存直读 14 个文件，SHA256 全部一致。首次错误原因尚未确定，后续仍需关注磁盘写入。第二次使用独立目录重新备份数据库、Redis 和数据目录，并在启动新版前完成磁盘直读和文件系统同步。

## 正式备份与恢复

备份位于一号机 `/root/sub2api-custom/backups/pre-full-v0.2.33-20261228T081241Z`，仅 root 可访问，约 0.79 GiB。保留该目录和旧镜像 `ghcr.io/qlqqs/sub2api:custom-9bd5c59`。清单 `SHA256SUMS` 的 SHA256 为 `3d39599e16a2e2dc69222ba7408c4bbbbe186b46df89d918e6954689875c4723`。

1. 导出旧镜像到 `old-image.tar.zst`，检查归档目录及校验值。在线预演 PostgreSQL 备份和断网恢复，检查 Redis 快照。
2. 核对无活动财务重算、原有 317 个迁移文件校验值一致。保存 `.env`、`docker-compose.yml`、容器和迁移清单、受影响分组的生图开关。停止主应用后重新导出 `postgres.dump`、`redis.rdb` 并归档 `data.tar.zst`。
3. 对正式数据库备份执行 pg_restore 全量读取并在无网络的临时 PostgreSQL 18 容器内实际还原，校验 317 条迁移记录。Redis 快照通过 redis-check-rdb，数据目录通过完整解压和文件列表检查。发布前后均校验 SHA256SUMS。
4. 回退时可将已保留的旧镜像重新标为本机 custom-latest，仅重建 sub2api 服务。若需恢复数据库，先保全发布后的新增数据并单独确认恢复范围。正式切换后未回退。

## 第二次切换与验收

| 步骤 | UTC |
| --- | --- |
| 请求停止主应用 | 2026-12-28T08:12:54Z |
| 主应用已停止 | 2026-12-28T08:13:06Z |
| 备份验证完成 | 2026-12-28T08:13:36Z |
| 新主应用已启动 | 2026-12-28T08:13:38Z |
| 确认健康及迁移 | 2026-12-28T08:13:44Z |
| 复核 | 2026-12-28T08:14:00Z |

从请求停止到确认健康共 50 秒。原 Compose 文件和环境配置未改动，其他 35 个运行容器 ID 一致。12 个新增迁移已执行，329 个迁移文件名和校验值全部匹配，新增 usage_logs 索引有效。上游迁移 246 将一个现有 Gemini 分组的生图开关由关闭改为开启。旧状态保存在备份目录的 `image-settings.before`。

主应用 healthy，重启 0 次，启动日志未发现 panic、fatal 或迁移失败。发布后 28 项只读检查通过，包括回环健康、首页及 6 个资源、Nova 及 11 个资源、未登录鉴权和 www.qlqqx.com、api.qlqqx.com 两个公网健康端点。未执行真实付费请求、财务写入或登录态端到端测试。[验收摘要](release-verification.json)
