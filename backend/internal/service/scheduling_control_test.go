package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"github.com/stretchr/testify/require"
)

func TestSchedulingControlQuotaRequiresEvidence(t *testing.T) {
	now := time.Now()
	a := &Account{Extra: map[string]any{"codex_5h_used_percent": 100, "codex_usage_updated_at": now.Format(time.RFC3339), "codex_5h_reset_at": now.Add(time.Hour).Format(time.RFC3339)}}
	require.True(t, schedulingControlExhausted(a, now))
	a.Extra["codex_5h_reset_at"] = now.Add(-time.Minute).Format(time.RFC3339)
	require.False(t, schedulingControlExhausted(a, now))
	a.Extra = map[string]any{}
	until := now.Add(time.Hour)
	a.RateLimitResetAt = &until
	require.False(t, schedulingControlExhausted(a, now), "429 alone must not exhaust a tier")
	a.TempUnschedulableUntil = &until
	a.TempUnschedulableReason = BuildAccountSchedulingThresholdReason("threshold")
	require.True(t, schedulingControlExhausted(a, now))
}
func TestSchedulingControlProbeRequiresCompletion(t *testing.T) {
	for _, body := range []string{"", `data: {"type":"content","text":"partial"}`, `data: {"type":"test_complete","success":false}`, "data: {\"type\":\"test_complete\",\"success\":true}\ndata: {\"type\":\"error\",\"error\":\"failed\"}"} {
		require.False(t, schedulingControlProbeSucceeded(body))
	}
	require.True(t, schedulingControlProbeSucceeded(`data: {"type":"test_complete","success":true}`))
}
func TestSchedulingControlRuntime(t *testing.T) {
	binary := os.Getenv("POOL_CONTROL_BINARY")
	if binary == "" {
		t.Skip("set POOL_CONTROL_BINARY to the locally built plugin")
	}
	contents, err := os.ReadFile(binary)
	require.NoError(t, err)
	sum := sha256.Sum256(contents)
	p := &PluginInstallation{ID: 77, PluginKey: policy.PluginID, Version: policy.Version, BinaryPath: binary, BinarySHA256: hex.EncodeToString(sum[:]), Manifest: PluginManifest{Capabilities: []PluginCapability{{ID: policy.Capability, Platform: "openai", AccountType: "oauth"}}}}
	runtime, err := startPluginRuntime(t.Context(), p, 10*time.Second, t.TempDir(), nil)
	require.NoError(t, err)
	defer runtime.kill()
	cfg := policy.Config{Tiers: []policy.Tier{{Name: "one", AccountIDs: []int64{1}}, {Name: "two", AccountIDs: []int64{2}}}}
	req := policy.Request{Config: cfg, Accounts: []policy.Account{{ID: 1, Available: true}, {ID: 2, Available: true}}}
	raw, err := json.Marshal(req)
	require.NoError(t, err)
	result, err := pluginv1.PlanScheduling(t.Context(), runtime.controlConn, raw)
	require.NoError(t, err)
	var plan policy.Plan
	require.NoError(t, json.Unmarshal(result, &plan))
	require.Equal(t, 0, plan.ActiveTier)
	require.True(t, runtime.groupControl)
	req.Config.Tiers = nil
	req.Groups = []policy.Group{{ID: 5, AccountIDs: []int64{1, 2}}, {ID: 7, AccountIDs: []int64{1, 2}}, {ID: 8}}
	req.Config.GroupTiers = map[int64]map[int64]int{5: {1: 2}, 7: {2: 3}}
	req.Accounts[1].MathStatus = "degraded"
	raw, err = json.Marshal(req)
	require.NoError(t, err)
	result, err = pluginv1.PlanScheduling(t.Context(), runtime.controlConn, raw)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(result, &plan))
	require.Len(t, plan.Groups, 3)
	require.Equal(t, 2, plan.Groups[0].ActiveTier)
	require.Equal(t, 1, plan.Groups[1].ActiveTier)
	require.Empty(t, plan.Groups[2].Accounts)
	m := &PluginManager{runtimes: map[int64]*pluginRuntime{}}
	m.publishRuntimeLocked(p, runtime)
	require.False(t, m.ShouldRouteOpenAIOAuth(&Account{ID: 1, Platform: "openai", Type: "oauth"}))
	require.Empty(t, m.detachAllRuntimes(), "transport cleanup must retain control runtime")
	require.Same(t, runtime, m.runtimes[p.ID])
}

func TestSchedulingControlSignedPackage(t *testing.T) {
	path := os.Getenv("POOL_CONTROL_PACKAGE")
	publicPath := os.Getenv("POOL_CONTROL_PUBLIC_KEY")
	if path == "" || publicPath == "" {
		t.Skip("set POOL_CONTROL_PACKAGE and POOL_CONTROL_PUBLIC_KEY")
	}
	public, err := os.ReadFile(publicPath)
	require.NoError(t, err)
	cfg := testPluginConfig(t.TempDir(), false)
	cfg.Plugins.TrustedPublishers = map[string]string{"pool-tier-scheduler-v1": strings.TrimSpace(string(public))}
	installer := NewPluginPackageInstaller(cfg, PluginHostInfo{Version: "0.2.33"})
	file, err := os.Open(path)
	require.NoError(t, err)
	defer file.Close()
	installed, err := installer.Install(t.Context(), file, nil)
	require.NoError(t, err)
	require.Equal(t, PluginSignatureTrusted, installed.SignatureStatus)
	require.Equal(t, policy.PluginID, installed.PluginKey)
	require.True(t, isSchedulingControl(installed))
}

