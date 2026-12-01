package server

import (
	"context"
	"errors"
	"io"
	"sort"

	"github.com/MontFerret/ferret/v2/pkg/runtime"

	"github.com/MontFerret/plugin/internal/valuecodec"
	"github.com/MontFerret/plugin/pkg/protocol"
)

type pluginService struct {
	protocol.UnimplementedPluginServer
	*Server
}

func (s *pluginService) Handshake(_ context.Context, req *protocol.HandshakeRequest) (*protocol.HandshakeResponse, error) {
	res := &protocol.HandshakeResponse{
		ProtocolVersion:  protocol.Version,
		PluginName:       s.cfg.Name,
		PluginVersion:    s.cfg.Version,
		PluginSdkVersion: pluginSDKVersion,
		Capabilities:     append([]string(nil), s.cfg.Capabilities...),
	}

	if req.GetProtocolVersion() != 0 && req.GetProtocolVersion() != protocol.Version {
		res.Error = errorResponse(notSupported("protocol version %d is not supported", req.GetProtocolVersion()))
	}

	return res, nil
}

func (s *pluginService) Describe(context.Context, *protocol.DescribeRequest) (*protocol.DescribeResponse, error) {
	functions := make([]*protocol.FunctionInfo, 0, len(s.exports))

	for _, export := range s.exports {
		info := &protocol.FunctionInfo{
			Name:     export.name,
			Variadic: export.arity < 0,
			Returns:  &protocol.TypeInfo{Name: runtime.UnknownTypeName},
		}

		for _, name := range export.parameters() {
			info.Parameters = append(info.Parameters, &protocol.Parameter{
				Name:     name,
				Required: true,
				Type:     &protocol.TypeInfo{Name: runtime.UnknownTypeName},
			})
		}

		functions = append(functions, info)
	}

	sort.Slice(functions, func(i, j int) bool {
		return functions[i].Name < functions[j].Name
	})

	return &protocol.DescribeResponse{
		Plugin: &protocol.PluginInfo{
			Name:         s.cfg.Name,
			Version:      s.cfg.Version,
			Description:  s.cfg.Description,
			Capabilities: append([]string(nil), s.cfg.Capabilities...),
		},
		Functions: functions,
	}, nil
}

func (s *pluginService) Invoke(ctx context.Context, req *protocol.InvokeRequest) (*protocol.InvokeResponse, error) {
	if len(req.GetKwargs()) > 0 {
		return &protocol.InvokeResponse{Error: errorResponse(notSupported("keyword arguments are not supported"))}, nil
	}

	export, ok := s.exports[req.GetExportName()]
	if !ok {
		return &protocol.InvokeResponse{Error: errorResponse(notFound("export %q not found", req.GetExportName()))}, nil
	}

	args := make([]runtime.Value, 0, len(req.GetArgs()))
	for _, arg := range req.GetArgs() {
		decoded, err := s.codec.Decode(ctx, arg)
		if err != nil {
			return &protocol.InvokeResponse{Error: errorResponse(err)}, nil
		}

		args = append(args, decoded)
	}

	var result runtime.Value
	err := s.host.runSession(ctx, func(ctx context.Context) error {
		var callErr error
		result, callErr = export.call(ctx, args)
		return callErr
	})
	if err != nil {
		return &protocol.InvokeResponse{Error: errorResponse(err)}, nil
	}

	encoded, err := s.codec.Encode(ctx, result)
	if err != nil {
		return &protocol.InvokeResponse{Error: errorResponse(err)}, nil
	}

	return &protocol.InvokeResponse{Result: encoded}, nil
}

func (s *pluginService) Operate(ctx context.Context, req *protocol.OperateRequest) (*protocol.OperateResponse, error) {
	entry, ok := s.handles.get(req.GetHandleId())
	if !ok {
		return &protocol.OperateResponse{Error: errorResponse(notFound("handle %d not found", req.GetHandleId()))}, nil
	}

	switch op := req.GetOperation().GetKind().(type) {
	case *protocol.Operation_GetMember:
		return s.operateGetMember(ctx, entry, op.GetMember)
	case *protocol.Operation_CallMethod:
		return s.operateCallMethod(ctx, entry, op.CallMethod)
	case *protocol.Operation_IterNext:
		return s.operateIterNext(ctx, entry, op.IterNext)
	case *protocol.Operation_Close:
		if err := s.handles.release(entry.id); err != nil {
			return &protocol.OperateResponse{Error: errorResponse(err)}, nil
		}

		return &protocol.OperateResponse{Result: &protocol.OperateResponse_Value{Value: valuecodec.Null()}}, nil
	default:
		return &protocol.OperateResponse{Error: errorResponse(invalidArgument("operation is required"))}, nil
	}
}

