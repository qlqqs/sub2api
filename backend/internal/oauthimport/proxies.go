package oauthimport

import (
	"errors"
	"fmt"
	"strings"
)

// ProxyPlan is resolved once, before enqueueing. Later failures and skipped
// accounts must not advance or recompute the allocation for the remaining rows.
type ProxyPlan struct {
	Mode        string            `json:"proxy_mode"`
	IDs         []int64           `json:"proxy_ids"`
	Assignments []ProxyAssignment `json:"proxy_assignments"`
}

type ProxyAssignment struct {
	Line    int    `json:"line"`
	Email   string `json:"email"`
	ProxyID int64  `json:"proxy_id"`
}

func AllocateProxies(rows []Entry, plan ProxyPlan) error {
	if len(rows) == 0 {
		return errors.New("请先填写账号")
	}
	assigned := make([]int64, len(rows))
	switch plan.Mode {
	case "sequential":
		if len(plan.IDs) == 0 || len(plan.IDs) > 1000 || len(plan.Assignments) > 0 {
			return errors.New("请选择自动分配的代理列表")
		}
		seen := make(map[int64]bool, len(plan.IDs))
		for _, id := range plan.IDs {
			if id <= 0 || seen[id] {
				return errors.New("代理列表包含无效或重复的代理")
			}
			seen[id] = true
		}
		for i := range rows {
			assigned[i] = plan.IDs[i%len(plan.IDs)]
		}
	case "manual":
		if len(plan.IDs) > 0 || len(plan.Assignments) != len(rows) {
			return errors.New("请为每个账号手动选择代理")
		}
		byLine := make(map[int]ProxyAssignment, len(rows))
		for _, a := range plan.Assignments {
			if _, duplicate := byLine[a.Line]; duplicate || a.Line <= 0 || a.ProxyID <= 0 {
				return errors.New("逐行代理分配无效")
			}
			byLine[a.Line] = a
		}
		for i, row := range rows {
			a, ok := byLine[row.Line]
			if !ok || !strings.EqualFold(a.Email, row.Email) {
				return fmt.Errorf("第 %d 行账号与代理分配不一致，请重新确认", row.Line)
			}
			assigned[i] = a.ProxyID
		}
	default:
		return errors.New("请选择手动分配或按顺序自动分配")
	}
	for i := range rows {
		rows[i].ProxyID = assigned[i]
	}
	return nil
}
