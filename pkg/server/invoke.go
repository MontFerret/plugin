package server

import (
	"context"

	"github.com/MontFerret/ferret/v2/pkg/runtime"
)

type export struct {
	name  string
	arity int
	call  func(context.Context, []runtime.Value) (runtime.Value, error)
}

func discoverExports(functions *runtime.Functions) map[string]export {
	exports := make(map[string]export)
	if functions == nil {
		return exports
	}

	functions.A0().ForEach(func(fn runtime.Function0, name string) bool {
		exports[name] = export{
			name:  name,
			arity: 0,
			call: func(ctx context.Context, args []runtime.Value) (runtime.Value, error) {
				if err := runtime.ValidateArgs(args, 0, 0); err != nil {
					return runtime.None, err
				}

				return fn(ctx)
			},
		}

		return true
	})

	functions.A1().ForEach(func(fn runtime.Function1, name string) bool {
		exports[name] = export{
			name:  name,
			arity: 1,
			call: func(ctx context.Context, args []runtime.Value) (runtime.Value, error) {
				if err := runtime.ValidateArgs(args, 1, 1); err != nil {
					return runtime.None, err
				}

				return fn(ctx, args[0])
			},
		}

		return true
	})

	functions.A2().ForEach(func(fn runtime.Function2, name string) bool {
		exports[name] = export{
			name:  name,
			arity: 2,
			call: func(ctx context.Context, args []runtime.Value) (runtime.Value, error) {
				if err := runtime.ValidateArgs(args, 2, 2); err != nil {
					return runtime.None, err
				}

				return fn(ctx, args[0], args[1])
			},
		}

		return true
	})

	functions.A3().ForEach(func(fn runtime.Function3, name string) bool {
		exports[name] = export{
			name:  name,
			arity: 3,
			call: func(ctx context.Context, args []runtime.Value) (runtime.Value, error) {
				if err := runtime.ValidateArgs(args, 3, 3); err != nil {
					return runtime.None, err
				}

				return fn(ctx, args[0], args[1], args[2])
			},
		}

		return true
	})

	functions.A4().ForEach(func(fn runtime.Function4, name string) bool {
		exports[name] = export{
			name:  name,
			arity: 4,
			call: func(ctx context.Context, args []runtime.Value) (runtime.Value, error) {
				if err := runtime.ValidateArgs(args, 4, 4); err != nil {
					return runtime.None, err
				}

				return fn(ctx, args[0], args[1], args[2], args[3])
			},
		}

		return true
	})

	functions.Var().ForEach(func(fn runtime.Function, name string) bool {
		exports[name] = export{
			name:  name,
			arity: -1,
			call: func(ctx context.Context, args []runtime.Value) (runtime.Value, error) {
				return fn(ctx, args...)
			},
		}

		return true
	})

	return exports
}

func (e export) parameters() []string {
	if e.arity < 0 {
		return nil
	}

	params := make([]string, e.arity)
	for i := range params {
		params[i] = "arg" + runtime.NewInt(i+1).String()
	}

	return params
}
