package valuecodec

import (
	"context"
	"fmt"

	"github.com/MontFerret/ferret/v2/pkg/runtime"

	"github.com/MontFerret/plugin/pkg/protocol"
)

// Codec converts transport values by value and delegates live handles to their owner.
type Codec struct {
	ExportHandle func(runtime.Value) (*protocol.HandleValue, error)
	ImportHandle func(*protocol.HandleValue) (runtime.Value, error)
}

func (c Codec) Encode(ctx context.Context, value runtime.Value) (*protocol.Value, error) {
	if value == nil || value == runtime.None {
		return Null(), nil
	}

	switch v := value.(type) {
	case runtime.Boolean:
		return &protocol.Value{Kind: &protocol.Value_BoolValue{BoolValue: bool(v)}}, nil
	case runtime.Int:
		return &protocol.Value{Kind: &protocol.Value_IntValue{IntValue: int64(v)}}, nil
	case runtime.Float:
		return &protocol.Value{Kind: &protocol.Value_FloatValue{FloatValue: float64(v)}}, nil
	case runtime.String:
		return &protocol.Value{Kind: &protocol.Value_StringValue{StringValue: string(v)}}, nil
	case runtime.Binary:
		data := append([]byte(nil), []byte(v)...)
		return &protocol.Value{Kind: &protocol.Value_BytesValue{BytesValue: data}}, nil
	case *runtime.Array:
		return c.encodeArray(ctx, v)
	case *runtime.Object:
		return c.encodeObject(ctx, v)
	default:
		handle, err := c.ExportHandle(value)
		if err != nil {
			return nil, err
		}
		return &protocol.Value{Kind: &protocol.Value_HandleValue{HandleValue: handle}}, nil
	}
}

func Null() *protocol.Value {
	return &protocol.Value{Kind: &protocol.Value_NullValue{NullValue: &protocol.NullValue{}}}
}

func (c Codec) encodeArray(ctx context.Context, arr *runtime.Array) (*protocol.Value, error) {
	length, err := arr.Length(ctx)
	if err != nil {
		return nil, err
	}

	values := make([]*protocol.Value, 0, int(length))
	for i := runtime.Int(0); i < length; i++ {
		item, err := arr.At(ctx, i)
		if err != nil {
			return nil, err
		}

		encoded, err := c.Encode(ctx, item)
		if err != nil {
			return nil, err
		}

		values = append(values, encoded)
	}

	return &protocol.Value{
		Kind: &protocol.Value_ArrayValue{
			ArrayValue: &protocol.ArrayValue{Values: values},
		},
	}, nil
}

func (c Codec) encodeObject(ctx context.Context, obj *runtime.Object) (*protocol.Value, error) {
	entries := make([]*protocol.ObjectEntry, 0)

	err := obj.ForEach(ctx, func(ctx context.Context, value, key runtime.Value) (runtime.Boolean, error) {
		encoded, err := c.Encode(ctx, value)
		if err != nil {
			return runtime.False, err
		}

		entries = append(entries, &protocol.ObjectEntry{
			Key:   key.String(),
			Value: encoded,
		})

		return runtime.True, nil
	})
	if err != nil {
		return nil, err
	}

	return &protocol.Value{
		Kind: &protocol.Value_ObjectValue{
			ObjectValue: &protocol.ObjectValue{Entries: entries},
		},
	}, nil
}

func (c Codec) Decode(ctx context.Context, value *protocol.Value) (runtime.Value, error) {
	if value == nil || value.GetNullValue() != nil {
		return runtime.None, nil
	}

	switch kind := value.GetKind().(type) {
	case *protocol.Value_BoolValue:
		return runtime.NewBoolean(kind.BoolValue), nil
	case *protocol.Value_IntValue:
		return runtime.NewInt64(kind.IntValue), nil
	case *protocol.Value_FloatValue:
		return runtime.NewFloat(kind.FloatValue), nil
	case *protocol.Value_StringValue:
		return runtime.NewString(kind.StringValue), nil
	case *protocol.Value_BytesValue:
		return runtime.NewBinary(append([]byte(nil), kind.BytesValue...)), nil
	case *protocol.Value_ArrayValue:
		return c.decodeArray(ctx, kind.ArrayValue)
	case *protocol.Value_ObjectValue:
		return c.decodeObject(ctx, kind.ObjectValue)
	case *protocol.Value_HandleValue:
		return c.ImportHandle(kind.HandleValue)
	default:
		return runtime.None, fmt.Errorf("%w: unsupported value kind %T", runtime.ErrInvalidArgument, kind)
	}
}

func (c Codec) decodeArray(ctx context.Context, value *protocol.ArrayValue) (runtime.Value, error) {
	if value == nil {
		return runtime.EmptyArray(), nil
	}

	arr := runtime.NewArray(len(value.GetValues()))
	for _, input := range value.GetValues() {
		decoded, err := c.Decode(ctx, input)
		if err != nil {
			return runtime.None, err
		}

		if err := arr.Append(ctx, decoded); err != nil {
			return runtime.None, err
		}
	}

	return arr, nil
}

func (c Codec) decodeObject(ctx context.Context, value *protocol.ObjectValue) (runtime.Value, error) {
	obj := runtime.NewObject()
	if value == nil {
		return obj, nil
	}

	for _, entry := range value.GetEntries() {
		decoded, err := c.Decode(ctx, entry.GetValue())
		if err != nil {
			return runtime.None, err
		}

		if err := obj.Set(ctx, runtime.NewString(entry.GetKey()), decoded); err != nil {
			return runtime.None, err
		}
	}

	return obj, nil
}
