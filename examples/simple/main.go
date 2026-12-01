package main

import (
	"context"
	"hash/fnv"
	"io"
	"log"

	"github.com/MontFerret/ferret/v2/pkg/module"
	"github.com/MontFerret/ferret/v2/pkg/runtime"

	"github.com/MontFerret/plugin/pkg/server"
)

func main() {
	err := server.Serve(server.Config{
		Name:    "example",
		Version: "0.1.0",
		Addr:    "127.0.0.1:50051",
		Modules: []module.Module{
			exampleModule{},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

type exampleModule struct{}

func (exampleModule) Name() string {
	return "example"
}

func (exampleModule) Register(boot module.Bootstrap) error {
	ns := boot.Host().Library().Namespace("EXAMPLE")

	ns.Function().A1().Add("ECHO", func(_ context.Context, arg runtime.Value) (runtime.Value, error) {
		return arg, nil
	})

	ns.Function().A0().Add("COUNTER", func(context.Context) (runtime.Value, error) {
		return &counterHandle{}, nil
	})

	return nil
}

type counterHandle struct {
	value  runtime.Int
	closed bool
}

func (c *counterHandle) String() string {
	return c.value.String()
}

func (c *counterHandle) Hash() uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(c.String()))

	return h.Sum64()
}

func (c *counterHandle) Copy() runtime.Value {
	return c
}

func (c *counterHandle) Get(context.Context, runtime.Value) (runtime.Value, error) {
	return c.value, nil
}

func (c *counterHandle) CallMethod(_ context.Context, name string, args ...runtime.Value) (runtime.Value, error) {
	switch name {
	case "inc":
		c.value++
		return c.value, nil
	default:
		return runtime.None, runtime.Error(runtime.ErrNotFound, name)
	}
}

func (c *counterHandle) Iterate(context.Context) (runtime.Iterator, error) {
	return &counterIterator{counter: c}, nil
}

func (c *counterHandle) Close() error {
	c.closed = true
	return nil
}

type counterIterator struct {
	counter *counterHandle
	done    bool
}

func (i *counterIterator) Next(context.Context) (runtime.Value, runtime.Value, error) {
	if i.done {
		return runtime.None, runtime.None, io.EOF
	}

	i.done = true
	return i.counter.value, runtime.ZeroInt, nil
}
