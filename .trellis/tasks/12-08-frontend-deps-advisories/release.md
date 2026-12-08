# 前端依赖漏洞修复发布

2026-12-08，一号机主应用 `sub2api-custom`。

## 改动

| 包 | 原版本 | 新版本 | 公告 |
|---|---|---|---|
| dompurify（直接依赖及 `@lobehub/ui` 传递，overrides 同步提至 3.5.0） | 3.4.17 | 3.5.0 | GHSA-hrxw-jjj6-2g2j |
| vue-i18n、@intlify/core-base、@intlify/shared、@intlify/message-compiler | 11.4.16 | 11.4.23 | GHSA-9qc3-h48f-7h96 |

选用已含修复且发布满两周的版本（dompurify 3.5.1、vue-i18n 11.4.24 及以上发布不足两周）。提交 `9bd5c5952`，仅改 `frontend/package.json` 与 `frontend/pnpm-lock.yaml`。

## 验证

- 本地：`pnpm audit --prod --audit-level=high` + `tools/check_pnpm_audit_exceptions.py` 通过（剩余高危仅 xlsx 两项既有例外）；`vue-tsc --noEmit`；vitest 456 文件 / 3616 用例；生产构建；`--frozen-lockfile` 安装。lint 未跑（未涉及 lint 依赖）。
- CI：Custom Image `48015187896` 四个 job 全部成功；Custom Security Scan `48015230235` 前后端均成功。

## 部署

- 镜像 `ghcr.io/qlqqs/sub2api:custom-9bd5c59`，digest `sha256:a0841db212b1abe5f578c1d0cd71a6cd5e3bc32c0fb801fa087539e0ce5db6b2`，revision 标签核对一致。
- 08:17:08Z 停服，08:18:10Z 健康。
- 备份 `/root/sub2api-custom/backups/pre-deps-advisories-20261208T081708Z`（数据库 dump 与 data 归档校验通过），按用户约定保留。
- 其他容器 ID 不变，compose/.env 不变，无新迁移。

## 上线检查（只读）

- 本机：`/health`、`/`（6 个资源）、`/_nova/`（11 个资源）200；模型广场、财务、工作台、`/_chat/` 未登录 401。
- 公网：`www.qlqqx.com`、`api.qlqqx.com` 健康检查 200。
- 重启 0 次，部署后日志无 panic/fatal/迁移失败。
