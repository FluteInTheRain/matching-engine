package engine

import (
	"errors"
	"fmt"
)

type ErrorCode string

const (
	CodeInvalidSide      ErrorCode = "invalid_side"
	CodeInvalidPrice     ErrorCode = "invalid_price"
	CodeInvalidQuantity  ErrorCode = "invalid_quantity"
	CodePriceNotOnTick   ErrorCode = "price_not_on_tick"
	CodeUnknownSymbol    ErrorCode = "unknown_symbol"
	CodeOrderNotFound    ErrorCode = "order_not_found"
	CodeAlreadyFilled    ErrorCode = "order_already_filled"
	CodeAlreadyCancelled ErrorCode = "order_already_cancelled"
)

// Error is a rejected request. Rejected requests never change the book (ADR-0003).
type Error struct {
	Code    ErrorCode
	Message string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

func newError(code ErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// CodeOf returns the engine error code carried by err, if any.
func CodeOf(err error) (ErrorCode, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, true
	}
	return "", false
}
