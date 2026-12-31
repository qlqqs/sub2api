package schedulingcontrol

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestTierQuotaFaultAndRecovery(t *testing.T) {
	fast, slow := 200.0, 800.0
	req := Request{Config: Config{Tiers: []Tier{{Name: "first", AccountIDs: []int64{1, 2}}, {Name: "second", AccountIDs: []int64{3}}}}, Accounts: []Account{{ID: 1, Available: true, TTFT: &slow, BaseLoadFactor: 5}, {ID: 2, Available: true, TTFT: &fast, BaseLoadFactor: 5}, {ID: 3, Available: true, BaseLoadFactor: 5}}}
	check := func(active int, enabled ...int64) map[int64]Patch {
		t.Helper()
		p, err := Evaluate(req)
		require.NoError(t, err)
		require.Equal(t, active, p.ActiveTier)
		got := []int64{}
		byID := map[int64]Patch{}
		for _, a := range p.Accounts {
			byID[a.ID] = a
			if a.Schedulable {
				got = append(got, a.ID)
			}
		}
		require.ElementsMatch(t, enabled, got)
		return byID
	}
	byID := check(0, 1, 2)
	require.Less(t, byID[2].Priority, byID[1].Priority)
	require.Greater(t, byID[2].LoadFactor, byID[1].LoadFactor)
	req.Accounts[0].Fault = true
	check(0, 2)
	req.Accounts[1].Fault = true
	check(0)
	req.Accounts[0].Exhausted = true
	check(0)
	req.Accounts[1].Exhausted = true
	check(1, 3)
	req.Accounts[0].Fault = false
	req.Accounts[0].Exhausted = false
	check(0, 1)
	req.Accounts[0].Exhausted = true
	req.Accounts[2].Exhausted = true
	check(-1)
}
func TestTierUnknownLatencyAndInvalidConfiguration(t *testing.T) {
	req := Request{Config: Config{Tiers: []Tier{{Name: "first", AccountIDs: []int64{1, 2}}}}, Accounts: []Account{{ID: 1, Available: true, BaseLoadFactor: 2}, {ID: 2, Available: true, BaseLoadFactor: 2}}}
	p, err := Evaluate(req)
	require.NoError(t, err)
	require.Equal(t, p.Accounts[0].Priority, p.Accounts[1].Priority)
	req.Accounts = req.Accounts[:1]
	_, err = Evaluate(req)
	require.Error(t, err)
	for _, raw := range []string{`{"tiers":[{"name":"a","account_ids":[1,1]}]}`, `{"tiers":[{"name":"a","account_ids":[]}]}`, `{"probe_seconds":1}`, `{"weight_boost":11}`} {
		_, err := Parse([]byte(raw))
		require.Error(t, err)
	}
}

func TestGroupTierScopeAndMathStatus(t *testing.T) {
	req := Request{
		Groups:   []Group{{ID: 2, AccountIDs: []int64{1, 2}}, {ID: 3, AccountIDs: []int64{1, 2}}, {ID: 4}},
		Config:   Config{GroupTiers: map[int64]map[int64]int{2: {1: 2}, 3: {2: 3}}},
		Accounts: []Account{{ID: 1, MathStatus: "pending", Available: true}, {ID: 2, MathStatus: "normal", Available: true}},
	}
	p, err := Evaluate(req)
	require.NoError(t, err)
	require.Empty(t, p.Accounts)
	enabled := func(g GroupPlan) []int64 {
		var ids []int64
		for _, v := range g.Accounts {
			if v.Schedulable {
				ids = append(ids, v.ID)
			}
		}
		return ids
	}
	require.Equal(t, []int64{2}, enabled(p.Groups[0]))
	require.Equal(t, []int64{1}, enabled(p.Groups[1]))
	require.Empty(t, p.Groups[2].Accounts)
	req.Accounts[1].MathStatus = "degraded"
	p, err = Evaluate(req)
	require.NoError(t, err)
	require.Equal(t, []int64{1}, enabled(p.Groups[0]))
	require.Equal(t, 2, p.Groups[0].ActiveTier)
	require.Equal(t, []int64{1}, enabled(p.Groups[1]))
	req.Accounts[0].Fault = true
	p, err = Evaluate(req)
	require.NoError(t, err)
	require.Empty(t, enabled(p.Groups[0]))
	req.Accounts[1].MathStatus = "normal"
	p, err = Evaluate(req)
	require.NoError(t, err)
	require.Equal(t, []int64{2}, enabled(p.Groups[0]))
	require.Empty(t, enabled(p.Groups[1]), "native fault keeps the active tier reserved")
}
func TestRejectInvalidGroupTiers(t *testing.T) {
	for _, raw := range []string{`{"group_tiers":{"-1":{"1":1}}}`, `{"group_tiers":{"2":{"0":1}}}`, `{"group_tiers":{"2":{"1":21}}}`, `{"group_tiers":{},"tiers":[{"name":"a","account_ids":[1]}]}`} {
		_, err := Parse([]byte(raw))
		require.Error(t, err)
	}
}
