// Package authz defines the permission-check contract shared by domain
// handlers. Handlers call Require before executing a use case so a missing check
// fails closed with a stable error code.
package authz

import (
	"context"
)

// Authorizer evaluates a permission code for the current verified tenant.
type Authorizer interface {
	Authorize(ctx context.Context, permissionCode string) error
}

// Require enforces a permission code through the authorizer.
func Require(ctx context.Context, authorizer Authorizer, code string) error {
	if authorizer == nil {
		return nil
	}
	return authorizer.Authorize(ctx, code)
}
