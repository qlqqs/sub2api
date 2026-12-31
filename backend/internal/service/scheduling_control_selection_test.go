package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"github.com/stretchr/testify/require"
)

func poolSelectionTestAccount(id int64, status string) Account {
	return Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive,
		Schedulable: true, Concurrency: 2, GroupIDs: []int64{10, 20}, Extra: map[string]any{
			PoolMathStatusExtraKey: status, "openai_oauth_responses_websockets_v2_enabled": true,
		}}
}

// A historical math failure must not remove the only native candidate when
// the optional controller is disabled. Reproduce both scheduler modes.
func TestPoolMathDoesNotGateNativeSelectionWhenControllerDisabled(t *testing.T) {
	for _, advanced := range []string{"false", "true"} {
		t.Run("advanced="+advanced, func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			account := poolSelectionTestAccount(9, "degraded")
			repo := schedulerTestOpenAIAccountRepo{accounts: []Account{account}}
			svc := &OpenAIGatewayService{accountRepo: repo, cfg: &config.Config{},
				rateLimitService:   newOpenAIAdvancedSchedulerRateLimitService(advanced),
				concurrencyService: NewConcurrencyService(stubConcurrencyCache{}),
			}
			group := int64(10)
			selected, _, err := svc.SelectAccountWithScheduler(t.Context(), &group, "", "", "", nil, OpenAIUpstreamTransportAny, false)
			require.NoError(t, err)
			require.NotNil(t, selected)
			require.Equal(t, int64(9), selected.Account.ID)
			if selected.ReleaseFunc != nil {
				selected.ReleaseFunc()
			}
			_, _, err = svc.SelectAccountWithScheduler(t.Context(), &group, "", "", "", map[int64]struct{}{9: {}}, OpenAIUpstreamTransportAny, false)
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
			repo.accounts[0].Schedulable = false
			require.False(t, repo.accounts[0].IsSchedulable(), "manual pause still applies")
			repo.accounts[0].Schedulable = true
			until := time.Now().Add(time.Hour)
			repo.accounts[0].RateLimitResetAt = &until
			require.False(t, repo.accounts[0].IsSchedulable(), "native rate limit still applies")
			require.True(t, account.poolMathDegraded(), "history is preserved")
		})
	}
}

func TestPoolMathDisabledControllerPreservesSnapshotCandidate(t *testing.T) {
	account := poolSelectionTestAccount(9, "degraded")
	require.Len(t, compactSchedulableAccounts([]Account{account}), 1)
	require.Len(t, derefSchedulableAccounts([]*Account{&account}), 1)
	controller := &SchedulingControlService{}
	group := int64(10)
	require.NotNil(t, controller.groupCandidate(&group, &account))
	controller.groups.Store(&schedulingGroupSnapshot{pluginID: 1, groups: map[int64]map[int64]policy.Patch{
		10: {9: {ID: 9, Schedulable: true}},
	}})
	require.Nil(t, controller.groupCandidate(&group, &account), "enabled controller retains math policy")
	controller.clearGroupPlan(1)
	require.NotNil(t, controller.groupCandidate(&group, &account), "disabling the controller restores native admission")
}

func TestPoolMathPreviousResponseAndShadowRemainNativeWithoutController(t *testing.T) {
	a := poolSelectionTestAccount(7, "degraded")
	repo := schedulerTestOpenAIAccountRepo{accounts: []Account{a}}
	store := NewOpenAIWSStateStore(&stubGatewayCache{})
	svc := &OpenAIGatewayService{cfg: newOpenAIWSV2TestConfig(), accountRepo: repo, openaiWSStateStore: store}
	group := int64(10)
	const chain = "resp_pool_math"
	require.NoError(t, store.BindResponseAccount(t.Context(), group, chain, a.ID, time.Hour))
	get := func() *AccountSelectionResult {
		result, err := svc.SelectAccountByPreviousResponseID(t.Context(), &group, chain, "", nil, false)
		require.NoError(t, err)
		return result
	}
	initial := get()
	require.NotNil(t, initial)
	initial.ReleaseFunc()
	shadow := poolSelectionTestAccount(8, "pending")
	shadow.ParentAccountID = &a.ID
	require.True(t, parentHealthyForShadow(&shadow, svc.parentAccountLookup(t.Context())))
	a.Extra[PoolMathStatusExtraKey] = "normal"
	require.True(t, parentHealthyForShadow(&shadow, svc.parentAccountLookup(t.Context())))
	selected := get()
	require.NotNil(t, selected)
	require.Equal(t, a.ID, selected.Account.ID)
	selected.ReleaseFunc()
}

