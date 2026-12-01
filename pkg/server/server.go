package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc"

	"github.com/MontFerret/plugin/internal/valuecodec"
	"github.com/MontFerret/plugin/pkg/protocol"
)

// Server serves ordinary Ferret modules through the plugin gRPC protocol.
type Server struct {
	cfg     Config
	host    *moduleHost
	exports map[string]export
	handles *handleRegistry
	codec   valuecodec.Codec

	mu        sync.Mutex
	grpc      *grpc.Server
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// New constructs a plugin protocol server from ordinary Ferret modules.
func New(cfg Config) (*Server, error) {
	cfg = normalizeConfig(cfg)

	host, err := newModuleHost(cfg.Modules)
	if err != nil {
		return nil, err
	}

	handles := newHandleRegistry()

	return &Server{
		cfg:     cfg,
		host:    host,
		exports: discoverExports(host.functions),
		handles: handles,
		codec:   newCodec(handles),
	}, nil
}

// Serve constructs and starts a server with the provided configuration.
func Serve(cfg Config) error {
	srv, err := New(cfg)
	if err != nil {
		return err
	}

	return srv.ListenAndServe(context.Background())
}

// ListenAndServe listens on Config.Addr and serves until the context is
// cancelled, the server is shut down, or gRPC serving fails.
func (s *Server) ListenAndServe(ctx context.Context) error {
	lis, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	return s.Serve(ctx, lis)
}

// Serve serves the plugin protocol on the provided listener.
func (s *Server) Serve(ctx context.Context, lis net.Listener) error {
	if ctx == nil {
		ctx = context.Background()
	}

	grpcServer := grpc.NewServer()
	protocol.RegisterPluginServer(grpcServer, &pluginService{Server: s})

	s.mu.Lock()
	if s.grpc != nil {
		s.mu.Unlock()
		return fmt.Errorf("server is already serving")
	}
	s.grpc = grpcServer
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Shutdown(context.Background())
		case <-done:
		}
	}()

	err := grpcServer.Serve(lis)
	close(done)
	if !s.isShutdown() {
		_ = s.Shutdown(context.Background())
	}

	if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}

	return nil
}

// Shutdown gracefully stops the gRPC server and releases plugin-owned handles.
func (s *Server) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.closeOnce.Do(func() {
		s.closed.Store(true)

		s.mu.Lock()
		grpcServer := s.grpc
		s.mu.Unlock()

		if grpcServer != nil {
			stopped := make(chan struct{})
			go func() {
				grpcServer.GracefulStop()
				close(stopped)
			}()

			select {
			case <-stopped:
			case <-ctx.Done():
				grpcServer.Stop()
				s.closeErr = errors.Join(s.closeErr, ctx.Err())
			}
		}

		if err := s.handles.closeAll(); err != nil {
			s.closeErr = errors.Join(s.closeErr, fmt.Errorf("close handles: %w", err))
		}

		if err := s.host.close(); err != nil {
			s.closeErr = errors.Join(s.closeErr, fmt.Errorf("close module host: %w", err))
		}
	})

	return s.closeErr
}

func (s *Server) isShutdown() bool {
	return s.closed.Load()
}
