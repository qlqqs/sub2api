package service

import (
	"context"
	"errors"

	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
)

type SchedulingDirectoryAccount struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	ParentAccountID *int64 `json:"parent_account_id,omitempty"`
}

type SchedulingDirectory struct {
	Groups   []policy.Group               `json:"groups"`
	Accounts []SchedulingDirectoryAccount `json:"accounts"`
}

// Use the same membership calculation as the runtime, including simple-mode
// isolation and ungrouped requests, even while the plugin is disabled.
func (m *PluginManager) SchedulingDirectory(ctx context.Context, id int64) (*SchedulingDirectory, error) {
	p, err := m.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isSchedulingControl(p) || m.control == nil {
		return nil, errors.New("插件未声明调度控制能力")
	}
	groups, accounts, err := m.control.store.Directory(ctx)
	if err != nil {
		return nil, err
	}
	directory := &SchedulingDirectory{
		Groups:   schedulingGroupMembership(groups, accounts, m.control.gateway.cfg.UsesSharedSimpleModePool()),
		Accounts: make([]SchedulingDirectoryAccount, 0, len(accounts)),
	}
	for _, a := range accounts {
		directory.Accounts = append(directory.Accounts, SchedulingDirectoryAccount{ID: a.ID, Name: a.Name, ParentAccountID: a.ParentAccountID})
	}
	return directory, nil
}
