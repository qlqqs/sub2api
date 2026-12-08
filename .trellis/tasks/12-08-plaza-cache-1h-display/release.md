# 发布记录（2026-12-08）

## 授权与提交

用户要求「提交全部改动推送更新部署」，并要求检查通过后删除备份和无用缓存（包括本次备份和旧回退镜像）。

- 推送：`origin/sub2api-custom` 从 `cad19d276` 快进到 `970dde0c9`，无强推。
  - `a48da91bc` 模型广场不分 5m/1h 的模型不再展示 1h 缓存写入价。
  - `90f7eec28` 本任务记录。
  - `970dde0c9` 合伙人付款弹窗：备注必填，展开后滚动并聚焦（主仓库原有未提交改动；本机组件测试 5 项、vue-tsc 通过）。
- 运行 revision：`970dde0c9ca7746705e1d96e70c64acf91229a19`，原生产 revision `444594aa2`。

## CI

- [Custom Image 48006286622](https://github.com/qlqqs/sub2api/actions/runs/48006286622)：frontend-test、backend-test、backend-lint、image 四项成功。
- [Custom Security Scan 48006347383](https://github.com/qlqqs/sub2api/actions/runs/48006347383)：backend-security 成功；frontend-security 失败。
  原因是 12-01 之后新公布的依赖漏洞未列入审计例外：`dompurify` GHSA-hrxw-jjj6-2g2j，`vue-i18n` / `@intlify/core-base` / `@intlify/shared` GHSA-9qc3-h48f-7h96（均 high）。
  本次发布未改依赖，原生产镜像含相同版本，暴露面不变；依赖升级未处理，待办。
- 镜像 `ghcr.io/qlqqs/sub2api:custom-970dde0`，digest `sha256:8f5b06b4f261d2bc9ff3630af005586ba9f97b4b56038cff857c0f370f3b68d8`，拉取后核对完整 OCI revision。

## 部署

一号机即本机，仅操作 `/root/sub2api-custom` 主应用，`docker compose up -d --no-deps --pull never sub2api`。

- 前置检查：部署锁、compose 工作目录、旧 revision、服务镜像、无进行中财务重算均通过。
- 停服 07:13:28 UTC，健康 07:14:30 UTC。备份 database.dump 与 data.tar.gz 的 pg_restore 列表、tar 列表与 SHA256 校验通过。
- 其他容器名称/ID 前后一致；compose/.env SHA256 不变；schema_migrations 数量不变（本次无迁移）。
- 注意：应用端口已是 48080（旧部署脚本为 18080），本机代理环境变量需 `--noproxy`。

## 上线验证（只读）

- loopback 48080：`/health`、`/`（6 项同源资源）、`/_nova/`（11 项）200；`/api/v1/model-plaza`、财务重算、工作台、`/_chat/` 未认证 401。
- `www.qlqqx.com`、`api.qlqqx.com` `/health` 200。容器 healthy、重启 0 次，启动日志无 panic/fatal/迁移失败。
- 模型广场接口需登录，未在生产核对 1h 展示；未执行付费请求或财务操作。

## 清理（按用户要求，检查通过后执行）

- 删除 `/root/sub2api-custom/backups` 下全部 25 项（含本次 `pre-plaza-cache-1h-20261208T071327Z`）。当前无数据备份。
- 删除旧回退镜像 `custom-444594a`（`sha256:5d80acc2…`）。
- Docker 构建缓存 15.62 GB、悬空镜像 2.75 GB、Go 编译缓存约 13 GB、npm 缓存清理；pnpm store prune 无可删项。保留 Go 模块缓存。
- 删除 Orca 工作区与已合入分支 `fix/plaza-cache-1h-display`。
- 根盘可用空间 13 GB → 44 GB。
