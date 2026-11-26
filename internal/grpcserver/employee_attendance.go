package grpcserver

import (
	"context"
	"strings"
	"time"

	aihrv1 "example.com/aihr/hrms/api/gen/go/aihr/v1"
	"example.com/aihr/hrms/internal/hr/attendance"
	"example.com/aihr/hrms/internal/hr/employee"
	"example.com/aihr/hrms/internal/platform/ids"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// EmployeeServer implements aihrv1.EmployeeService on top of the employee domain.
type EmployeeServer struct {
	aihrv1.UnimplementedEmployeeServiceServer
	service *employee.Service
}

// NewEmployeeServer builds the employee gRPC server.
func NewEmployeeServer(service *employee.Service) (*EmployeeServer, error) {
	if service == nil {
		return nil, status.Error(codes.Internal, "employee service is required")
	}
	return &EmployeeServer{service: service}, nil
}

// Register binds the server to a gRPC server.
func (s *EmployeeServer) Register(server *grpc.Server) {
	aihrv1.RegisterEmployeeServiceServer(server, s)
}

// GetSelfProfile returns the caller's own employee profile.
func (s *EmployeeServer) GetSelfProfile(ctx context.Context, _ *aihrv1.GetSelfProfileRequest) (*aihrv1.EmployeeProfile, error) {
	view, err := s.service.SelfProfile(ctx)
	if err != nil {
		return nil, toStatus(err)
	}
	return profileOf(view), nil
}

// GetEmployee returns one employee profile.
func (s *EmployeeServer) GetEmployee(ctx context.Context, req *aihrv1.GetEmployeeRequest) (*aihrv1.EmployeeProfile, error) {
	employeeID, err := ids.Decode(ids.Employee, strings.TrimSpace(req.GetEmployeeId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid employee id")
	}
	employmentID := uint64(0)
	if req.EmploymentId != nil {
		if employmentID, err = ids.Decode(ids.Employment, strings.TrimSpace(req.GetEmploymentId())); err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid employment id")
		}
	}
	view, err := s.service.GetProfile(ctx, employeeID, employmentID)
	if err != nil {
		return nil, toStatus(err)
	}
	return profileOf(view), nil
}

// ListEmployees lists directory rows scoped by the caller's data scope.
func (s *EmployeeServer) ListEmployees(ctx context.Context, req *aihrv1.ListEmployeesRequest) (*aihrv1.ListEmployeesResponse, error) {
	pageSize := int(req.GetPageSize())
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	statusFilter := ""
	if req.Status != nil {
		statusFilter = strings.TrimSpace(req.GetStatus())
	}
	rows, _, err := s.service.ListDirectory(ctx, employee.DirectoryFilter{Status: statusFilter}, 0, pageSize)
	if err != nil {
		return nil, toStatus(err)
	}
	items := make([]*aihrv1.EmployeeDirectoryItem, 0, len(rows))
	for _, row := range rows {
		entry := &aihrv1.EmployeeDirectoryItem{
			EmployeeId:       row.EmployeeID,
			EmploymentId:     row.EmploymentID,
			EmployeeNumber:   row.EmployeeNumber,
			DisplayName:      row.DisplayName,
			EmploymentStatus: row.EmploymentStatus,
		}
		if row.LegalEntityID != "" {
			value := row.LegalEntityID
			entry.LegalEntityId = &value
		}
		if row.DepartmentID != nil {
			entry.DepartmentId = row.DepartmentID
		}
		if row.DepartmentName != nil {
			entry.DepartmentName = row.DepartmentName
		}
		if row.PositionID != nil {
			entry.PositionId = row.PositionID
		}
		items = append(items, entry)
	}
	return &aihrv1.ListEmployeesResponse{Items: items}, nil
}

func profileOf(view employee.ProfileView) *aihrv1.EmployeeProfile {
	profile := &aihrv1.EmployeeProfile{
		EmployeeId:  view.EmployeeID,
		DisplayName: view.DisplayName,
		Version:     view.Version,
	}
	if view.EmployeeNumber != nil {
		profile.EmployeeNumber = view.EmployeeNumber
	}
	if view.DepartmentName != nil {
		profile.DepartmentName = view.DepartmentName
	}
	if view.PositionName != nil {
		_ = view.PositionName // position name is not part of the proto profile
	}
	if view.HiredOn != nil {
		profile.HiredOn = view.HiredOn
	}
	for _, employment := range view.Employments {
		profile.Employments = append(profile.Employments, &aihrv1.EmploymentSummary{
			EmploymentId:     employment.EmploymentID,
			EmploymentNumber: employment.EmploymentNumber,
			LegalEntityId:    employment.LegalEntityID,
			Status:           employment.Status,
			HiredOn:          employment.HiredOn,
		})
	}
	return profile
}

// AttendanceServer implements aihrv1.AttendanceService on top of the attendance domain.
type AttendanceServer struct {
	aihrv1.UnimplementedAttendanceServiceServer
	service *attendance.Service
}

// NewAttendanceServer builds the attendance gRPC server.
func NewAttendanceServer(service *attendance.Service) (*AttendanceServer, error) {
	if service == nil {
		return nil, status.Error(codes.Internal, "attendance service is required")
	}
	return &AttendanceServer{service: service}, nil
}

// Register binds the server to a gRPC server.
func (s *AttendanceServer) Register(server *grpc.Server) {
	aihrv1.RegisterAttendanceServiceServer(server, s)
}

// GetLeaveBalance returns the caller's leave balance for one leave type.
func (s *AttendanceServer) GetLeaveBalance(ctx context.Context, req *aihrv1.GetLeaveBalanceRequest) (*aihrv1.LeaveBalance, error) {
	leaveTypeCode := ""
	if req.LeaveTypeCode != nil {
		leaveTypeCode = strings.TrimSpace(req.GetLeaveTypeCode())
	}
	accounts, err := s.service.ListAccounts(ctx, 0, false)
	if err != nil {
		return nil, toStatus(err)
	}
	for _, account := range accounts {
		if leaveTypeCode != "" && account.LeaveTypeCode != leaveTypeCode {
			continue
		}
		return &aihrv1.LeaveBalance{
			LeaveTypeCode: account.LeaveTypeCode,
			AvailableDays: account.AvailableDays,
			Unit:          "day",
			AsOf:          timestamppb.Now(),
		}, nil
	}
	return nil, status.Error(codes.NotFound, "leave account not found")
}

// PreviewLeaveApplication calculates a leave request without creating it.
func (s *AttendanceServer) PreviewLeaveApplication(ctx context.Context, req *aihrv1.PreviewLeaveApplicationRequest) (*aihrv1.LeaveApplicationPreview, error) {
	preview, err := s.service.PreviewLeave(ctx, attendance.LeavePreviewInput{
		LeaveTypeCode: req.GetLeaveTypeCode(),
		StartsAt:      req.GetStartAt().AsTime().UTC().Format(time.RFC3339),
		EndsAt:        req.GetEndAt().AsTime().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	warnings := append([]string{}, preview.Warnings...)
	return &aihrv1.LeaveApplicationPreview{
		RequestedDays:  preview.RequestedDays,
		AvailableDays:  preview.AvailableDays,
		PolicyVersion:  preview.PolicyVersion,
		BalanceVersion: preview.BalanceVersion,
		Warnings:       warnings,
	}, nil
}

// SubmitLeaveApplication creates a leave application with idempotency.
func (s *AttendanceServer) SubmitLeaveApplication(ctx context.Context, req *aihrv1.SubmitLeaveApplicationRequest) (*aihrv1.LeaveApplication, error) {
	view, err := s.service.SubmitLeave(ctx, attendance.SubmitLeaveInput{
		LeaveTypeCode:          req.GetLeaveTypeCode(),
		StartsAt:               req.GetStartAt().AsTime().UTC().Format(time.RFC3339),
		EndsAt:                 req.GetEndAt().AsTime().UTC().Format(time.RFC3339),
		Reason:                 req.GetReason(),
		ExpectedPolicyVersion:  req.GetExpectedPolicyVersion(),
		ExpectedBalanceVersion: req.GetExpectedBalanceVersion(),
	}, attendance.RequestMeta{IdempotencyKey: req.GetIdempotencyKey()})
	if err != nil {
		return nil, toStatus(err)
	}
	application := &aihrv1.LeaveApplication{
		ApplicationId:     view.ApplicationID,
		ApplicationNumber: view.ApplicationNo,
		Status:            view.Status,
		Version:           view.Version,
	}
	if view.WorkflowInstanceID != nil {
		application.WorkflowInstanceId = view.WorkflowInstanceID
	}
	return application, nil
}
