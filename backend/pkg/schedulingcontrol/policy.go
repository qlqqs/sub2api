// Package schedulingcontrol defines the versioned scheduling control contract.
// A controller changes account settings. The host remains the request scheduler.
package schedulingcontrol

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const Capability = "openai.oauth.scheduling_control.v1"

// GroupProtocol is advertised in GetInfo by runtimes that accept grouped plans.
const GroupProtocol = "openai.oauth.scheduling_control.groups.v1"
const Version = "0.2.0"
const PluginID = "pool.tier-scheduler"

type Tier struct {
	Name       string  `json:"name"`
	AccountIDs []int64 `json:"account_ids"`
}
type Config struct {
	GroupTiers   map[int64]map[int64]int `json:"group_tiers"`
	Tiers        []Tier                  `json:"tiers"`
	ProbeSeconds int                     `json:"probe_seconds"`
	ProbeModel   string                  `json:"probe_model"`
	PriorityStep int                     `json:"priority_step"`
	WeightBoost  int                     `json:"weight_boost"`
}

func Parse(raw []byte) (Config, error) {
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, err
	}
	if c.ProbeSeconds == 0 {
		c.ProbeSeconds = 60
	}
	if c.PriorityStep == 0 {
		c.PriorityStep = 10
	}
	if c.WeightBoost == 0 {
		c.WeightBoost = 2
	}
	c.ProbeModel = strings.TrimSpace(c.ProbeModel)
	if c.ProbeSeconds < 30 || c.ProbeSeconds > 3600 {
		return c, errors.New("恢复探测间隔必须为 30–3600 秒")
	}
	if c.PriorityStep < 1 || c.PriorityStep > 100 {
		return c, errors.New("优先级步长必须为 1–100")
	}
	if c.WeightBoost < 1 || c.WeightBoost > 10 {
		return c, errors.New("负载因子增强倍数必须为 1–10")
	}
	if len(c.ProbeModel) > 200 {
		return c, errors.New("探测模型名称过长")
	}
	if len(c.Tiers) > 20 {
		return c, errors.New("最多配置 20 个层级")
	}
	if c.GroupTiers != nil && len(c.Tiers) > 0 {
		return c, errors.New("不能同时配置全局层级和分组层级")
	}
	for groupID, overrides := range c.GroupTiers {
		if groupID < 0 {
			return c, errors.New("分组 ID 无效")
		}
		for accountID, tier := range overrides {
			if accountID <= 0 || tier < 1 || tier > 20 {
				return c, errors.New("分组账号层级必须为 1–20")
			}
		}
	}
	seen := map[int64]bool{}
	for i := range c.Tiers {
		t := &c.Tiers[i]
		t.Name = strings.TrimSpace(t.Name)
		if t.Name == "" || len(t.Name) > 100 || len(t.AccountIDs) == 0 {
			return c, errors.New("每层需要名称和至少一个账号")
		}
		for _, id := range t.AccountIDs {
			if id <= 0 || seen[id] {
				return c, errors.New("账号必须有效且不能重复分配")
			}
			seen[id] = true
		}
	}
	if len(seen) > 200 {
		return c, errors.New("最多接管 200 个账号")
	}
	return c, nil
}
func (c Config) IDs() []int64 {
	ids := []int64{}
	for _, t := range c.Tiers {
		ids = append(ids, t.AccountIDs...)
	}
	return ids
}

type Group struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	AccountIDs []int64 `json:"account_ids"`
}
type Account struct {
	Name           string   `json:"name,omitempty"`
	MathStatus     string   `json:"math_status"`
	ID             int64    `json:"id"`
	Exhausted      bool     `json:"exhausted"`
	Available      bool     `json:"available"`
	Fault          bool     `json:"fault"`
	TTFT           *float64 `json:"ttft_ms,omitempty"`
	BasePriority   int      `json:"base_priority"`
	BaseLoadFactor int      `json:"base_load_factor"`
}
type Request struct {
	Groups   []Group   `json:"groups,omitempty"`
	Config   Config    `json:"config"`
	Accounts []Account `json:"accounts"`
}
type Patch struct {
	ID          int64  `json:"id"`
	Schedulable bool   `json:"schedulable"`
	Priority    int    `json:"priority"`
	LoadFactor  int    `json:"load_factor"`
	Reason      string `json:"reason"`
}
type GroupPlan struct {
	GroupID    int64   `json:"group_id"`
	ActiveTier int     `json:"active_tier"` // 1-based, zero when none.
	Accounts   []Patch `json:"accounts"`
}
type Plan struct {
	Groups     []GroupPlan `json:"groups,omitempty"`
	ActiveTier int         `json:"active_tier"` // -1 means all tiers exhausted or unconfigured.
	Accounts   []Patch     `json:"accounts"`
}

