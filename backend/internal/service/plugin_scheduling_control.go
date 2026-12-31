package service

import (
	"context"
	"errors"
	"fmt"

	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
)

func isSchedulingControl(p *PluginInstallation) bool {
	if p == nil {
		return false
	}
	for _, c := range p.Manifest.Capabilities {
		if c.ID == policy.Capability {
			return true
		}
	}
	return false
}
func hasEnabledSchedulingControl(p *PluginInstallation) bool {
	for _, b := range p.Bindings {
		if b.Enabled && b.Capability == policy.Capability {
			return true
		}
	}
	return false
}
func (m *PluginManager) reconcileSchedulingControls(ctx context.Context, installations []*PluginInstallation) {
	live := map[int64]bool{}
	for _, p := range installations {
		live[p.ID] = true
	}
	m.mu.Lock()
	for id, r := range m.runtimes {
		if isSchedulingControl(r.installation) && !live[id] {
			m.control.clearGroupPlan(id)
			r.kill()
			delete(m.runtimes, id)
			delete(m.controlErrors, id)
		}
	}
	m.mu.Unlock()
	for _, p := range installations {
		if !isSchedulingControl(p) {
			continue
		}
		err := m.reconcileSchedulingControl(ctx, p)
		m.mu.Lock()
		if m.controlErrors == nil {
			m.controlErrors = make(map[int64]string)
		}
		if err != nil {
			m.controlErrors[p.ID] = err.Error()
		} else {
			delete(m.controlErrors, p.ID)
		}
		m.mu.Unlock()
	}
}
func (m *PluginManager) reconcileSchedulingControl(ctx context.Context, p *PluginInstallation) error {
	if m.control == nil {
		return errors.New("宿主未配置调度控制服务")
	}
	if !hasEnabledSchedulingControl(p) {
		if p.State == PluginStateStarting {
			return nil
		}
		m.mu.Lock()
		old := m.removeRuntimeLocked(p.ID)
		m.mu.Unlock()
		if old != nil {
			old.kill()
		}
		return m.control.release(ctx, p.ID)
	}
	if p.State == PluginStateStarting {
		return nil
	}
	m.mu.Lock()
	runtime := m.runtimes[p.ID]
	m.mu.Unlock()
	if runtime == nil || runtime.client.Exited() || runtime.installation.BinarySHA256 != p.BinarySHA256 || runtime.installation.ConfigEncrypted != p.ConfigEncrypted {
		local, err := m.ensureLocalInstallation(ctx, p)
		if err != nil {
			return err
		}
		next, err := m.prepareRuntime(ctx, local, true)
		if err != nil {
			return err
		}
		latest, err := m.repo.GetByID(ctx, p.ID)
		if err != nil || !hasEnabledSchedulingControl(latest) || latest.ConfigEncrypted != p.ConfigEncrypted || latest.BinarySHA256 != p.BinarySHA256 {
			next.kill()
			return errors.New("调度插件状态已变化")
		}
		m.mu.Lock()
		m.publishRuntimeLocked(local, next)
		m.mu.Unlock()
		runtime = next
	}
	raw, err := m.decryptConfig(p)
	if err != nil {
		return err
	}
	if err = m.control.reconcile(ctx, p, runtime, raw); err != nil {
		return fmt.Errorf("调度控制未应用，已保留当前设置，%w", err)
	}
	return nil
}
