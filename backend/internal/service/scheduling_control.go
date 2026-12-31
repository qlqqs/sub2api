package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
)

type SchedulingControlValues struct {
	Schedulable bool `json:"schedulable"`
	Priority    int  `json:"priority"`
	LoadFactor  *int `json:"load_factor"`
}
type SchedulingControlRecord struct {
	GroupScoped bool
	AccountID   int64
	Original    SchedulingControlValues
	Applied     SchedulingControlValues
	Generation  int64
	Fault       bool
	FaultCode   int
	TTFT        *float64
	TTFTAt      *time.Time
	NextProbe   time.Time
}
type SchedulingControlStore interface {
	RecoveryAccount(context.Context, *Account) (*Account, error)
	Directory(context.Context) ([]policy.Group, []*Account, error)
	Load(context.Context, int64) ([]SchedulingControlRecord, error)
	Apply(context.Context, *PluginInstallation, []*Account, []SchedulingControlRecord, policy.Plan) ([]int64, error)
	Release(context.Context, int64) ([]int64, error)
	Observe(context.Context, int64, int, *int) (bool, error)
	ClaimProbe(context.Context, int64, int64, int) (int64, bool, error)
	FinishProbe(context.Context, int64, int64, bool) error
}

type managedControlAccounts struct {
	pluginID int64
	ids      map[int64]bool
}

type SchedulingControlService struct {
	store   SchedulingControlStore
	gateway *OpenAIGatewayService
	probe   func(context.Context, int64, string) bool
	probeMu sync.Mutex
	probing bool
	managed atomic.Pointer[managedControlAccounts]
	groups  atomic.Pointer[schedulingGroupSnapshot]
	// Serialize local fault publication with an in-flight reconciliation.
	planMu sync.Mutex
}

func NewSchedulingControlService(store SchedulingControlStore, gateway *OpenAIGatewayService) *SchedulingControlService {
	return &SchedulingControlService{store: store, gateway: gateway}
}
func controlValues(a *Account) SchedulingControlValues {
	return SchedulingControlValues{a.Schedulable, a.Priority, a.LoadFactor}
}
func (s *SchedulingControlService) syncAccounts(ctx context.Context, ids []int64) error {
	if s.gateway == nil || s.gateway.schedulerSnapshot == nil {
		return nil
	}
	accounts, err := s.gateway.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		if err := s.gateway.schedulerSnapshot.UpdateAccountInCache(ctx, a); err != nil {
			return err
		}
	}
	return nil
}
func schedulingControlExhausted(a *Account, now time.Time) bool {
	if a.TempUnschedulableUntil != nil && a.TempUnschedulableUntil.After(now) && IsAccountSchedulingThresholdReason(a.TempUnschedulableReason) {
		return true
	}
	w5, w7 := openAICanonicalQuotaWindows(a.Extra, now)
	return (w5.hasUsed && !w5.reset && w5.usedPercent >= 100) || (w7.hasUsed && !w7.reset && w7.usedPercent >= 100)
}
func (s *SchedulingControlService) schedulingRequest(ctx context.Context, cfg policy.Config, records []SchedulingControlRecord, grouped bool) (policy.Request, []*Account, []int64, error) {
	byID := map[int64]SchedulingControlRecord{}
	for _, r := range records {
		byID[r.AccountID] = r
	}
	req := policy.Request{Config: cfg, Accounts: []policy.Account{}}
	var accounts []*Account
	var err error
	if grouped {
		req.Groups, accounts, err = s.store.Directory(ctx)
	} else {
		accounts, err = s.gateway.accountRepo.GetByIDs(ctx, cfg.IDs())
	}
	if err != nil {
		return req, nil, nil, err
	}
	accountMap := make(map[int64]*Account, len(accounts))
	ids := make([]int64, 0, len(accounts))
	for _, a := range accounts {
		if a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || (!grouped && a.IsShadow()) {
			return req, nil, nil, errors.New("调度插件请求了范围外的账号")
		}
		accountMap[a.ID] = a
		ids = append(ids, a.ID)
	}
	if !grouped && len(ids) != len(cfg.IDs()) {
		return req, nil, nil, errors.New("受管账号已不存在")
	}
	if grouped {
		req.Groups = schedulingGroupMembership(req.Groups, accounts, s.gateway.cfg.UsesSharedSimpleModePool())
	}
	now := time.Now()
	for _, a := range accounts {
		record, exists := byID[a.ID]
		base := controlValues(a)
		if exists && !record.GroupScoped {
			base = record.RestoredValues(base)
			if a.Status == StatusError {
				base.Schedulable = record.Original.Schedulable
			}
		}
		candidate := *a
		candidate.Schedulable = base.Schedulable
		// 429 is enforced by the native gateway, but is not quota exhaustion.
		candidate.RateLimitResetAt = nil
		factor := a.Concurrency
		if base.LoadFactor != nil {
			factor = *base.LoadFactor
		}
		sample := record.TTFT
		if record.TTFTAt == nil || now.Sub(*record.TTFTAt) > 15*time.Minute {
			sample = nil
		}
		owner := a
		if a.ParentAccountID != nil {
			owner = accountMap[*a.ParentAccountID]
		}
		status := "pending"
		if owner != nil {
			if v, _ := owner.Extra[PoolMathStatusExtraKey].(string); v == "normal" || v == "degraded" {
				status = v
			}
		}
		req.Accounts = append(req.Accounts, policy.Account{
			ID: a.ID, Name: a.Name, MathStatus: status,
			Available: candidate.IsSchedulable(), Exhausted: schedulingControlExhausted(a, now),
			Fault: record.Fault, TTFT: sample, BasePriority: base.Priority, BaseLoadFactor: factor,
		})
	}
	return req, accounts, ids, nil
}

