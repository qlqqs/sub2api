export default {
  "schedulingControl": {
    "description": "按层级开关账号调度，层内根据近期首字延迟调整优先级和负载因子，实际请求继续由原版算法调度。",
    "scope": "只接管选入层级的 OpenAI OAuth 主账号，其他账号保持原配置。停用插件会恢复其接管前的调度字段，保留后续手动修改。",
    "probeSeconds": "恢复探测间隔（秒）",
    "probeModel": "恢复探测模型",
    "defaultModel": "使用原版账号测试的默认模型",
    "priorityStep": "优先级步长",
    "weightBoost": "最快账号负载因子增强倍数",
    "probeHint": "上游实际返回 502/503 后关闭该账号调度，并使用现有账号测试进行恢复探测。探测会产生少量模型请求。429 沿用原版处理。仅整层额度耗尽才开启下一层。",
    "tier": "第 {n} 层",
    "up": "上移",
    "down": "下移",
    "chooseAccount": "搜索并选择账号",
    "addTier": "添加层级",
    "account": "账号",
    "priority": "优先级",
    "loadFactor": "负载因子",
    "noActive": "没有活动层级",
    "activeTier": "当前活动层级为第 {n} 层",
    "reasons": {
      "active": "调度开启",
      "standby": "后备层级",
      "quota_exhausted": "额度耗尽",
      "probing": "故障恢复探测中",
      "unavailable": "原版判定不可用",
      "math_degraded": "数学检测异常"
    },
    "groupScope": "各分组独立设置账号层级，默认第 1 层。插件复用账号管理的调度开关、优先级和权重。全部所属分组都停用时关闭账号开关，任一分组允许时保持开启。手动关闭的账号不会被插件自动开启。",
    "group": "分组",
    "ungrouped": "无分组",
    "tierLabel": "层级",
    "accountTier": "{name} 的层级",
    "emptyGroup": "本组没有可接管的 OpenAI OAuth 账号。",
    "useGroups": "改为分组配置（各组从第 1 层开始）",
    "groupProbeHint": "上游返回 502/503 时进行恢复探测。每次探测会调用上游模型。本组当前层的每个账号均额度耗尽或数学检测异常时，启用下一层。"
  }
}
