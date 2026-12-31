package service

import "context"

const PoolMathStatusExtraKey = "pool_math_status"

func (a *Account) poolMathDegraded() bool {
	return a != nil && a.IsOpenAIOAuth() && a.Extra[PoolMathStatusExtraKey] == "degraded"
}

// Keep plugin decisions on the request's account copy. The same snapshot can
// serve concurrent requests in groups with different active tiers and weights.
func (s *SchedulingControlService) groupCandidate(groupID *int64, a *Account) *Account {
	if a == nil {
		return nil
	}
	patch, managed := s.GroupPatch(groupID, a.ID)
	if !managed {
		return a
	}
	// Math-based admission belongs to an enabled controller that manages this group.
	// Historical check results must not gate native scheduling when it is disabled.
	if !patch.Schedulable || a.poolMathDegraded() {
		return nil
	}
	candidate := *a
	candidate.Priority = patch.Priority
	candidate.LoadFactor = &patch.LoadFactor
	return &candidate
}

// Reuse unmodified lists. Once a patch applies, keep every group-local change
// off the backing array that was returned by the scheduler or repository.
func (s *SchedulingControlService) groupCandidates(groupID *int64, accounts []Account) []Account {
	var filtered []Account
	for i := range accounts {
		account := &accounts[i]
		candidate := s.groupCandidate(groupID, account)
		if filtered == nil {
			if candidate == account {
				continue
			}
			filtered = make([]Account, i, len(accounts))
			copy(filtered, accounts[:i])
		}
		if candidate != nil {
			filtered = append(filtered, *candidate)
		}
	}
	if filtered == nil {
		return accounts
	}
	return filtered
}

func (s *SchedulingControlService) hydrateCandidate(ctx context.Context, snapshots *SchedulerSnapshotService, groupID *int64, a *Account) (*Account, error) {
	account, err := snapshots.hydrateSelectedAccount(ctx, groupID, a)
	if err != nil || account == nil {
		return account, err
	}
	if candidate := s.groupCandidate(groupID, account); candidate != nil {
		return candidate, nil
	}
	return nil, ErrNoAvailableAccounts
}