func Evaluate(req Request) (Plan, error) {
	raw, err := json.Marshal(req.Config)
	if err != nil {
		return Plan{}, err
	}
	cfg, err := Parse(raw)
	if err != nil {
		return Plan{}, err
	}
	byID := map[int64]Account{}
	for _, a := range req.Accounts {
		if _, exists := byID[a.ID]; exists {
			return Plan{}, errors.New("重复账号快照")
		}
		if a.TTFT != nil && (math.IsNaN(*a.TTFT) || math.IsInf(*a.TTFT, 0) || *a.TTFT <= 0) {
			return Plan{}, errors.New("首字延迟样本无效")
		}
		byID[a.ID] = a
	}
	if req.Groups == nil {
		return evaluateTiers(cfg, cfg.Tiers, byID)
	}
	plan := Plan{ActiveTier: -1, Groups: make([]GroupPlan, 0, len(req.Groups))}
	for _, group := range req.Groups {
		tiers := make([]Tier, 20)
		for _, id := range group.AccountIDs {
			tier := cfg.GroupTiers[group.ID][id]
			if tier == 0 {
				tier = 1
			}
			tiers[tier-1].AccountIDs = append(tiers[tier-1].AccountIDs, id)
		}
		result, err := evaluateTiers(cfg, tiers, byID)
		if err != nil {
			return Plan{}, err
		}
		plan.Groups = append(plan.Groups, GroupPlan{GroupID: group.ID, ActiveTier: result.ActiveTier + 1, Accounts: result.Accounts})
	}
	return plan, nil
}

func evaluateTiers(cfg Config, tiers []Tier, byID map[int64]Account) (Plan, error) {
	plan := Plan{ActiveTier: -1, Accounts: []Patch{}}
	for tierIndex, tier := range tiers {
		allExhausted := true
		for _, id := range tier.AccountIDs {
			a, ok := byID[id]
			if !ok {
				return Plan{}, fmt.Errorf("账号 %d 快照缺失", id)
			}
			if !a.Exhausted && a.MathStatus != "degraded" {
				allExhausted = false
			}
		}
		if !allExhausted && plan.ActiveTier < 0 {
			plan.ActiveTier = tierIndex
		}
	}
	for tierIndex, tier := range tiers {
		ranked := append([]int64(nil), tier.AccountIDs...)
		sort.SliceStable(ranked, func(i, j int) bool {
			a, b := byID[ranked[i]], byID[ranked[j]]
			// Unsampled accounts keep equal default preference, allowing native load
			// balancing to collect samples without synthetic traffic.
			if a.TTFT == nil || b.TTFT == nil {
				if a.TTFT == nil && b.TTFT == nil {
					return a.ID < b.ID
				}
				return a.TTFT == nil
			}
			if *a.TTFT != *b.TTFT {
				return *a.TTFT < *b.TTFT
			}
			return a.ID < b.ID
		})
		rank := 0
		var last *float64
		for _, id := range ranked {
			a := byID[id]
			if a.TTFT != nil && last != nil && *a.TTFT > *last {
				rank++
			}
			if a.TTFT != nil {
				last = a.TTFT
			}
			reason := "standby"
			enabled := tierIndex == plan.ActiveTier && !a.Exhausted && a.Available && !a.Fault && a.MathStatus != "degraded"
			if tierIndex == plan.ActiveTier {
				reason = "active"
			}
			if a.MathStatus == "degraded" {
				reason = "math_degraded"
			} else if a.Exhausted {
				reason = "quota_exhausted"
			} else if a.Fault {
				reason = "probing"
			} else if !a.Available {
				reason = "unavailable"
			}
			// All members share a rank-derived priority. Baseline values are restored
			// when control ends. Billing multiplier and concurrency are never weights.
			weight := max(1, a.BaseLoadFactor)
			if rank == 0 {
				weight = min(10000, weight*cfg.WeightBoost)
			}
			plan.Accounts = append(plan.Accounts, Patch{ID: id, Schedulable: enabled, Priority: min(1000, rank*cfg.PriorityStep), LoadFactor: weight, Reason: reason})
		}
	}
	return plan, nil
}
