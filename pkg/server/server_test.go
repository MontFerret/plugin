package server

import (
	"context"
	"errors"
	"hash/fnv"
	"io"
	"net"
	"reflect"
	"sort"
	"sync"
	"testing"

	"github.com/MontFerret/ferret/v2/pkg/module"
	"github.com/MontFerret/ferret/v2/pkg/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/MontFerret/plugin/pkg/protocol"
)

type contextKey string

const hookContextKey contextKey = "hook"

type testModule struct {
	state     *statefulValue
	afterRuns int
	closeRuns int
	closeMu   sync.Mutex
}

func (m *testModule) Name() string {
	return "test"
}

func (m *testModule) Register(boot module.Bootstrap) error {
	ns := boot.Host().Library().Namespace("TEST")

	ns.Function().A0().Add("HELLO", func(context.Context) (runtime.Value, error) {
		return runtime.NewString("hello"), nil
	})

	ns.Function().A1().Add("ECHO", func(_ context.Context, arg runtime.Value) (runtime.Value, error) {
		return arg, nil
	})

	ns.Function().A2().Add("ADD", func(_ context.Context, left, right runtime.Value) (runtime.Value, error) {
		l, ok := left.(runtime.Int)
		if !ok {
			return runtime.None, runtime.ArgTypeError(left, 0, runtime.TypeInt)
		}

		r, ok := right.(runtime.Int)
		if !ok {
			return runtime.None, runtime.ArgTypeError(right, 1, runtime.TypeInt)
		}

		return l + r, nil
	})

	ns.Function().A0().Add("HOOKED", func(ctx context.Context) (runtime.Value, error) {
		value, _ := ctx.Value(hookContextKey).(string)
		return runtime.NewString(value), nil
	})

	ns.Function().A0().Add("HANDLE", func(context.Context) (runtime.Value, error) {
		m.state = &statefulValue{
			name:  "state",
			items: []runtime.Value{runtime.NewString("a"), runtime.NewString("b"), runtime.NewString("c")},
		}

		return m.state, nil
	})

	ns.Function().Var().Add("COUNT", func(_ context.Context, args ...runtime.Value) (runtime.Value, error) {
		return runtime.NewInt(len(args)), nil
	})

	boot.Hooks().Session().BeforeRun(func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, hookContextKey, "hooked"), nil
	})
	boot.Hooks().Session().AfterRun(func(context.Context, error) error {
		m.closeMu.Lock()
		defer m.closeMu.Unlock()
		m.afterRuns++
		return nil
	})
	boot.Hooks().Session().OnClose(func() error {
		m.closeMu.Lock()
		defer m.closeMu.Unlock()
		m.closeRuns++
		return nil
	})

	return nil
}

type statefulValue struct {
	name   string
	count  runtime.Int
	pos    int
	items  []runtime.Value
	closed bool
}

func (s *statefulValue) String() string {
	return s.name
}

func (s *statefulValue) Hash() uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s.name))
	return h.Sum64()
}

func (s *statefulValue) Copy() runtime.Value {
	return s
}

func (s *statefulValue) Get(_ context.Context, key runtime.Value) (runtime.Value, error) {
	switch key.String() {
	case "name":
		return runtime.NewString(s.name), nil
	case "count":
		return s.count, nil
	default:
		return runtime.None, nil
	}
}

func (s *statefulValue) CallMethod(_ context.Context, name string, args ...runtime.Value) (runtime.Value, error) {
	switch name {
	case "add":
		if err := runtime.ValidateArgs(args, 1, 1); err != nil {
			return runtime.None, err
		}

		amount, ok := args[0].(runtime.Int)
		if !ok {
			return runtime.None, runtime.ArgTypeError(args[0], 0, runtime.TypeInt)
		}

		s.count += amount

		return s.count, nil
	default:
		return runtime.None, runtime.Error(runtime.ErrNotFound, name)
	}
}

func (s *statefulValue) Iterate(context.Context) (runtime.Iterator, error) {
	return s, nil
}

func (s *statefulValue) Next(context.Context) (runtime.Value, runtime.Value, error) {
	if s.pos >= len(s.items) {
		return runtime.None, runtime.None, io.EOF
	}

	idx := s.pos
	s.pos++

	return s.items[idx], runtime.NewInt(idx), nil
}

func (s *statefulValue) Close() error {
	s.closed = true
	return nil
}

