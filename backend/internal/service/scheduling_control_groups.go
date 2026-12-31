package service

import (
	"errors"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"sync"
)

type schedulingGroupSnapshot struct {
	pluginID int64
	groups   map[int64]map[int64]policy.Patch
	faults   sync.Map // failures observed locally after the snapshot was published
}

// GroupPatch is scoped to the requested pool. All maps are immutable after publication.
func (s *SchedulingControlService) GroupPatch(groupID *int64, accountID int64) (policy.Patch, bool) {
	if s == nil {
		return policy.Patch{}, false
	}
	plan := s.groups.Load()
	if plan == nil {
		return policy.Patch{}, false
	}
	var id int64
	if groupID != nil {
		id = *groupID
	}
	p, ok := plan.groups[id][accountID]
	if ok {
		if _, fault := plan.faults.Load(accountID); fault {
			p.Schedulable = false
			p.Reason = "probing"
		}
	}
	return p, ok
}

func (s *SchedulingControlService) clearGroupPlan(pluginID int64) {
	if s == nil {
		return
	}
	if snapshot := s.groups.Load(); snapshot != nil && snapshot.pluginID == pluginID {
		s.groups.CompareAndSwap(snapshot, nil)
	}
}

// Restore only fields still owned by the controller, preserving admin edits.
func (r SchedulingControlRecord) RestoredValues(current SchedulingControlValues) SchedulingControlValues {
	if current.Schedulable == r.Applied.Schedulable {
		current.Schedulable = r.Original.Schedulable
	}
	if current.Priority == r.Applied.Priority {
		current.Priority = r.Original.Priority
	}
	if (current.LoadFactor == nil && r.Applied.LoadFactor == nil) || (current.LoadFactor != nil && r.Applied.LoadFactor != nil && *current.LoadFactor == *r.Applied.LoadFactor) {
		current.LoadFactor = r.Original.LoadFactor
	}
	return current
}

func schedulingGroupMembership(groups []policy.Group, accounts []*Account, shared bool) []policy.Group {
	groups = append([]policy.Group{{ID: 0, AccountIDs: []int64{}}}, groups...)
	index := make(map[int64]int, len(groups))
	for i := range groups {
		index[groups[i].ID] = i
		groups[i].AccountIDs = []int64{}
	}
	for _, a := range accounts {
		if shared {
			for i := range groups {
				groups[i].AccountIDs = append(groups[i].AccountIDs, a.ID)
			}
			continue
		}
		if len(a.GroupIDs) == 0 {
			groups[0].AccountIDs = append(groups[0].AccountIDs, a.ID)
			continue
		}
		for _, g := range a.GroupIDs {
			if i, ok := index[g]; ok {
				groups[i].AccountIDs = append(groups[i].AccountIDs, a.ID)
			}
		}
	}
	return groups
}

func validControlPatch(p policy.Patch) bool {
	return p.Priority >= 0 && p.Priority <= 1000 && p.LoadFactor >= 1 && p.LoadFactor <= 10000
}

func validateGroupPlan(pluginID int64, req policy.Request, plan policy.Plan) (*schedulingGroupSnapshot, error) {
	if len(plan.Groups) != len(req.Groups) || len(plan.Accounts) != 0 {
		return nil, errors.New("插件未返回完整分组计划")
	}
	groups := make(map[int64]policy.Group, len(req.Groups))
	for _, g := range req.Groups {
		groups[g.ID] = g
	}
	byID := make(map[int64]policy.Account, len(req.Accounts))
	for _, a := range req.Accounts {
		byID[a.ID] = a
	}
	result := &schedulingGroupSnapshot{pluginID: pluginID, groups: make(map[int64]map[int64]policy.Patch, len(groups))}
	for _, gp := range plan.Groups {
		g, ok := groups[gp.GroupID]
		if !ok || len(g.AccountIDs) != len(gp.Accounts) || gp.ActiveTier < 0 || gp.ActiveTier > 20 {
			return nil, errors.New("无效的分组计划")
		}
		delete(groups, gp.GroupID)
		expected := make(map[int64]bool, len(g.AccountIDs))
		for _, id := range g.AccountIDs {
			expected[id] = true
		}
		patches := make(map[int64]policy.Patch, len(expected))
		for _, p := range gp.Accounts {
			a := byID[p.ID]
			if !expected[p.ID] || !validControlPatch(p) {
				return nil, errors.New("分组计划包含无效账号设置")
			}
			delete(expected, p.ID)
			if a.MathStatus == "degraded" || a.Fault || a.Exhausted || !a.Available {
				p.Schedulable = false
			}
			patches[p.ID] = p
		}
		result.groups[g.ID] = patches
	}
	return result, nil
}

// Native scheduling is account-wide. A shared account stays enabled if any
// group permits it. Per-request group checks continue to enforce each tier.
func (s *schedulingGroupSnapshot) nativePlan(accounts []*Account) policy.Plan {
	merged := map[int64]policy.Patch{}
	for _, a := range accounts {
		merged[a.ID] = policy.Patch{ID: a.ID, Priority: a.Priority, LoadFactor: max(1, a.EffectiveLoadFactor())}
	}
	for _, group := range s.groups {
		for id, p := range group {
			if !p.Schedulable {
				continue
			}
			old := merged[id]
			if !old.Schedulable {
				merged[id] = p
				continue
			}
			old.Priority = min(old.Priority, p.Priority)
			old.LoadFactor = max(old.LoadFactor, p.LoadFactor)
			merged[id] = old
		}
	}
	result := policy.Plan{}
	for _, a := range accounts {
		result.Accounts = append(result.Accounts, merged[a.ID])
	}
	return result
}
