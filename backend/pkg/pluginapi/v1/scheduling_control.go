package pluginv1

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// SchedulingControlServer is an additive capability. The BytesValue payload
// contains the versioned JSON contract in pkg/schedulingcontrol. It contains
// only scheduling metadata, never credentials or user prompts.
type SchedulingControlServer interface {
	PlanScheduling(context.Context, *wrapperspb.BytesValue) (*wrapperspb.BytesValue, error)
}

const schedulingControlMethod = "/sub2api.plugin.v1.SchedulingControl/PlanScheduling"

func RegisterSchedulingControlServer(server *grpc.Server, impl SchedulingControlServer) {
	server.RegisterService(&grpc.ServiceDesc{
		ServiceName: "sub2api.plugin.v1.SchedulingControl",
		HandlerType: (*SchedulingControlServer)(nil),
		Methods: []grpc.MethodDesc{{MethodName: "PlanScheduling", Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			req := new(wrapperspb.BytesValue)
			if err := dec(req); err != nil {
				return nil, err
			}
			handler := func(ctx context.Context, req any) (any, error) {
				return srv.(SchedulingControlServer).PlanScheduling(ctx, req.(*wrapperspb.BytesValue))
			}
			if interceptor == nil {
				return handler(ctx, req)
			}
			return interceptor(ctx, req, &grpc.UnaryServerInfo{Server: srv, FullMethod: schedulingControlMethod}, handler)
		}}},
	}, impl)
}
func PlanScheduling(ctx context.Context, conn grpc.ClientConnInterface, payload []byte) ([]byte, error) {
	out := new(wrapperspb.BytesValue)
	if err := conn.Invoke(ctx, schedulingControlMethod, wrapperspb.Bytes(payload), out); err != nil {
		return nil, err
	}
	return out.Value, nil
}
