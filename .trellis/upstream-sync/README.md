# 上游增量维护记录

工作流入口：`../spec/guides/upstream-sync-guide.md`。

- `decisions.jsonl`：追加事件是事实来源；按 unit_sha 聚合，后续事件更新状态而不覆盖历史。
- `state.json`：当前摘要，可与事件和 Git 交叉核对。
- 最近批次见 [v0.2.33 全量合并](../tasks/12-27-upstream-full-merge/implement.md)；父任务 `../tasks/10-27-upstream-sync/`。

**审查游标仅表示范围决定覆盖，并非所有补丁已技术审查/测试。** 查看 review_depth；选择实施 scope_triage_only 项时补技术审查。selected_partial 只采用所列源提交，其余仍延期。

## 无需重复阅读的增量检查

1. 先核对 source repo、schema、source/custom 基线和最新事件序号。
2. 获取已授权的新目标后，检查旧游标是新目标祖先；否则停止。
3. 从 first-parent 新单元中剔除已有同版本有效决定的项，再加入达到重开条件的旧项。
4. 独立显示 selected 未集成、deferred、delegated_out_of_scope 队列；不能只看游标。
5. 无变化时不新增 review_decision。实际验证/移入/提交/回退用新事件关联 unit_sha。

本目录不保存凭据、原始请求/用户数据。测试报告保存在任务目录；敏感或体积大的原始 e2e 状态只留隔离本机目录，引用脱敏摘要。

## 2026-10-27 历史批次状态

- 冻结上游/本地及 origin/main：`f178e5ae32659e8901644a9f2378a0439ffa36ae`；35单元有范围决定，非全部技术审查。
- M1–M4产品提交 `b95be64f6d06a9c617b4690ac1f0d50c78366d4d`；发布revision `1fa919f68290ce11f972eca62109ce43535de966` 已推送并部署一号机sub2api-custom。
- CI 40546398450 unit/integration/lint/前端/镜像成功；生产只读健康/资源/鉴权通过，其他容器未重建。
- 保留：本机e2e **394/395、FIN-24 FAIL**；原始生产依赖审计 **exit 1**。不因发布成功抹去这些结果。
- 当前证据与后续：`../tasks/10-27-upstream-sync/verification/release-report.md`。下次从游标之后新单元及触发重开的旧项继续，不重复范围处置。

## 2026-10-31
- 审查游标/本地main=d851a3847，46个first-parent单元有范围决定；origin/main未随本批推送。
- 六项集成为5957c6000并推送custom；CI 41182664896全通过，七号机已部署同一revision，健康及限定只读验收通过。
- 本机e2e442/442；原始/策略audit及正常缓存CSP失败仍开放，不冒充全绿。
- 发布证据：`../tasks/10-31-upstream-maintenance-six/verification/release-report.md`。旧批次历史保留。

## 2026-12-01

本地 main 和范围审查游标已到 f53641e53。选入的 28 项已在 custom 工作区验证，等待提交；191 项暂缓，23 项移交模型专项，17 项跳过。[执行记录](../tasks/10-27-upstream-sync/verification/2026-12-01-execution.md)

第二轮从 191 项暂缓中重开 3 项，已验证并同步到 custom 工作区。该范围累计 31 项完整或部分选入、188 项暂缓；其中第二轮另有 8 项推荐待实施。两个批次均等待提交。[第二轮执行记录](../tasks/12-01-upstream-screening-round-2/implement.md)

第二轮第四至六项已移入 custom。当前 259 项范围内完整选入 26 项、部分选入 8 项、暂缓 185 项、模型专项 23 项、跳过 17 项。第二轮剩余 5 项推荐。[本批验证摘要](../tasks/12-01-upstream-screening-round-2/verification/next-three-validation.json)

第二轮最后 5 项已移入 custom，11 项推荐全部完成。259 项中完整选入 31 项、部分选入 8 项、暂缓 180 项、模型专项 23 项、跳过 17 项。两轮累计 155 个产品文件已核对，尚未提交、推送或部署。[最后五项验证摘要](../tasks/12-01-upstream-screening-round-2/verification/last-five-validation.json)

两轮已本地提交到 `sub2api-custom`，产品提交 `a1c1d4d86adc1989533f4296f0bc3de85f585c12` 包含经指纹复核的 155 个文件。39 项已映射到真实目标提交；4 个候选分支及其工作区已清理。未推送、未部署。[提交记录](../tasks/12-01-upstream-screening-round-2/implement.md)

## 2026-12-27

按用户选择全量合并 v0.2.33。本地 main 和下轮游标均为 `efc24fdc0`。定制分支合并提交 `cc1477f69` 覆盖上游历史。新增 262 个主线单元，重开 264 个历史单元，保留 41 个既有完整集成记录。本地验证与审计例外详见 [本轮执行记录](../tasks/12-27-upstream-full-merge/implement.md)。未推送、未部署。

2026-12-28 后续发布已完成。一号机运行 `599b77c0b`，备份已校验并保留，本轮只推送定制分支。[部署记录](../tasks/12-27-upstream-full-merge/release.md)
