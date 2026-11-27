package workflow

import (
	"context"
	"testing"

	"example.com/aihr/hrms/internal/platform/tenant"
)

// TestListInstanceActionsExposesApprovalHistory guards the audit trail: approval
// actions are written append-only, but were not readable through the API, so who
// approved or rejected a request could not be audited.
func TestListInstanceActionsExposesApprovalHistory(t *testing.T) {
	environment := newWorkflowEnv(t)
	instance, created := environment.start(t, 4242)
	if !created {
		t.Fatal("instance must be created")
	}
	ctx := tenant.WithContext(context.Background(), tenant.Context{
		TenantID: 7, UserID: 9, MembershipID: 5,
	})

	actions, err := environment.service.ListInstanceActions(ctx, instance.ID, true)
	if err != nil {
		t.Fatalf("list actions: %v", err)
	}
	if len(actions) == 0 {
		t.Fatal("instance must expose at least the start action")
	}
	found := false
	for _, action := range actions {
		if action.ActionCode == ActionStart {
			found = true
			if action.ActionLabel == "" || action.ActionLabel == ActionStart {
				t.Fatalf("start action label = %q", action.ActionLabel)
			}
			if action.ActedAt.IsZero() {
				t.Fatal("actedAt must be set")
			}
		}
	}
	if !found {
		t.Fatalf("start action missing: %+v", actions)
	}

	// Participants see their own history; unrelated members must not.
	outsider := tenant.WithContext(context.Background(), tenant.Context{TenantID: 7, UserID: 10, MembershipID: 777})
	if _, err := environment.service.ListInstanceActions(outsider, instance.ID, false); err == nil {
		t.Fatal("unrelated member must not read the action history")
	}

	// Unknown instances are reported as not found rather than leaking existence.
	if _, err := environment.service.ListInstanceActions(ctx, 999999, true); err == nil {
		t.Fatal("unknown instance must fail")
	}
}