func validateLegacyControlPlan(req policy.Request, plan *policy.Plan) error {
	expected := make(map[int64]policy.Account, len(req.Accounts))
	for _, a := range req.Accounts {
		expected[a.ID] = a
	}
	for i, patch := range plan.Accounts {
		a, ok := expected[patch.ID]
		if !ok || !validControlPatch(patch) {
			return errors.New("插件返回了无效的账号设置")
		}
		delete(expected, patch.ID)
		// Legacy controllers may predate math status and manual pause checks.
		if a.MathStatus == "degraded" || !a.Available || a.Fault || a.Exhausted {
			plan.Accounts[i].Schedulable = false
		}
	}
	if len(expected) > 0 {
		return errors.New("插件未返回完整账号设置")
	}
	return nil
}
func (s *SchedulingControlService) reconcile(ctx context.Context, p *PluginInstallation, runtime *pluginRuntime, raw []byte) error {
	cfg, err := policy.Parse(raw)
	if err != nil {
		return err
	}
	s.planMu.Lock()
	defer s.planMu.Unlock()
	records, err := s.store.Load(ctx, p.ID)
	if err != nil {
		return err
	}
	grouped := runtime.groupControl && (cfg.GroupTiers != nil || len(cfg.Tiers) == 0)
	if cfg.GroupTiers != nil && !grouped {
		return errors.New("当前插件不支持分组层级")
	}
	req, accounts, ids, err := s.schedulingRequest(ctx, cfg, records, grouped)
	if err != nil {
		return err
	}
	request, err := json.Marshal(req)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	response, err := pluginv1.PlanScheduling(callCtx, runtime.controlConn, request)
	cancel()
	if err != nil {
		return err
	}
	var plan policy.Plan
	if err = json.Unmarshal(response, &plan); err != nil {
		return err
	}
	var changed []int64
	var snapshot *schedulingGroupSnapshot
	if grouped {
		snapshot, err = validateGroupPlan(p.ID, req, plan)
		if err != nil {
			return err
		}
		changed, err = s.store.Apply(ctx, p, accounts, records, snapshot.nativePlan(accounts))
	} else {
		if len(plan.Groups) > 0 {
			return errors.New("插件返回了意外的分组计划")
		}
		if err = validateLegacyControlPlan(req, &plan); err != nil {
			return err
		}
		changed, err = s.store.Apply(ctx, p, accounts, records, plan)
	}
	if err != nil {
		return err
	}
	s.groups.Store(snapshot)
	managed := &managedControlAccounts{pluginID: p.ID, ids: make(map[int64]bool, len(ids))}
	for _, id := range ids {
		managed.ids[id] = true
	}
	s.managed.Store(managed)
	if len(changed) > 0 {
		if err = s.syncAccounts(ctx, changed); err != nil {
			return err
		}
	}
	s.startProbe(ctx, p.ID, cfg, records)
	return nil
}
func (s *SchedulingControlService) release(ctx context.Context, id int64) error {
	s.planMu.Lock()
	defer s.planMu.Unlock()
	ids, err := s.store.Release(ctx, id)
	if err != nil {
		return err
	}
	if managed := s.managed.Load(); managed != nil && managed.pluginID == id {
		s.managed.Store(nil)
	}
	s.clearGroupPlan(id)
	return s.syncAccounts(ctx, ids)
}

// Observe is called only for actual upstream HTTP statuses, never synthesized
// gateway 502s or bound proxy failures. 429 does not trip the controller.
func (s *SchedulingControlService) Observe(accountID int64, status int, ttft *int) {
	if s == nil {
		return
	}
	if managed := s.managed.Load(); managed == nil || !managed.ids[accountID] {
		return
	}
	if status != 502 && status != 503 && (ttft == nil || *ttft <= 0) {
		return
	}
	if status == 502 || status == 503 {
		s.planMu.Lock()
		defer s.planMu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	changed, err := s.store.Observe(ctx, accountID, status, ttft)
	if err == nil && changed {
		if snapshot := s.groups.Load(); snapshot != nil {
			snapshot.faults.Store(accountID, true)
		}
		err = s.syncAccounts(ctx, []int64{accountID})
	}
	if err != nil {
		slog.Warn("scheduling_control_observation_failed", "account_id", accountID, "error", err)
	}
}
func (s *SchedulingControlService) startProbe(ctx context.Context, pluginID int64, cfg policy.Config, records []SchedulingControlRecord) {
	if s.probe == nil {
		return
	}
	s.probeMu.Lock()
	if s.probing {
		s.probeMu.Unlock()
		return
	}
	var target *SchedulingControlRecord
	for i := range records {
		r := &records[i]
		if r.Fault && !r.NextProbe.After(time.Now()) {
			target = r
			break
		}
	}
	if target == nil {
		s.probeMu.Unlock()
		return
	}
	generation, claimed, err := s.store.ClaimProbe(ctx, pluginID, target.AccountID, cfg.ProbeSeconds)
	if err != nil || !claimed {
		s.probeMu.Unlock()
		return
	}
	s.probing = true
	s.probeMu.Unlock()
	id := target.AccountID
	go func() {
		defer func() { s.probeMu.Lock(); s.probing = false; s.probeMu.Unlock() }()
		probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		success := s.probe(probeCtx, id, cfg.ProbeModel)
		saveCtx, saveCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer saveCancel()
		if err := s.store.FinishProbe(saveCtx, id, generation, success); err != nil {
			slog.Warn("scheduling_control_probe_save_failed", "account_id", id, "error", err)
		}
	}()
}
