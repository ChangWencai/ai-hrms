package tenant

import (
	"context"
	"errors"
)

type Context struct {
	TenantID           uint64
	UserID             uint64
	MembershipID       uint64
	PolicyVersion      string
	RequestID          string
	TraceID            string
	AIRunID            uint64
	AIToolInvocationID uint64
}

type contextKey struct{}

var ErrMissingContext = errors.New("verified tenant context is required")

func WithContext(parent context.Context, value Context) context.Context {
	return context.WithValue(parent, contextKey{}, value)
}

func FromContext(ctx context.Context) (Context, error) {
	value, ok := ctx.Value(contextKey{}).(Context)
	if !ok || value.TenantID == 0 || value.UserID == 0 || value.MembershipID == 0 {
		return Context{}, ErrMissingContext
	}
	return value, nil
}