func (s *pluginService) operateGetMember(ctx context.Context, entry *handleEntry, op *protocol.GetMember) (*protocol.OperateResponse, error) {
	if op == nil {
		return &protocol.OperateResponse{Error: errorResponse(invalidArgument("get_member operation is nil"))}, nil
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()

	readable, ok := entry.value.(runtime.KeyReadable)
	if !ok {
		return &protocol.OperateResponse{Error: errorResponse(notSupported("handle %d does not support get_member", entry.id))}, nil
	}

	value, err := readable.Get(ctx, runtime.NewString(op.GetName()))
	if err != nil {
		return &protocol.OperateResponse{Error: errorResponse(err)}, nil
	}

	encoded, err := s.codec.Encode(ctx, value)
	if err != nil {
		return &protocol.OperateResponse{Error: errorResponse(err)}, nil
	}

	return &protocol.OperateResponse{Result: &protocol.OperateResponse_Value{Value: encoded}}, nil
}

func (s *pluginService) operateCallMethod(ctx context.Context, entry *handleEntry, op *protocol.CallMethod) (*protocol.OperateResponse, error) {
	if op == nil {
		return &protocol.OperateResponse{Error: errorResponse(invalidArgument("call_method operation is nil"))}, nil
	}

	if len(op.GetKwargs()) > 0 {
		return &protocol.OperateResponse{Error: errorResponse(notSupported("keyword arguments are not supported"))}, nil
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()

	caller, ok := entry.value.(MethodCaller)
	if !ok {
		return &protocol.OperateResponse{Error: errorResponse(notSupported("handle %d does not support call_method", entry.id))}, nil
	}

	args := make([]runtime.Value, 0, len(op.GetArgs()))
	for _, arg := range op.GetArgs() {
		decoded, err := s.codec.Decode(ctx, arg)
		if err != nil {
			return &protocol.OperateResponse{Error: errorResponse(err)}, nil
		}
		args = append(args, decoded)
	}

	value, err := caller.CallMethod(ctx, op.GetName(), args...)
	if err != nil {
		return &protocol.OperateResponse{Error: errorResponse(err)}, nil
	}

	encoded, err := s.codec.Encode(ctx, value)
	if err != nil {
		return &protocol.OperateResponse{Error: errorResponse(err)}, nil
	}

	return &protocol.OperateResponse{Result: &protocol.OperateResponse_Value{Value: encoded}}, nil
}

func (s *pluginService) operateIterNext(ctx context.Context, entry *handleEntry, op *protocol.IterNext) (*protocol.OperateResponse, error) {
	entry.mu.Lock()
	defer entry.mu.Unlock()

	iterator, err := s.handles.ensureIterator(ctx, entry)
	if err != nil {
		return &protocol.OperateResponse{Error: errorResponse(err)}, nil
	}

	count := uint32(1)
	if op != nil && op.GetCount() > 1 {
		count = op.GetCount()
	}

	items := make([]*protocol.Value, 0, count)
	for i := uint32(0); i < count; i++ {
		item, _, err := iterator.Next(ctx)
		if errors.Is(err, io.EOF) {
			return &protocol.OperateResponse{
				Result: &protocol.OperateResponse_Iteration{
					Iteration: &protocol.IterationResult{Items: items, Done: true},
				},
			}, nil
		}

		if err != nil {
			return &protocol.OperateResponse{Error: errorResponse(err)}, nil
		}

		encoded, err := s.codec.Encode(ctx, item)
		if err != nil {
			return &protocol.OperateResponse{Error: errorResponse(err)}, nil
		}

		items = append(items, encoded)
	}

	return &protocol.OperateResponse{
		Result: &protocol.OperateResponse_Iteration{
			Iteration: &protocol.IterationResult{Items: items},
		},
	}, nil
}

func (s *pluginService) Release(_ context.Context, req *protocol.ReleaseRequest) (*protocol.ReleaseResponse, error) {
	res := &protocol.ReleaseResponse{
		Results: make([]*protocol.ReleaseResult, 0, len(req.GetHandleIds())),
	}

	for _, id := range req.GetHandleIds() {
		result := &protocol.ReleaseResult{HandleId: id}
		if err := s.handles.release(id); err != nil {
			result.Error = errorResponse(err)
		}
		res.Results = append(res.Results, result)
	}

	return res, nil
}

func (s *pluginService) Health(context.Context, *protocol.HealthRequest) (*protocol.HealthResponse, error) {
	if s.isShutdown() {
		return &protocol.HealthResponse{
			Status: protocol.HealthStatus_HEALTH_STATUS_FAILED,
			Error:  errorResponse(unavailable("server is shut down")),
		}, nil
	}

	return &protocol.HealthResponse{Status: protocol.HealthStatus_HEALTH_STATUS_OK}, nil
}

func (s *pluginService) Shutdown(ctx context.Context, _ *protocol.ShutdownRequest) (*protocol.ShutdownResponse, error) {
	go func() {
		_ = s.Server.Shutdown(context.Background())
	}()

	return &protocol.ShutdownResponse{}, nil
}