func TestPoolGroupSelectionIsIndependent(t *testing.T) {
	repo := schedulerTestOpenAIAccountRepo{accounts: []Account{poolSelectionTestAccount(1, "pending"), poolSelectionTestAccount(2, "normal")}}
	control := &SchedulingControlService{}
	control.groups.Store(&schedulingGroupSnapshot{pluginID: 1, groups: map[int64]map[int64]policy.Patch{
		10: {1: {ID: 1, Schedulable: true, Priority: 4, LoadFactor: 6}, 2: {ID: 2}},
		20: {1: {ID: 1}, 2: {ID: 2, Schedulable: true, Priority: 8, LoadFactor: 3}},
	}})
	svc := &OpenAIGatewayService{accountRepo: repo, cfg: &config.Config{}, schedulingControl: control}
	for _, tc := range []struct {
		group, id    int64
		rank, weight int
	}{{10, 1, 4, 6}, {20, 2, 8, 3}, {10, 1, 4, 6}} {
		account, err := svc.SelectAccountForModel(t.Context(), &tc.group, "", "")
		require.NoError(t, err)
		require.Equal(t, tc.id, account.ID)
		require.Equal(t, tc.rank, account.Priority)
		require.Equal(t, tc.weight, account.EffectiveLoadFactor())
		generic := &GatewayService{accountRepo: repo, cfg: &config.Config{}, schedulingControl: control}
		ctx := context.WithValue(t.Context(), ctxkey.ForcePlatform, PlatformOpenAI)
		selected, err := generic.SelectAccountForModelWithExclusions(ctx, &tc.group, "", "", nil)
		require.NoError(t, err)
		require.Equal(t, tc.id, selected.ID)
		_, err = svc.SelectAccountForModelWithExclusions(t.Context(), &tc.group, "", "", map[int64]struct{}{tc.id: {}})
		require.ErrorIs(t, err, ErrNoAvailableAccounts)
	}
	require.Zero(t, repo.accounts[0].Priority)
	require.Nil(t, repo.accounts[0].LoadFactor)
	repo.accounts[0].Extra[PoolMathStatusExtraKey] = "degraded"
	group := int64(10)
	_, err := svc.SelectAccountForModel(t.Context(), &group, "", "")
	require.ErrorIs(t, err, ErrNoAvailableAccounts, "new health result takes precedence over an older per-group plan")
}

// Exercise the same host RPC, publication and gateway entry used in production,
// with a local plugin process and an in-memory directory instead of live accounts.
type poolDirectoryFixture struct {
	SchedulingControlStore
	accounts []Account
	applied  policy.Plan
}

func (f *poolDirectoryFixture) Directory(context.Context) ([]policy.Group, []*Account, error) {
	accounts := make([]*Account, len(f.accounts))
	for i := range f.accounts {
		accounts[i] = &f.accounts[i]
	}
	return []policy.Group{{ID: 10}, {ID: 20}, {ID: 30}}, accounts, nil
}
func (*poolDirectoryFixture) Load(context.Context, int64) ([]SchedulingControlRecord, error) {
	return nil, nil
}
func (f *poolDirectoryFixture) Apply(_ context.Context, _ *PluginInstallation, _ []*Account, _ []SchedulingControlRecord, plan policy.Plan) ([]int64, error) {
	f.applied = plan
	return nil, nil
}

