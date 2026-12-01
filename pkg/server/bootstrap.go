package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/MontFerret/ferret/v2/pkg/encoding"
	encodingjson "github.com/MontFerret/ferret/v2/pkg/encoding/json"
	encodingmsgpack "github.com/MontFerret/ferret/v2/pkg/encoding/msgpack"
	"github.com/MontFerret/ferret/v2/pkg/fs"
	"github.com/MontFerret/ferret/v2/pkg/logging"
	"github.com/MontFerret/ferret/v2/pkg/module"
	ferretnet "github.com/MontFerret/ferret/v2/pkg/net"
	"github.com/MontFerret/ferret/v2/pkg/runtime"
)

type (
	bootstrap struct {
		host  *hostContext
		hooks *hookRegistry
	}

	hostContext struct {
		library  runtime.Library
		params   runtime.Params
		encoding *encoding.Registry
		logger   logging.Logger
		fs       fs.FileSystem
		network  ferretnet.Network
	}

	moduleHost struct {
		functions *runtime.Functions
		params    runtime.Params
		encoding  *encoding.Registry
		logger    logging.Logger
		fs        fs.FileSystem
		network   ferretnet.Network
		hooks     *hookRegistry
	}
)

func newModuleHost(modules []module.Module) (*moduleHost, error) {
	logger, err := logging.New()
	if err != nil {
		return nil, err
	}
	network, err := ferretnet.New()
	if err != nil {
		return nil, err
	}
	rootFS, err := fs.New()
	if err != nil {
		return nil, err
	}

	boot := &bootstrap{
		host: &hostContext{
			library:  runtime.NewLibrary(),
			params:   runtime.NewParams(),
			encoding: encoding.NewRegistry(encodingjson.Default, encodingmsgpack.Default),
			logger:   logger,
			network:  network,
			fs:       rootFS,
		},
		hooks: newHookRegistry(),
	}

	// Release the host services after module close hooks, including on rollback.
	boot.hooks.engine.OnClose(func() error {
		ferretnet.CloseIdleNetworkConnections(network)
		return rootFS.Close()
	})

	for _, mod := range modules {
		if mod == nil {
			return nil, errors.Join(fmt.Errorf("module cannot be nil"), boot.hooks.engine.runCloseHooks())
		}

		if err := mod.Register(boot); err != nil {
			if closeErr := boot.hooks.engine.runCloseHooks(); closeErr != nil {
				return nil, errors.Join(err, fmt.Errorf("close hooks: %w", closeErr))
			}

			return nil, err
		}
	}

	functions, err := boot.host.library.Build()
	if err != nil {
		if closeErr := boot.hooks.engine.runCloseHooks(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("close hooks: %w", closeErr))
		}

		return nil, err
	}

	hooks := boot.hooks.clone()
	if err := hooks.engine.runInitHooks(); err != nil {
		initErr := fmt.Errorf("init hooks: %w", err)
		if closeErr := hooks.engine.runCloseHooks(); closeErr != nil {
			return nil, errors.Join(initErr, fmt.Errorf("close hooks: %w", closeErr))
		}

		return nil, initErr
	}

	return &moduleHost{
		functions: functions,
		params:    boot.host.params.Clone(),
		encoding:  boot.host.encoding.Clone(),
		logger:    boot.host.logger,
		fs:        boot.host.fs,
		network:   network,
		hooks:     hooks,
	}, nil
}

func (b *bootstrap) Host() module.HostContext {
	return b.host
}

func (b *bootstrap) Hooks() module.HookRegistrar {
	return b.hooks
}

func (h *hostContext) Library() runtime.Library {
	return h.library
}

func (h *hostContext) Params() runtime.Params {
	return h.params
}

func (h *hostContext) Encoding() encoding.CodecRegistrar {
	return h.encoding
}

func (h *hostContext) Logger() logging.Logger {
	return h.logger
}

func (h *hostContext) FileSystem() fs.FileSystem {
	return h.fs
}

func (h *hostContext) Network() ferretnet.Network { return h.network }

func (h *moduleHost) runSession(ctx context.Context, fn func(context.Context) error) error {
	runCtx, err := h.hooks.session.runBeforeRunHooks(ctx)
	if err != nil {
		return fmt.Errorf("before run hooks: %w", err)
	}

	callErr := fn(h.extendContext(runCtx))
	afterErr := h.hooks.session.runAfterRunHooks(runCtx, callErr)
	closeErr := h.hooks.session.runCloseHooks()

	return errors.Join(callErr, afterErr, closeErr)
}

func (h *moduleHost) extendContext(ctx context.Context) context.Context {
	ctx = h.logger.WithContext(ctx)
	ctx = encoding.WithRegistry(ctx, h.encoding)
	ctx = fs.WithFileSystem(ctx, h.fs)
	ctx = ferretnet.WithNetwork(ctx, h.network)

	return ctx
}

func (h *moduleHost) close() error {
	if h == nil || h.hooks == nil || h.hooks.engine == nil {
		return nil
	}

	return h.hooks.engine.runCloseHooks()
}
