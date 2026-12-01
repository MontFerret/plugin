package server

import (
	"github.com/MontFerret/ferret/v2/pkg/runtime"
	"github.com/MontFerret/plugin/internal/valuecodec"
	"github.com/MontFerret/plugin/pkg/protocol"
)

func newCodec(handles *handleRegistry) valuecodec.Codec {
	return valuecodec.Codec{
		ExportHandle: func(value runtime.Value) (*protocol.HandleValue, error) { return handles.add(value).handleValue(), nil },
		ImportHandle: handles.valueFromHandle,
	}
}
