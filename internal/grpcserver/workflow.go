package grpcserver

import (
	"context"
	"strings"

	aihrv1 "example.com/aihr/hrms/api/gen/go/aihr/v1"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"example.com/aihr/hrms/internal/workflow"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// WorkflowServer implements aihrv1.WorkflowService on top of the workflow domain.
type WorkflowServer struct {
	aihrv1.UnimplementedWorkflowServiceServer
	service *workflow.Service
}

// NewWorkflowServer builds the workflow gRPC server.
func NewWorkflowServer(service *workflow.Service) (*WorkflowServer, error) {
	if service == nil {
		return nil, status.Error(codes.Internal, "workflow service is required")
	}
	return &WorkflowServer{service: service}, nil
}

// Register binds the server to a gRPC server.
func (s *WorkflowServer) Register(server *grpc.Server) {
	aihrv1.RegisterWorkflowServiceServer(server, s)
}

// GetInstance returns one instance when the caller may read it.
func (s *WorkflowServer) GetInstance(ctx context.Context, req *aihrv1.GetWorkflowInstanceRequest) (*aihrv1.WorkflowInstance, error) {
	instanceID, err := ids.Decode(ids.WorkflowInst, strings.TrimSpace(req.GetInstanceId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid instance id")
	}
	view, err := s.service.GetInstance(ctx, instanceID, false)
	if err != nil {
		return nil, toStatus(err)
	}
	instance := &aihrv1.WorkflowInstance{InstanceId: view.InstanceID, Status: view.Status, Version: view.Version}
	if view.CurrentNode != "" {
		node := view.CurrentNode
		instance.CurrentNodeCode = &node
	}
	return instance, nil
}

// ListTasks returns the caller's pending tasks.
func (s *WorkflowServer) ListTasks(ctx context.Context, req *aihrv1.ListWorkflowTasksRequest) (*aihrv1.ListWorkflowTasksResponse, error) {
	pageSize := int(req.GetPageSize())
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	tasks, err := s.service.ListTasks(ctx, req.GetStatus(), pageSize)
	if err != nil {
		return nil, toStatus(err)
	}
	items := make([]*aihrv1.WorkflowTask, 0, len(tasks))
	for _, task := range tasks {
		if req.Status != nil && strings.TrimSpace(req.GetStatus()) != "" && task.Status != req.GetStatus() {
			continue
		}
		entry := &aihrv1.WorkflowTask{
			TaskId:     task.TaskID,
			InstanceId: task.InstanceID,
			Status:     task.Status,
			Version:    task.Version,
		}
		if task.DueAt != nil {
			entry.DueAt = timestamppb.New(*task.DueAt)
		}
		items = append(items, entry)
	}
	return &aihrv1.ListWorkflowTasksResponse{Items: items}, nil
}

// ActOnTask approves, rejects or transfers one task.
func (s *WorkflowServer) ActOnTask(ctx context.Context, req *aihrv1.ActOnWorkflowTaskRequest) (*aihrv1.WorkflowTask, error) {
	taskID, err := ids.Decode(ids.WorkflowTask, strings.TrimSpace(req.GetTaskId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid task id")
	}
	comment := ""
	if req.Comment != nil {
		comment = req.GetComment()
	}
	actor, actorErr := tenant.FromContext(ctx)
	if actorErr != nil {
		return nil, status.Error(codes.Unauthenticated, "missing identity")
	}
	task, err := s.service.Act(ctx, workflow.ActRequest{
		TenantID:                actor.TenantID,
		TaskID:                  taskID,
		ActorMembershipID:       actor.MembershipID,
		Action:                  req.GetActionCode(),
		Comment:                 comment,
		ExpectedTaskVersion:     req.GetExpectedTaskVersion(),
		ExpectedInstanceVersion: req.GetExpectedInstanceVersion(),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	entry := &aihrv1.WorkflowTask{TaskId: ids.Encode(ids.WorkflowTask, task.ID), Status: task.Status, Version: task.Version}
	if task.DueAt != nil {
		entry.DueAt = timestamppb.New(*task.DueAt)
	}
	return entry, nil
}
