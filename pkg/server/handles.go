package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"sync"

	"github.com/MontFerret/ferret/v2/pkg/runtime"

	"github.com/MontFerret/plugin/pkg/protocol"
)

// MethodCaller is an optional runtime value capability for protocol CallMethod.
type MethodCaller interface {
	CallMethod(ctx context.Context, name string, args ...runtime.Value) (runtime.Value, error)
}

type handleRegistry struct {
	mu      sync.RWMutex
	nextID  uint64
	entries map[uint64]*handleEntry
}

type handleEntry struct {
	mu    sync.Mutex
	id    uint64
	value runtime.Value
	iter  runtime.Iterator
}

func newHandleRegistry() *handleRegistry {
	return &handleRegistry{
		nextID:  1,
		entries: make(map[uint64]*handleEntry),
	}
}

func (r *handleRegistry) add(value runtime.Value) *handleEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	id := r.nextID
	r.nextID++

	entry := &handleEntry{
		id:    id,
		value: value,
	}
	r.entries[id] = entry

	return entry
}

func (r *handleRegistry) get(id uint64) (*handleEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	entry, ok := r.entries[id]

	return entry, ok
}

func (r *handleRegistry) release(id uint64) error {
	r.mu.Lock()
	entry, ok := r.entries[id]
	if ok {
		delete(r.entries, id)
	}
	r.mu.Unlock()

	if !ok {
		return notFound("handle %d not found", id)
	}

	return entry.close()
}

func (r *handleRegistry) closeAll() error {
	r.mu.Lock()
	entries := make([]*handleEntry, 0, len(r.entries))
	for id, entry := range r.entries {
		entries = append(entries, entry)
		delete(r.entries, id)
	}
	r.mu.Unlock()

	errs := make([]error, 0, len(entries))
	for _, entry := range entries {
		if err := entry.close(); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (e *handleEntry) close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	errs := make([]error, 0, 2)

	if e.iter != nil {
		if closer, ok := e.iter.(io.Closer); ok {
			if !sameValue(e.iter, e.value) {
				if err := closer.Close(); err != nil {
					errs = append(errs, err)
				}
			}
		}
		e.iter = nil
	}

	if closer, ok := e.value.(io.Closer); ok {
		if err := closer.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func sameValue(left, right any) bool {
	if left == nil || right == nil {
		return left == right
	}

	leftValue := reflect.ValueOf(left)
	rightValue := reflect.ValueOf(right)
	if !leftValue.Type().Comparable() || !rightValue.Type().Comparable() {
		return false
	}

	if leftValue.Type() != rightValue.Type() {
		return false
	}

	return left == right
}

func (e *handleEntry) handleValue() *protocol.HandleValue {
	return &protocol.HandleValue{
		Id:           e.id,
		Kind:         runtime.TypeOf(e.value).Name(),
		Capabilities: handleCapabilities(e.value),
		Releasable:   true,
		Metadata: map[string]string{
			"type": runtime.TypeOf(e.value).Name(),
		},
	}
}

func handleCapabilities(value runtime.Value) []protocol.HandleCapability {
	caps := make([]protocol.HandleCapability, 0, 4)

	if _, ok := value.(runtime.KeyReadable); ok {
		caps = append(caps, protocol.HandleCapability_HANDLE_CAPABILITY_GET_MEMBER)
	}

	if _, ok := value.(MethodCaller); ok {
		caps = append(caps, protocol.HandleCapability_HANDLE_CAPABILITY_CALL_METHOD)
	}

	if _, ok := value.(runtime.Iterator); ok {
		caps = append(caps, protocol.HandleCapability_HANDLE_CAPABILITY_ITERATE)
	} else if _, ok := value.(runtime.Iterable); ok {
		caps = append(caps, protocol.HandleCapability_HANDLE_CAPABILITY_ITERATE)
	}

	if _, ok := value.(io.Closer); ok {
		caps = append(caps, protocol.HandleCapability_HANDLE_CAPABILITY_CLOSE)
	}

	sort.Slice(caps, func(i, j int) bool {
		return caps[i] < caps[j]
	})

	return caps
}

func (r *handleRegistry) valueFromHandle(input *protocol.HandleValue) (runtime.Value, error) {
	if input == nil {
		return runtime.None, invalidArgument("handle value is nil")
	}

	entry, ok := r.get(input.GetId())
	if !ok {
		return runtime.None, notFound("handle %d not found", input.GetId())
	}

	return entry.value, nil
}

func (r *handleRegistry) ensureIterator(ctx context.Context, entry *handleEntry) (runtime.Iterator, error) {
	if entry.iter != nil {
		return entry.iter, nil
	}

	if iterator, ok := entry.value.(runtime.Iterator); ok {
		entry.iter = iterator
		return iterator, nil
	}

	iterable, ok := entry.value.(runtime.Iterable)
	if !ok {
		return nil, notSupported("handle %d does not support iteration", entry.id)
	}

	iterator, err := iterable.Iterate(ctx)
	if err != nil {
		return nil, err
	}

	if iterator == nil {
		return nil, fmt.Errorf("iterable returned nil iterator")
	}

	entry.iter = iterator

	return iterator, nil
}
