package host

import (
	"context"
	"fmt"
	"net"

	"google.golang.org/grpc"

	"github.com/MontFerret/plugin/pkg/protocol"
)

type Host struct {
	protocol.UnimplementedPluginServer
	addr string
}

func New(addr string) *Host {
	return &Host{addr: addr}
}

func (h *Host) Serve(ctx context.Context) error {
	lis, err := net.Listen("tcp", h.addr)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	srv := grpc.NewServer()
	protocol.RegisterPluginServer(srv, h)

	// Graceful shutdown when context is cancelled
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()

	return srv.Serve(lis)
}

// Implement the PluginServer methods:

func (h *Host) Handshake(ctx context.Context, req *protocol.HandshakeRequest) (*protocol.HandshakeResponse, error) {
	return &protocol.HandshakeResponse{
		ProtocolVersion: req.GetProtocolVersion(),
		PluginName:      "my-plugin",
		PluginVersion:   "0.1.0",
	}, nil
}

func (h *Host) Describe(ctx context.Context, req *protocol.DescribeRequest) (*protocol.DescribeResponse, error) {
	return &protocol.DescribeResponse{}, nil
}

func (h *Host) Invoke(ctx context.Context, req *protocol.InvokeRequest) (*protocol.InvokeResponse, error) {
	return &protocol.InvokeResponse{}, nil
}

func (h *Host) Shutdown(ctx context.Context, req *protocol.ShutdownRequest) (*protocol.ShutdownResponse, error) {
	return &protocol.ShutdownResponse{}, nil
}
