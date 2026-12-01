package server

import (
	"errors"
	"fmt"

	"github.com/MontFerret/ferret/v2/pkg/runtime"

	"github.com/MontFerret/plugin/pkg/protocol"
)

const (
	errCodeInvalidArgument = "INVALID_ARGUMENT"
	errCodeInternal        = "INTERNAL"
	errCodeNotFound        = "NOT_FOUND"
	errCodeNotSupported    = "NOT_SUPPORTED"
	errCodeUnavailable     = "UNAVAILABLE"
)

type protocolError struct {
	code      string
	message   string
	retryable bool
	details   []*protocol.ErrorDetail
}

func (e *protocolError) Error() string {
	return e.message
}

func invalidArgument(format string, args ...any) error {
	return protocolErr(errCodeInvalidArgument, format, args...)
}

func notFound(format string, args ...any) error {
	return protocolErr(errCodeNotFound, format, args...)
}

func notSupported(format string, args ...any) error {
	return protocolErr(errCodeNotSupported, format, args...)
}

func unavailable(format string, args ...any) error {
	return protocolErr(errCodeUnavailable, format, args...)
}

func protocolErr(code, format string, args ...any) error {
	return &protocolError{
		code:    code,
		message: fmt.Sprintf(format, args...),
	}
}

func errorResponse(err error) *protocol.Error {
	if err == nil {
		return nil
	}

	var perr *protocolError
	if errors.As(err, &perr) {
		return &protocol.Error{
			Code:      perr.code,
			Message:   perr.message,
			Retryable: perr.retryable,
			Details:   perr.details,
		}
	}

	return &protocol.Error{
		Code:    runtimeErrorCode(err),
		Message: err.Error(),
	}
}

func runtimeErrorCode(err error) string {
	switch {
	case errors.Is(err, runtime.ErrInvalidArgument),
		errors.Is(err, runtime.ErrInvalidArgumentNumber),
		errors.Is(err, runtime.ErrInvalidArgumentType),
		errors.Is(err, runtime.ErrInvalidType),
		errors.Is(err, runtime.ErrMissedArgument),
		errors.Is(err, runtime.ErrRange):
		return errCodeInvalidArgument
	case errors.Is(err, runtime.ErrNotFound):
		return errCodeNotFound
	case errors.Is(err, runtime.ErrNotSupported),
		errors.Is(err, runtime.ErrNotImplemented),
		errors.Is(err, runtime.ErrInvalidOperation):
		return errCodeNotSupported
	default:
		return errCodeInternal
	}
}
