# 模型广场：不分 5m/1h 的模型不展示 1h 缓存写入价

## 现象

模型广场 gemini-4-carbon：本站价显示「写入 ¥3.20 (1h ¥3.20)」，官方参考价只显示「写入 $4.00」。

## 原因

- 官方价 `lookupOfficialPricing`（`backend/internal/service/model_plaza_service.go`）仅在 `mp.SupportsCacheBreakdown` 时给出 `CacheWrite1hPrice`。
- 本站价来自 `ResolveContextPricingSchedule` 阶梯表。`probeContextTier`（`backend/internal/service/billing_context_schedule.go`）无条件用
  `{CacheCreationTokens:n, CacheCreation1hTokens:n}` 探针 1h 价。模型不分档时计费把 1h token 按聚合写入价收取
  （`billing_service.go` 缓存写入计算），探针得到与写入价相同的非零值，于是展示了无意义的 `(1h ¥x)`。
- 多档模型的官方阶梯（`plazaIntervalsFromTiers`）同样受影响。

## 要求

- 阶梯表某档的 `CacheWrite1h`：仅当该档实际计费采用 5m/1h 分档（生效定价 `SupportsCacheBreakdown=true`，
  含渠道/区间配置 1h 价自动开启分档、模型策略等所有计费链路的结果）时给出；否则为 nil。
- 判定必须与扣费同源，不得在展示层另写一套规则。
- 分档模型（Claude 等）及渠道显式配置 1h 价的展示保持不变；扣费不变。
- 前端无需改动（已按 `cache_write_1h_price != null` 判断）。

## 验收

- gemini 类不分档模型：本站价与官方价阶梯/平价均无 1h。
- 分档模型：1h 价照常展示且数值不变。
- 渠道对不分档模型显式配置 1h 价：展示该 1h 价。
