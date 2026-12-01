package server

import (
	"context"
	"errors"
	"slices"

	"github.com/MontFerret/ferret/v2/pkg/module"
)

type hookRegistry struct {
	engine  *engineHookRegistry
	plan    *planHookRegistry
	session *sessionHookRegistry
}

type engineHookRegistry struct {
	onInit  []module.EngineInitHook
	onClose []module.EngineCloseHook
}

type planHookRegistry struct {
	beforeCompile []module.BeforeCompileHook
	afterCompile  []module.AfterCompileHook
	onClose       []module.PlanCloseHook
}

type sessionHookRegistry struct {
	beforeRun []module.BeforeRunHook
	afterRun  []module.AfterRunHook
	onClose   []module.SessionCloseHook
}

func newHookRegistry() *hookRegistry {
	return &hookRegistry{
		engine:  &engineHookRegistry{},
		plan:    &planHookRegistry{},
		session: &sessionHookRegistry{},
	}
}

func (h *hookRegistry) Engine() module.EngineHookRegistrar {
	return h.engine
}

func (h *hookRegistry) Plan() module.PlanHookRegistrar {
	return h.plan
}

func (h *hookRegistry) Session() module.SessionHookRegistrar {
	return h.session
}

func (h *hookRegistry) clone() *hookRegistry {
	return &hookRegistry{
		engine:  h.engine.clone(),
		plan:    h.plan.clone(),
		session: h.session.clone(),
	}
}

func (h *engineHookRegistry) OnInit(hook module.EngineInitHook) {
	if hook != nil {
		h.onInit = append(h.onInit, hook)
	}
}

func (h *engineHookRegistry) OnClose(hook module.EngineCloseHook) {
	if hook != nil {
		h.onClose = append(h.onClose, hook)
	}
}

func (h *engineHookRegistry) clone() *engineHookRegistry {
	return &engineHookRegistry{
		onInit:  slices.Clone(h.onInit),
		onClose: slices.Clone(h.onClose),
	}
}

func (h *engineHookRegistry) runInitHooks() error {
	for _, hook := range h.onInit {
		if err := hook(); err != nil {
			return err
		}
	}

	return nil
}

func (h *engineHookRegistry) runCloseHooks() error {
	errs := make([]error, 0, len(h.onClose))
	for i := len(h.onClose) - 1; i >= 0; i-- {
		if err := h.onClose[i](); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (h *planHookRegistry) BeforeCompile(hook module.BeforeCompileHook) {
	if hook != nil {
		h.beforeCompile = append(h.beforeCompile, hook)
	}
}

func (h *planHookRegistry) AfterCompile(hook module.AfterCompileHook) {
	if hook != nil {
		h.afterCompile = append(h.afterCompile, hook)
	}
}

func (h *planHookRegistry) OnClose(hook module.PlanCloseHook) {
	if hook != nil {
		h.onClose = append(h.onClose, hook)
	}
}

func (h *planHookRegistry) clone() *planHookRegistry {
	return &planHookRegistry{
		beforeCompile: slices.Clone(h.beforeCompile),
		afterCompile:  slices.Clone(h.afterCompile),
		onClose:       slices.Clone(h.onClose),
	}
}

func (h *sessionHookRegistry) BeforeRun(hook module.BeforeRunHook) {
	if hook != nil {
		h.beforeRun = append(h.beforeRun, hook)
	}
}

func (h *sessionHookRegistry) AfterRun(hook module.AfterRunHook) {
	if hook != nil {
		h.afterRun = append(h.afterRun, hook)
	}
}

func (h *sessionHookRegistry) OnClose(hook module.SessionCloseHook) {
	if hook != nil {
		h.onClose = append(h.onClose, hook)
	}
}

func (h *sessionHookRegistry) clone() *sessionHookRegistry {
	return &sessionHookRegistry{
		beforeRun: slices.Clone(h.beforeRun),
		afterRun:  slices.Clone(h.afterRun),
		onClose:   slices.Clone(h.onClose),
	}
}

func (h *sessionHookRegistry) runBeforeRunHooks(ctx context.Context) (context.Context, error) {
	for _, hook := range h.beforeRun {
		next, err := hook(ctx)
		if err != nil {
			return next, err
		}
		ctx = next
	}

	return ctx, nil
}

func (h *sessionHookRegistry) runAfterRunHooks(ctx context.Context, runErr error) error {
	errs := make([]error, 0, len(h.afterRun))
	for i := len(h.afterRun) - 1; i >= 0; i-- {
		if err := h.afterRun[i](ctx, runErr); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (h *sessionHookRegistry) runCloseHooks() error {
	errs := make([]error, 0, len(h.onClose))
	for i := len(h.onClose) - 1; i >= 0; i-- {
		if err := h.onClose[i](); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}
