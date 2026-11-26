// Package grpcserver hosts the internal gRPC surface. Services reuse the domain
// services and rely on an interceptor that turns verified delegation metadata
// into an immutable tenant context.
package grpcserver

import (
	"context"
	"strconv"
	"strings"

	aihrv1 "example.com/aihr/hrms/api/gen/go/aihr/v1"
	"example.com/aihr/hrms/internal/knowledge"
	"example.com/aihr/hrms/internal/platform/apperr"
	"example.com/aihr/hrms/internal/platform/ids"
	"example.com/aihr/hrms/internal/platform/tenant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// IdentityMetadata carries the verified caller identity for internal calls.
const (
	MetadataTenantID     = "x-aihr-tenant-id"
	MetadataUserID       = "x-aihr-user-id"
	MetadataMembershipID = "x-aihr-membership-id"
)

// TenantInterceptor builds an immutable tenant context from delegation metadata.
// Production deployments terminate mTLS at the sidecar and inject this metadata;
// requests without complete identity fail closed.
func TenantInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "missing identity metadata")
		}
		tenantID, err := decodeMetadataID(md, MetadataTenantID, ids.Tenant)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid tenant metadata")
		}
		userID, err := decodeMetadataID(md, MetadataUserID, ids.User)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid user metadata")
		}
		membershipID, err := decodeMetadataID(md, MetadataMembershipID, ids.Membership)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid membership metadata")
		}
		callCtx := tenant.WithContext(ctx, tenant.Context{TenantID: tenantID, UserID: userID, MembershipID: membershipID})
		return handler(callCtx, req)
	}
}

func decodeMetadataID(md metadata.MD, key, prefix string) (uint64, error) {
	values := md.Get(key)
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return 0, status.Error(codes.Unauthenticated, "missing "+key)
	}
	return ids.Decode(prefix, strings.TrimSpace(values[0]))
}

// KnowledgeServer implements aihrv1.KnowledgeService on top of the knowledge domain.
type KnowledgeServer struct {
	aihrv1.UnimplementedKnowledgeServiceServer
	service *knowledge.Service
}

// NewKnowledgeServer builds the knowledge gRPC server.
func NewKnowledgeServer(service *knowledge.Service) (*KnowledgeServer, error) {
	if service == nil {
		return nil, apperr.Internal.WithDetail("knowledge service is required")
	}
	return &KnowledgeServer{service: service}, nil
}

// Register binds the server to a gRPC server.
func (s *KnowledgeServer) Register(server *grpc.Server) {
	aihrv1.RegisterKnowledgeServiceServer(server, s)
}

// SearchKnowledge returns authorized citations for a query.
func (s *KnowledgeServer) SearchKnowledge(ctx context.Context, req *aihrv1.SearchKnowledgeRequest) (*aihrv1.SearchKnowledgeResponse, error) {
	baseIDs := make([]uint64, 0, len(req.GetKnowledgeBaseIds()))
	for _, encoded := range req.GetKnowledgeBaseIds() {
		decoded, err := ids.Decode(ids.KnowledgeBase, strings.TrimSpace(encoded))
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid knowledge base id")
		}
		baseIDs = append(baseIDs, decoded)
	}
	response, err := s.service.Search(ctx, knowledge.SearchInput{
		Query: req.GetQuery(), KnowledgeBaseIDs: baseIDs, TopK: int(req.GetTopK()),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	citations := make([]*aihrv1.Citation, 0, len(response.Results))
	for _, result := range response.Results {
		citations = append(citations, &aihrv1.Citation{
			CitationId: result.CitationID, DocumentId: result.DocumentID,
			DocumentVersion: result.DocumentVersion, Title: result.DocumentTitle,
			Excerpt: result.Snippet,
		})
	}
	return &aihrv1.SearchKnowledgeResponse{Citations: citations}, nil
}

// GetCitation opens one citation after re-authorization.
func (s *KnowledgeServer) GetCitation(ctx context.Context, req *aihrv1.GetCitationRequest) (*aihrv1.Citation, error) {
	citationID, err := ids.Decode(ids.Citation, strings.TrimSpace(req.GetCitationId()))
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid citation id")
	}
	citation, err := s.service.GetCitation(ctx, citationID)
	if err != nil {
		return nil, toStatus(err)
	}
	page := uint32(citation.ChunkIndex)
	return &aihrv1.Citation{
		CitationId: citation.CitationID, DocumentId: citation.DocumentID,
		DocumentVersion: citation.DocumentVersion, Title: citation.DocumentTitle,
		Page: &page, Excerpt: citation.Content,
	}, nil
}

func toStatus(err error) error {
	appErr := apperr.From(err)
	switch appErr.Status {
	case 401:
		return status.Error(codes.Unauthenticated, appErr.Code)
	case 403:
		return status.Error(codes.PermissionDenied, appErr.Code)
	case 404:
		return status.Error(codes.NotFound, appErr.Code)
	case 422, 400:
		return status.Error(codes.InvalidArgument, appErr.Code)
	case 409:
		return status.Error(codes.Aborted, appErr.Code)
	default:
		return status.Error(codes.Internal, appErr.Code)
	}
}

var _ = strconv.Itoa
