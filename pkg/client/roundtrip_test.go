package client_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MontFerret/ferret/v2"
	"github.com/MontFerret/ferret/v2/pkg/module"
	"github.com/MontFerret/ferret/v2/pkg/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/MontFerret/plugin/pkg/client"
	"github.com/MontFerret/plugin/pkg/protocol"
	"github.com/MontFerret/plugin/pkg/server"
)

const fixtureEnv = "FERRET_CURSOR_FIXTURE"

// TestCursorPluginProcess serves the fixture from a second, race-instrumented
// copy of the test binary. Stdout's first line is its bound loopback address.
func TestCursorPluginProcess(t *testing.T) {
	if os.Getenv(fixtureEnv) != "1" {
		t.Skip("subprocess entry point")
	}
	probe := &probeModule{}
	srv, err := server.New(server.Config{Name: "cursor-fixture", Modules: []module.Module{probe}})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println(listener.Addr())
	if err := srv.Serve(context.Background(), listener); err != nil {
		t.Fatal(err)
	}
}

func startFixture(t *testing.T, ctx context.Context, opts ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCursorPluginProcess$")
	cmd.Env = append(os.Environ(), fixtureEnv+"=1")
	cmd.Stderr = os.Stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var conn *grpc.ClientConn
	t.Cleanup(func() {
		if conn != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, err := protocol.NewPluginClient(conn).Shutdown(stopCtx, &protocol.ShutdownRequest{})
			cancel()
			_ = conn.Close()
			if err != nil {
				t.Errorf("stop fixture: %v", err)
				_ = cmd.Process.Kill()
			}
		} else {
			_ = cmd.Process.Kill()
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("fixture exit: %v", err)
		}
	})
	addr, err := bufio.NewReader(pipe).ReadString('\n')
	if err != nil {
		t.Fatalf("read fixture address: %v", err)
	}
	opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	conn, err = grpc.NewClient(strings.TrimSpace(addr), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestCursorRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	// Record the wire IDs independently of the fixture's cursor identities.
	var releases []uint64
	conn := startFixture(t, ctx, grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if release, ok := req.(*protocol.ReleaseRequest); ok {
			releases = append(releases, release.HandleIds...)
		}
		return invoke(ctx, method, req, reply, cc, opts...)
	}))
	mod, err := client.Discover(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := ferret.New(ferret.WithModules(mod))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	run := func(query, want string) {
		t.Helper()
		output, err := engine.Run(ctx, ferret.NewAnonymousSource(query))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := output.Close(); err != nil {
				t.Error(err)
			}
		}()
		content, err := output.Collect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(content.Data); got != want {
			t.Fatalf("FQL returned %s, want %s", got, want)
		}
	}
	run(`
		LET cursor = PROBE::OPEN()
		LET other = cursor
		LET first = PROBE::TAKE(cursor)
		LET second = PROBE::TAKE(other)
		RETURN [first, second]`, "[1,2]")

	// Ask the running child for its own observations. Neither closing the
	// engine nor terminating the plugin may supply the missing release.
	run(`RETURN PROBE::STATS()`, `"opened=1 closed=1 live=0 takes=[1 1]"`)

	run(`
		LET a = PROBE::OPEN()
		LET b = PROBE::OPEN()
		LET x = PROBE::TAKE(a)
		LET y = PROBE::TAKE(b)
		LET z = PROBE::TAKE(a)
		RETURN [x, y, z]`, "[1,1,2]")
	run(`RETURN PROBE::STATS()`, `"opened=3 closed=3 live=0 takes=[1 1 2 3 2]"`)
	slices.Sort(releases)
	if len(releases) != 3 || len(slices.Compact(releases)) != 3 {
		t.Fatalf("wire release IDs = %v, want three distinct IDs", releases)
	}
	rpc := protocol.NewPluginClient(conn)
	for _, id := range releases {
		response, err := rpc.Operate(ctx, &protocol.OperateRequest{HandleId: id})
		if err != nil {
			t.Fatal(err)
		}
		if response.GetError().GetCode() != "NOT_FOUND" {
			t.Fatalf("released handle %d is still registered: %v", id, response)
		}
	}
}

// Fixture counters and TAKE identities are recorded inside the plugin process.
type probeModule struct {
	mu             sync.Mutex
	opened, closed int
	takes          []int
}

func (*probeModule) Name() string { return "probe" }
func (p *probeModule) Register(boot module.Bootstrap) error {
	fns := boot.Host().Library().Namespace("PROBE").Function()
	fns.A0().Add("OPEN", func(context.Context) (runtime.Value, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.opened++
		return &probeCursor{owner: p, id: p.opened}, nil
	})
	fns.A1().Add("TAKE", func(_ context.Context, arg runtime.Value) (runtime.Value, error) {
		c, ok := arg.(*probeCursor)
		if !ok || c.owner != p {
			return nil, fmt.Errorf("expected a cursor owned by this plugin, got %T", arg)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if c.closed {
			return nil, fmt.Errorf("cursor %d already closed", c.id)
		}
		p.takes = append(p.takes, c.id)
		c.pos++
		return c.pos, nil
	})
	fns.A0().Add("STATS", func(context.Context) (runtime.Value, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		return runtime.NewString(fmt.Sprintf("opened=%d closed=%d live=%d takes=%v", p.opened, p.closed, p.opened-p.closed, p.takes)), nil
	})
	return nil
}

type probeCursor struct {
	owner  *probeModule
	id     int
	pos    runtime.Int
	closed bool
}

func (c *probeCursor) String() string      { return fmt.Sprintf("cursor %d", c.id) }
func (c *probeCursor) Hash() uint64        { return uint64(c.id) }
func (c *probeCursor) Copy() runtime.Value { return c }
func (c *probeCursor) Close() error {
	c.owner.mu.Lock()
	defer c.owner.mu.Unlock()
	c.owner.closed++
	if c.closed {
		return fmt.Errorf("duplicate close on cursor %d", c.id)
	}
	c.closed = true
	return nil
}
