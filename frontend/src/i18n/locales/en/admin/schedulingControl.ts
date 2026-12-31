export default {
  "schedulingControl": {
    "description": "Control account scheduling by tier and prefer lower recent time to first token through priority and load factor. The native scheduler continues to select requests.",
    "scope": "Only selected OpenAI OAuth parent accounts are managed. Other accounts retain their settings. Disabling restores owned fields while preserving later manual changes.",
    "probeSeconds": "Recovery probe interval (seconds)",
    "probeModel": "Recovery probe model",
    "defaultModel": "Use the native account test default",
    "priorityStep": "Priority step",
    "weightBoost": "Fastest account load factor boost",
    "probeHint": "Actual upstream HTTP 502/503 disables the account and starts recovery probes using account tests. Probes make small model requests. Native handling applies to 429. Only quota exhaustion across the tier activates the next tier.",
    "tier": "Tier {n}",
    "up": "Move up",
    "down": "Move down",
    "chooseAccount": "Search and select an account",
    "addTier": "Add tier",
    "account": "Account",
    "priority": "Priority",
    "loadFactor": "Load factor",
    "noActive": "No active tier",
    "activeTier": "Active tier is {n}",
    "reasons": {
      "active": "Scheduling enabled",
      "standby": "Standby tier",
      "quota_exhausted": "Quota exhausted",
      "probing": "Recovery probing",
      "unavailable": "Unavailable under native checks",
      "math_degraded": "Failed math check"
    },
    "groupScope": "Each group has independent account tiers, starting at tier 1. The plugin uses the existing account scheduling switch, priority and weight. The global switch stays on while any group permits the account, and turns off when all groups stop it. A manual pause is preserved.",
    "group": "Group",
    "ungrouped": "Ungrouped",
    "tierLabel": "Tier",
    "accountTier": "Tier for {name}",
    "emptyGroup": "This group has no eligible OpenAI OAuth accounts.",
    "useGroups": "Switch to per-group tiers (start each group at tier 1)",
    "groupProbeHint": "Upstream 502/503 responses trigger recovery probes. Each probe makes a small model request. A group advances when every account in the current tier has exhausted its quota or failed a math check."
  }
}