func TestCodecRoundTripTransportValues(t *testing.T) {
	ctx := context.Background()
	c := newCodec(newHandleRegistry())

	obj := runtime.NewObject()
	if err := obj.Set(ctx, runtime.NewString("nested"), runtime.NewArrayWith(runtime.NewInt(7), runtime.NewString("x"))); err != nil {
		t.Fatal(err)
	}

	inputs := []runtime.Value{
		runtime.None,
		runtime.True,
		runtime.NewInt(42),
		runtime.NewFloat(1.25),
		runtime.NewString("ferret"),
		runtime.NewBinary([]byte("bytes")),
		runtime.NewArrayWith(runtime.NewString("a"), runtime.NewInt(2)),
		obj,
	}

	for _, input := range inputs {
		encoded, err := c.Encode(ctx, input)
		if err != nil {
			t.Fatalf("encode %T: %v", input, err)
		}

		decoded, err := c.Decode(ctx, encoded)
		if err != nil {
			t.Fatalf("decode %T: %v", input, err)
		}

		order, err := runtime.CompareValues(ctx, input, decoded)
		if err != nil {
			t.Fatal(err)
		}
		if order != 0 {
			t.Fatalf("round trip %T = %v, want %v", input, decoded, input)
		}
	}
}

func TestCodecEncodesNonTransportableValuesAsHandles(t *testing.T) {
	ctx := context.Background()
	handles := newHandleRegistry()
	c := newCodec(handles)
	state := &statefulValue{name: "state"}

	encoded, err := c.Encode(ctx, state)
	if err != nil {
		t.Fatal(err)
	}

	handle := encoded.GetHandleValue()
	if handle == nil {
		t.Fatalf("expected handle value, got %T", encoded.GetKind())
	}

	if handle.GetId() == 0 {
		t.Fatal("expected non-zero handle id")
	}

	decoded, err := c.Decode(ctx, encoded)
	if err != nil {
		t.Fatal(err)
	}

	if decoded != state {
		t.Fatalf("decoded handle = %p, want %p", decoded, state)
	}
}

func TestHandleRegistryReleaseClosesAndRemovesHandles(t *testing.T) {
	handles := newHandleRegistry()
	state := &statefulValue{name: "state"}
	entry := handles.add(state)

	if err := handles.release(entry.id); err != nil {
		t.Fatal(err)
	}

	if !state.closed {
		t.Fatal("release did not close handle value")
	}

	if _, ok := handles.get(entry.id); ok {
		t.Fatal("released handle is still registered")
	}

	err := handles.release(entry.id)
	if errorResponse(err).GetCode() != errCodeNotFound {
		t.Fatalf("second release code = %q, want %q", errorResponse(err).GetCode(), errCodeNotFound)
	}
}

func TestRuntimeErrorMapping(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{runtime.ErrInvalidArgument, errCodeInvalidArgument},
		{runtime.ErrNotFound, errCodeNotFound},
		{runtime.ErrNotSupported, errCodeNotSupported},
		{errors.New("boom"), errCodeInternal},
	}

	for _, test := range tests {
		if got := errorResponse(test.err).GetCode(); got != test.code {
			t.Fatalf("errorResponse(%v).Code = %q, want %q", test.err, got, test.code)
		}
	}
}

func TestServerEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mod := &testModule{}
	srv, err := New(Config{
		Name:        "test-plugin",
		Version:     "0.1.0",
		Description: "test plugin",
		Modules:     []module.Module{mod},
	})
	if err != nil {
		t.Fatal(err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ctx, lis)
	}()

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	client := protocol.NewPluginClient(conn)

	handshake, err := client.Handshake(ctx, &protocol.HandshakeRequest{ProtocolVersion: protocol.Version})
	if err != nil {
		t.Fatal(err)
	}
	if handshake.GetError() != nil {
		t.Fatalf("handshake error: %v", handshake.GetError())
	}
	if handshake.GetPluginName() != "test-plugin" {
		t.Fatalf("plugin name = %q", handshake.GetPluginName())
	}

	describe, err := client.Describe(ctx, &protocol.DescribeRequest{})
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(describe.GetFunctions()))
	for _, fn := range describe.GetFunctions() {
		names = append(names, fn.GetName())
	}
	sort.Strings(names)

	wantNames := []string{"TEST::ADD", "TEST::COUNT", "TEST::ECHO", "TEST::HANDLE", "TEST::HELLO", "TEST::HOOKED"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("function names = %#v, want %#v", names, wantNames)
	}

	add, err := client.Invoke(ctx, &protocol.InvokeRequest{
		ExportName: "TEST::ADD",
		Args: []*protocol.Value{
			{Kind: &protocol.Value_IntValue{IntValue: 2}},
			{Kind: &protocol.Value_IntValue{IntValue: 3}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if add.GetError() != nil {
		t.Fatalf("add error: %v", add.GetError())
	}
	if got := add.GetResult().GetIntValue(); got != 5 {
		t.Fatalf("add result = %d, want 5", got)
	}

	hooked, err := client.Invoke(ctx, &protocol.InvokeRequest{ExportName: "TEST::HOOKED"})
	if err != nil {
		t.Fatal(err)
	}
	if got := hooked.GetResult().GetStringValue(); got != "hooked" {
		t.Fatalf("hooked result = %q, want hooked", got)
	}
	if mod.afterRuns == 0 || mod.closeRuns == 0 {
		t.Fatalf("session hooks did not run: after=%d close=%d", mod.afterRuns, mod.closeRuns)
	}

	handleResponse, err := client.Invoke(ctx, &protocol.InvokeRequest{ExportName: "TEST::HANDLE"})
	if err != nil {
		t.Fatal(err)
	}
	handle := handleResponse.GetResult().GetHandleValue()
	if handle == nil {
		t.Fatalf("handle response result = %T, want handle", handleResponse.GetResult().GetKind())
	}

	if !hasCapability(handle, protocol.HandleCapability_HANDLE_CAPABILITY_GET_MEMBER) ||
		!hasCapability(handle, protocol.HandleCapability_HANDLE_CAPABILITY_CALL_METHOD) ||
		!hasCapability(handle, protocol.HandleCapability_HANDLE_CAPABILITY_ITERATE) ||
		!hasCapability(handle, protocol.HandleCapability_HANDLE_CAPABILITY_CLOSE) {
		t.Fatalf("handle capabilities = %#v", handle.GetCapabilities())
	}

	member, err := client.Operate(ctx, &protocol.OperateRequest{
		HandleId: handle.GetId(),
		Operation: &protocol.Operation{Kind: &protocol.Operation_GetMember{
			GetMember: &protocol.GetMember{Name: "name"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := member.GetValue().GetStringValue(); got != "state" {
		t.Fatalf("get member result = %q, want state", got)
	}

	method, err := client.Operate(ctx, &protocol.OperateRequest{
		HandleId: handle.GetId(),
		Operation: &protocol.Operation{Kind: &protocol.Operation_CallMethod{
			CallMethod: &protocol.CallMethod{
				Name: "add",
				Args: []*protocol.Value{{Kind: &protocol.Value_IntValue{IntValue: 4}}},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := method.GetValue().GetIntValue(); got != 4 {
		t.Fatalf("call method result = %d, want 4", got)
	}

	iter, err := client.Operate(ctx, &protocol.OperateRequest{
		HandleId: handle.GetId(),
		Operation: &protocol.Operation{Kind: &protocol.Operation_IterNext{
			IterNext: &protocol.IterNext{Count: 2},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if iter.GetError() != nil {
		t.Fatalf("iter error: %v", iter.GetError())
	}
	if got := len(iter.GetIteration().GetItems()); got != 2 {
		t.Fatalf("iteration item count = %d, want 2", got)
	}
	if got := iter.GetIteration().GetItems()[0].GetStringValue(); got != "a" {
		t.Fatalf("first iter item = %q, want a", got)
	}

	release, err := client.Release(ctx, &protocol.ReleaseRequest{HandleIds: []uint64{handle.GetId()}})
	if err != nil {
		t.Fatal(err)
	}
	if release.GetResults()[0].GetError() != nil {
		t.Fatalf("release error: %v", release.GetResults()[0].GetError())
	}
	if mod.state == nil || !mod.state.closed {
		t.Fatal("release did not close stateful handle")
	}

	missing, err := client.Operate(ctx, &protocol.OperateRequest{
		HandleId: handle.GetId(),
		Operation: &protocol.Operation{Kind: &protocol.Operation_GetMember{
			GetMember: &protocol.GetMember{Name: "name"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if missing.GetError().GetCode() != errCodeNotFound {
		t.Fatalf("missing handle code = %q, want %q", missing.GetError().GetCode(), errCodeNotFound)
	}

	health, err := client.Health(ctx, &protocol.HealthRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if health.GetStatus() != protocol.HealthStatus_HEALTH_STATUS_OK {
		t.Fatalf("health = %s, want OK", health.GetStatus())
	}

	if err := srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-serveErr; err != nil {
		t.Fatal(err)
	}
}

func hasCapability(handle *protocol.HandleValue, cap protocol.HandleCapability) bool {
	for _, current := range handle.GetCapabilities() {
		if current == cap {
			return true
		}
	}

	return false
}
