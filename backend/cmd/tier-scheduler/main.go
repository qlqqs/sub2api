// tier-scheduler is a settings controller. It never forwards inference traffic.
package main

import (
	"context"
	"encoding/json"
	"sync"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type controller struct {
	pluginv1.UnimplementedTransportPluginServer
	mu   sync.Mutex
	last policy.Plan
}

func (*controller) GetInfo(context.Context, *pluginv1.GetInfoRequest) (*pluginv1.GetInfoResponse, error) {
	return &pluginv1.GetInfoResponse{PluginId: policy.PluginID, PluginVersion: policy.Version, ProtocolVersion: 1, TransportApiVersion: 1, Capabilities: []string{policy.Capability, policy.GroupProtocol}}, nil
}
func (p *controller) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	raw, _ := json.Marshal(p.last)
	return &pluginv1.HealthResponse{Healthy: true, Message: "分层调度控制插件运行中", StatusJson: string(raw)}, nil
}
func (*controller) ValidateConfig(_ context.Context, r *pluginv1.ValidateConfigRequest) (*pluginv1.ValidateConfigResponse, error) {
	c, err := policy.Parse(r.ConfigJson)
	if err != nil {
		return &pluginv1.ValidateConfigResponse{Valid: false, Message: err.Error()}, nil
	}
	raw, _ := json.Marshal(c)
	return &pluginv1.ValidateConfigResponse{Valid: true, NormalizedConfigJson: raw}, nil
}
func (*controller) ApplyConfig(_ context.Context, r *pluginv1.ApplyConfigRequest) (*pluginv1.ApplyConfigResponse, error) {
	_, err := policy.Parse(r.ConfigJson)
	if err != nil {
		return &pluginv1.ApplyConfigResponse{Applied: false, Message: err.Error()}, nil
	}
	return &pluginv1.ApplyConfigResponse{Applied: true}, nil
}
func (*controller) TestConfig(_ context.Context, r *pluginv1.TestConfigRequest) (*pluginv1.TestConfigResponse, error) {
	_, err := policy.Parse(r.ConfigJson)
	if err != nil {
		return &pluginv1.TestConfigResponse{Message: err.Error()}, nil
	}
	return &pluginv1.TestConfigResponse{Success: true, Message: "配置校验通过，未向账号发送请求"}, nil
}
func (p *controller) PlanScheduling(_ context.Context, r *wrapperspb.BytesValue) (*wrapperspb.BytesValue, error) {
	var req policy.Request
	if err := json.Unmarshal(r.Value, &req); err != nil {
		return nil, err
	}
	result, err := policy.Evaluate(req)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.last = result
	p.mu.Unlock()
	raw, err := json.Marshal(result)
	return wrapperspb.Bytes(raw), err
}
func main() { pluginv1.Serve(&controller{last: policy.Plan{ActiveTier: -1}}) }