func TestSchedulingControlChecksGroupPlan(t *testing.T) {
	req := policy.Request{
		Accounts: []policy.Account{{ID: 4, Available: true, MathStatus: "degraded"}, {ID: 5, Available: true, MathStatus: "pending"}},
		Groups:   []policy.Group{{ID: 10, AccountIDs: []int64{4, 5}}, {ID: 11}},
	}
	p, err := policy.Evaluate(req)
	require.NoError(t, err)
	p.Groups[0].Accounts[0].Schedulable = true // An untrusted plugin attempts to re-enable a degraded account.
	snapshot, err := validateGroupPlan(23, req, p)
	require.NoError(t, err)
	s := &SchedulingControlService{}
	s.groups.Store(snapshot)
	g := int64(10)
	patch, ok := s.GroupPatch(&g, 4)
	require.True(t, ok)
	require.False(t, patch.Schedulable)
	patch, ok = s.GroupPatch(&g, 5)
	require.True(t, ok)
	require.True(t, patch.Schedulable)
	_, ok = s.GroupPatch(nil, 5)
	require.False(t, ok)
	p.Groups[0].Accounts[1].ID = 4
	_, err = validateGroupPlan(23, req, p)
	require.Error(t, err)
	s.clearGroupPlan(24)
	require.Same(t, snapshot, s.groups.Load())
	s.clearGroupPlan(23)
	require.Nil(t, s.groups.Load())
}

type controlDirectoryFixture struct {
	SchedulingControlStore
	accounts []*Account
}

func (s *controlDirectoryFixture) Directory(context.Context) ([]policy.Group, []*Account, error) {
	return []policy.Group{{ID: 20, Name: "first"}, {ID: 30, Name: "empty"}}, s.accounts, nil
}
func TestSchedulingControlGroupRequest(t *testing.T) {
	parent := int64(4)
	store := &controlDirectoryFixture{accounts: []*Account{
		{ID: 4, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: false, Extra: map[string]any{PoolMathStatusExtraKey: "degraded"}, GroupIDs: []int64{20}},
		{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, ParentAccountID: &parent, GroupIDs: []int64{20}},
		{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth},
	}}
	svc := NewSchedulingControlService(store, &OpenAIGatewayService{})
	req, _, ids, err := svc.schedulingRequest(t.Context(), policy.Config{}, nil, true)
	require.NoError(t, err)
	require.Equal(t, []int64{4, 8, 9}, ids)
	require.Equal(t, "degraded", req.Accounts[0].MathStatus)
	require.False(t, req.Accounts[0].Available, "a manual pause is still effective")
	require.Equal(t, "degraded", req.Accounts[1].MathStatus)
	require.Equal(t, "pending", req.Accounts[2].MathStatus)
	require.Equal(t, []int64{9}, req.Groups[0].AccountIDs)
	require.Equal(t, []int64{4, 8}, req.Groups[1].AccountIDs)
	require.Empty(t, req.Groups[2].AccountIDs)
	for _, g := range schedulingGroupMembership([]policy.Group{{ID: 20}}, store.accounts, true) {
		require.Equal(t, []int64{4, 8, 9}, g.AccountIDs)
	}
}

func TestSchedulingGroupsUseOneNativeSwitch(t *testing.T) {
	accounts := []*Account{{ID: 1, Priority: 50, Concurrency: 2}, {ID: 2, Priority: 50, Concurrency: 2}, {ID: 3, Priority: 50, Concurrency: 2}}
	snapshot := &schedulingGroupSnapshot{groups: map[int64]map[int64]policy.Patch{
		10: {1: {ID: 1, Schedulable: true, Priority: 20, LoadFactor: 4}, 2: {ID: 2}, 3: {ID: 3}},
		20: {1: {ID: 1, Schedulable: true, Priority: 5, LoadFactor: 8}, 2: {ID: 2, Schedulable: true, Priority: 10, LoadFactor: 3}, 3: {ID: 3}},
	}}
	plan := snapshot.nativePlan(accounts)
	require.True(t, plan.Accounts[0].Schedulable)
	require.Equal(t, 5, plan.Accounts[0].Priority)
	require.Equal(t, 8, plan.Accounts[0].LoadFactor)
	require.True(t, plan.Accounts[1].Schedulable, "one allowed group keeps the native switch open")
	require.False(t, plan.Accounts[2].Schedulable, "all groups paused closes the same native switch")
	require.Equal(t, 50, accounts[0].Priority, "calculation does not mutate shared account snapshots")
}
