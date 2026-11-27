package grpcserver

import (
	"context"
	"testing"
	"time"

	aihrv1 "example.com/aihr/hrms/api/gen/go/aihr/v1"
	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/workflow"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// TestToStatusMapsDomainErrors verifies the single place where domain errors
// become gRPC codes. A wrong mapping turns a client error into a retryable
// Internal and hides the real cause from cross-domain callers.
func TestToStatusMapsDomainErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want codes.Code
	}{
		{"unauthenticated", apperr.AuthenticationRequired, codes.Unauthenticated},
		{"permission", apperr.PermissionDenied, codes.PermissionDenied},
		{"not found", apperr.NotFound, codes.NotFound},
		{"validation", apperr.Validation(apperr.FieldError{Field: "x", Code: "REQUIRED", Message: "必填"}), codes.InvalidArgument},
		{"bad request", apperr.BadRequest, codes.InvalidArgument},
		{"conflict", apperr.InvalidState, codes.Aborted},
		{"internal", apperr.Internal, codes.Internal},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := status.Code(toStatus(testCase.err)); got != testCase.want {
				t.Fatalf("toStatus(%v) = %v, want %v", testCase.err, got, testCase.want)
			}
		})
	}
}

// TestServersRejectMissingDependencies makes sure a missing domain service fails
// at construction instead of panicking on the first request.
func TestServersRejectMissingDependencies(t *testing.T) {
	if _, err := NewEmployeeServer(nil); status.Code(err) != codes.Internal {
		t.Fatalf("employee server error = %v", err)
	}
	if _, err := NewAttendanceServer(nil); status.Code(err) != codes.Internal {
		t.Fatalf("attendance server error = %v", err)
	}
	if _, err := NewWorkflowServer(nil); status.Code(err) != codes.Internal {
		t.Fatalf("workflow server error = %v", err)
	}
}

// TestServersRejectMalformedIdentifiers covers the identifier validation that
// runs before any domain call, so a malformed opaque id is reported as
// InvalidArgument rather than reaching the store.
func TestServersRejectMalformedIdentifiers(t *testing.T) {
	ctx := context.Background()

	employeeServer, err := NewEmployeeServer(&employee.Service{})
	if err != nil {
		t.Fatalf("employee server: %v", err)
	}
	if _, err := employeeServer.GetEmployee(ctx, &aihrv1.GetEmployeeRequest{EmployeeId: "not-an-id"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("employee id error = %v", err)
	}
	employmentID := "bad-employment"
	if _, err := employeeServer.GetEmployee(ctx, &aihrv1.GetEmployeeRequest{EmployeeId: "emp_valid", EmploymentId: &employmentID}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("employment id error = %v", err)
	}

	workflowServer, err := NewWorkflowServer(&workflow.Service{})
	if err != nil {
		t.Fatalf("workflow server: %v", err)
	}
	if _, err := workflowServer.GetInstance(ctx, &aihrv1.GetWorkflowInstanceRequest{InstanceId: "bad"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("instance id error = %v", err)
	}
	if _, err := workflowServer.ActOnTask(ctx, &aihrv1.ActOnWorkflowTaskRequest{TaskId: "bad"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("task id error = %v", err)
	}

	// Attendance handlers call the domain directly; a request without a tenant
	// identity must come back as a gRPC status rather than a panic.
	attendanceServer, err := NewAttendanceServer(&attendance.Service{})
	if err != nil {
		t.Fatalf("attendance server: %v", err)
	}
	start := timestamppb.New(time.Now())
	if _, err := attendanceServer.GetLeaveBalance(ctx, &aihrv1.GetLeaveBalanceRequest{}); status.Code(err) == codes.OK {
		t.Fatalf("balance without identity must fail, got %v", err)
	}
	if _, err := attendanceServer.PreviewLeaveApplication(ctx, &aihrv1.PreviewLeaveApplicationRequest{
		StartAt: start, EndAt: start,
	}); status.Code(err) == codes.OK {
		t.Fatalf("preview without identity must fail, got %v", err)
	}
	if _, err := attendanceServer.SubmitLeaveApplication(ctx, &aihrv1.SubmitLeaveApplicationRequest{
		StartAt: start, EndAt: start,
	}); status.Code(err) == codes.OK {
		t.Fatalf("submit without identity must fail, got %v", err)
	}
}
