// Package domain holds the entities, value objects and rules of DocMind.
//
// The domain does no I/O. It imports only the standard library and other domain files.
package domain

import (
	"errors"
	"fmt"
)

// Code identifies a class of error. Interfaces map it to HTTP statuses and MCP error codes.
type Code string

const (
	CodeInternal        Code = "internal"
	CodeNotFound        Code = "not_found"
	CodeForbidden       Code = "forbidden"
	CodeInvalidArgument Code = "invalid_argument"
	CodeConflict        Code = "conflict"
	CodeQuotaExceeded   Code = "quota_exceeded"
	CodeRateLimited     Code = "rate_limited"
	CodeUnavailable     Code = "unavailable"
	CodeUnauthenticated Code = "unauthenticated"
)

// Error is every error the framework raises on purpose.
type Error struct {
	Code      Code
	Kind      string // short type name, used as the problem title (for example "NotFound")
	Status    int    // HTTP status
	Retryable bool
	Message   string
	Details   map[string]any
}

func (e *Error) Error() string { return e.Message }

// Is lets errors.Is match two domain errors with the same kind.
func (e *Error) Is(target error) bool {
	var other *Error
	return errors.As(target, &other) && other.Kind == e.Kind
}

// WithDetails returns a copy of the error with extra details.
func (e *Error) WithDetails(details map[string]any) *Error {
	c := *e
	c.Details = details
	return &c
}

func newError(code Code, kind string, status int, retryable bool, format string, args ...any) *Error {
	return &Error{Code: code, Kind: kind, Status: status, Retryable: retryable, Message: fmt.Sprintf(format, args...)}
}

// NotFound: the entity does not exist in the tenant. Also used for entities of other tenants.
func NotFound(format string, args ...any) *Error {
	return newError(CodeNotFound, "NotFound", 404, false, format, args...)
}

func PermissionDenied(format string, args ...any) *Error {
	return newError(CodeForbidden, "PermissionDenied", 403, false, format, args...)
}

func InvalidArgument(format string, args ...any) *Error {
	return newError(CodeInvalidArgument, "InvalidArgument", 422, false, format, args...)
}

// UnsupportedFilter: an adapter cannot translate the metadata filter.
func UnsupportedFilter(format string, args ...any) *Error {
	return newError(CodeInvalidArgument, "UnsupportedFilter", 422, false, format, args...)
}

func Conflict(format string, args ...any) *Error {
	return newError(CodeConflict, "Conflict", 409, false, format, args...)
}

func QuotaExceeded(format string, args ...any) *Error {
	return newError(CodeQuotaExceeded, "QuotaExceeded", 413, false, format, args...)
}

// RequestQuotaExceeded: the tenant used every request of its daily quota.
func RequestQuotaExceeded(format string, args ...any) *Error {
	return newError(CodeQuotaExceeded, "RequestQuotaExceeded", 429, true, format, args...)
}

func RateLimited(format string, args ...any) *Error {
	return newError(CodeRateLimited, "RateLimited", 429, true, format, args...)
}

// ProviderUnavailable: an external provider failed after the configured retries.
func ProviderUnavailable(format string, args ...any) *Error {
	return newError(CodeUnavailable, "ProviderUnavailable", 503, true, format, args...)
}

func Unauthenticated(format string, args ...any) *Error {
	return newError(CodeUnauthenticated, "Unauthenticated", 401, false, format, args...)
}

// AsError returns the domain error inside err, if any.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// HasCode reports whether err is a domain error with the given code.
func HasCode(err error, code Code) bool {
	e, ok := AsError(err)
	return ok && e.Code == code
}

// HasKind reports whether err is a domain error of the given kind (for example "ProviderUnavailable").
func HasKind(err error, kind string) bool {
	e, ok := AsError(err)
	return ok && e.Kind == kind
}
