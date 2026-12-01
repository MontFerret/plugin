// Package client adapts the exports of a connected plugin to a Ferret module.
package client

import (
	"context"
	"fmt"

	"github.com/MontFerret/ferret/v2/pkg/module"
	"github.com/MontFerret/ferret/v2/pkg/runtime"
	"google.golang.org/grpc"

	"github.com/MontFerret/plugin/internal/valuecodec"
	"github.com/MontFerret/plugin/pkg/protocol"
)

type remoteModule struct {
	rpc         protocol.PluginClient
	description *protocol.DescribeResponse
	codec       valuecodec.Codec
}

// Discover returns a module backed by this plugin instance. The caller owns
// the connection and keeps it open until all engine resources are released.
func Discover(ctx context.Context, conn grpc.ClientConnInterface) (module.Module, error) {
	rpc := protocol.NewPluginClient(conn)
	info, err := rpc.Handshake(ctx, &protocol.HandshakeRequest{ProtocolVersion: protocol.Version})
	if err != nil {
		return nil, err
	}
	if err := remoteError(info.GetError()); err != nil {
		return nil, err
	}
	if info.GetProtocolVersion() != protocol.Version {
		return nil, fmt.Errorf("unsupported plugin protocol version %d", info.GetProtocolVersion())
	}

	desc, err := rpc.Describe(ctx, &protocol.DescribeRequest{})
	if err != nil {
		return nil, err
	}
	if err := remoteError(desc.GetError()); err != nil {
		return nil, err
	}
	if desc.GetPlugin().GetName() == "" {
		return nil, fmt.Errorf("plugin description is missing its name")
	}
	m := &remoteModule{rpc: rpc, description: desc}
	m.codec = valuecodec.Codec{ExportHandle: m.exportHandle, ImportHandle: m.importHandle}
	return m, nil
}

func (m *remoteModule) Name() string { return m.description.GetPlugin().GetName() }

func (m *remoteModule) Register(boot module.Bootstrap) error {
	defs := boot.Host().Library().Function()
	for _, export := range m.description.GetFunctions() {
		name := export.GetName()
		if !runtime.HasTerminalFunctionName(name) {
			return fmt.Errorf("invalid plugin export name %q", name)
		}
		call := func(ctx context.Context, args ...runtime.Value) (runtime.Value, error) {
			return m.invoke(ctx, name, args)
		}
		if export.GetVariadic() {
			defs.Var().Add(name, call)
			continue
		}
		switch len(export.GetParameters()) {
		case 0:
			defs.A0().Add(name, func(ctx context.Context) (runtime.Value, error) { return call(ctx) })
		case 1:
			defs.A1().Add(name, func(ctx context.Context, a runtime.Value) (runtime.Value, error) { return call(ctx, a) })
		case 2:
			defs.A2().Add(name, func(ctx context.Context, a, b runtime.Value) (runtime.Value, error) { return call(ctx, a, b) })
		case 3:
			defs.A3().Add(name, func(ctx context.Context, a, b, c runtime.Value) (runtime.Value, error) { return call(ctx, a, b, c) })
		case 4:
			defs.A4().Add(name, func(ctx context.Context, a, b, c, d runtime.Value) (runtime.Value, error) {
				return call(ctx, a, b, c, d)
			})
		default:
			return fmt.Errorf("unsupported fixed arity %d for %s", len(export.GetParameters()), name)
		}
	}
	return nil
}

func (m *remoteModule) invoke(ctx context.Context, name string, args []runtime.Value) (runtime.Value, error) {
	req := &protocol.InvokeRequest{ExportName: name, Args: make([]*protocol.Value, len(args))}
	for i, arg := range args {
		v, err := m.codec.Encode(ctx, arg)
		if err != nil {
			return nil, err
		}
		req.Args[i] = v
	}
	res, err := m.rpc.Invoke(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := remoteError(res.GetError()); err != nil {
		return nil, err
	}
	return m.codec.Decode(ctx, res.GetResult())
}

func remoteError(e *protocol.Error) error {
	if e == nil {
		return nil
	}
	return fmt.Errorf("plugin %s: %s", e.GetCode(), e.GetMessage())
}
