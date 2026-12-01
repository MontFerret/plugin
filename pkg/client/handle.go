package client

import (
	"context"
	"fmt"
	"hash/maphash"
	"reflect"
	"sync"
	"time"

	"github.com/MontFerret/ferret/v2/pkg/runtime"
	"github.com/MontFerret/plugin/pkg/protocol"
)

// A proxy owns one server handle. FQL aliases and shallow copies share it.
type handle struct {
	owner     *remoteModule
	ref       *protocol.HandleValue
	id        uint64
	closeOnce sync.Once
	closeErr  error
}

var _ runtime.Resource = (*handle)(nil)

var handleHashSeed = maphash.MakeSeed()

func (m *remoteModule) importHandle(ref *protocol.HandleValue) (runtime.Value, error) {
	if ref.GetId() == 0 {
		return nil, fmt.Errorf("plugin returned an invalid handle")
	}
	h := &handle{owner: m, ref: ref}
	// Server IDs are scoped to their plugin. Use the live proxy's own identity
	// in the VM, even when two connected plugins both return handle 1.
	h.id = uint64(reflect.ValueOf(h).Pointer())
	return h, nil
}

func (m *remoteModule) exportHandle(v runtime.Value) (*protocol.HandleValue, error) {
	h, ok := v.(*handle)
	if !ok || h.owner != m {
		return nil, fmt.Errorf("%w: %T is not a handle of plugin %s", runtime.ErrInvalidArgument, v, m.Name())
	}
	return h.ref, nil
}

func (h *handle) String() string {
	return fmt.Sprintf("<%s:%s:%d>", h.owner.Name(), h.ref.GetKind(), h.ref.GetId())
}
func (h *handle) Copy() runtime.Value { return h }
func (h *handle) Hash() uint64        { return maphash.Comparable(handleHashSeed, h.id) }
func (h *handle) ResourceID() uint64  { return h.id }

func (h *handle) Close() error {
	h.closeOnce.Do(func() {
		if !h.ref.GetReleasable() {
			return
		}
		// Resource.Close has no context. Cleanup must survive a cancelled run
		// while placing a bound on how long an unresponsive plugin can block it.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		id := h.ref.GetId()
		resp, err := h.owner.rpc.Release(ctx, &protocol.ReleaseRequest{HandleIds: []uint64{id}})
		if err != nil {
			h.closeErr = err
			return
		}
		results := resp.GetResults()
		if len(results) != 1 || results[0].GetHandleId() != id {
			h.closeErr = fmt.Errorf("missing release acknowledgement for handle %d", id)
			return
		}
		h.closeErr = remoteError(results[0].GetError())
	})
	return h.closeErr
}