func TestPoolMathPluginGatewayRoundTrip(t *testing.T) {
	binary := os.Getenv("POOL_CONTROL_BINARY")
	if binary == "" {
		t.Skip("set POOL_CONTROL_BINARY to the locally built plugin")
	}
	buf, err := os.ReadFile(binary)
	require.NoError(t, err)
	plugin := &PluginInstallation{ID: 3, PluginKey: policy.PluginID, Version: policy.Version, BinaryPath: binary, BinarySHA256: fmt.Sprintf("%x", sha256.Sum256(buf)), Manifest: PluginManifest{Capabilities: []PluginCapability{{ID: policy.Capability, Platform: "openai", AccountType: "oauth"}}}}
	rt, err := startPluginRuntime(t.Context(), plugin, 10*time.Second, t.TempDir(), nil)
	require.NoError(t, err)
	defer rt.kill()
	fixture := &poolDirectoryFixture{accounts: []Account{poolSelectionTestAccount(1, "pending"), poolSelectionTestAccount(2, "normal")}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: schedulerTestOpenAIAccountRepo{accounts: fixture.accounts}}
	ctrl := NewSchedulingControlService(fixture, svc)
	svc.schedulingControl = ctrl
	manager := &PluginManager{repo: &pluginConfigRepository{installation: plugin}, control: ctrl}
	directory, err := manager.SchedulingDirectory(t.Context(), plugin.ID)
	require.NoError(t, err)
	require.Len(t, directory.Accounts, 2)
	require.Equal(t, []int64{1, 2}, directory.Groups[1].AccountIDs)
	require.Empty(t, directory.Groups[3].AccountIDs)
	reconcile := func() {
		t.Helper()
		require.NoError(t, ctrl.reconcile(t.Context(), plugin, rt, []byte(`{"group_tiers":{"10":{"2":2},"20":{"1":2}}}`)))
	}
	pick := func(group int64) int64 {
		t.Helper()
		account, err := svc.SelectAccountForModel(t.Context(), &group, "", "")
		if err != nil {
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
			return 0
		}
		return account.ID
	}
	reconcile()
	require.Equal(t, int64(1), pick(10))
	require.Equal(t, int64(2), pick(20))
	a := &fixture.accounts[0]
	a.Extra[PoolMathStatusExtraKey], _ = scorePoolMath("data: {\"type\":\"content\",\"text\":\"7\"}\ndata: {\"type\":\"test_complete\",\"success\":true}", "8", a)
	require.Equal(t, "degraded", a.Extra[PoolMathStatusExtraKey])
	require.Zero(t, pick(10), "exclude the account before the next reconcile")
	reconcile()
	require.NotEqual(t, int64(1), pick(10))
	require.False(t, fixture.applied.Accounts[0].Schedulable, "host sends a native pause when all groups exclude the account")
	require.Equal(t, int64(2), pick(20))
	a.Extra[PoolMathStatusExtraKey], _ = scorePoolMath("data: {\"type\":\"content\",\"text\":\"8\"}\ndata: {\"type\":\"test_complete\",\"success\":true}", "8", a)
	reconcile()
	require.Equal(t, int64(1), pick(10))
	a.Schedulable = false
	reconcile()
	require.NotEqual(t, int64(1), pick(10))
}

func TestPoolMathPreviousResponseRechecksDatabaseWithoutDroppingOwner(t *testing.T) {
	stale := poolSelectionTestAccount(17, "normal")
	latest := poolSelectionTestAccount(17, "degraded")
	store := NewOpenAIWSStateStore(&stubGatewayCache{})
	svc := &OpenAIGatewayService{
		cfg:                newOpenAIWSV2TestConfig(),
		accountRepo:        schedulerTestOpenAIAccountRepo{accounts: []Account{latest}},
		openaiWSStateStore: store,
		schedulerSnapshot:  &SchedulerSnapshotService{cache: &openAISnapshotCacheStub{accountsByID: map[int64]*Account{17: &stale}}},
	}
	group := int64(10)
	const chain = "resp_pool_math_stale"
	require.NoError(t, store.BindResponseAccount(t.Context(), group, chain, latest.ID, time.Hour))
	result, err := svc.SelectAccountByPreviousResponseID(t.Context(), &group, chain, "", nil, false)
	require.NoError(t, err)
	require.NotNil(t, result)
	result.ReleaseFunc()
	owner, err := store.GetResponseAccount(t.Context(), group, chain)
	require.NoError(t, err)
	require.Equal(t, latest.ID, owner)
	latest.Extra[PoolMathStatusExtraKey] = "normal"
	result, err = svc.SelectAccountByPreviousResponseID(t.Context(), &group, chain, "", nil, false)
	require.NoError(t, err)
	require.NotNil(t, result)
	result.ReleaseFunc()
}
