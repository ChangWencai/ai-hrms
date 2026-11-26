package grpcserver

import (
	"context"
	"net"
	"testing"

	aihrv1 "example.com/aihr/hrms/api/gen/go/aihr/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestInterceptorRejectsMissingIdentity(t *testing.T) {
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.UnaryInterceptor(TenantInterceptor()))
	aihrv1.RegisterKnowledgeServiceServer(server, aihrv1.UnimplementedKnowledgeServiceServer{})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	connection, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	client := aihrv1.NewKnowledgeServiceClient(connection)
	_, err = client.SearchKnowledge(context.Background(), &aihrv1.SearchKnowledgeRequest{Query: "年假"})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing identity error = %v, want Unauthenticated", err)
	}
}

func TestInterceptorDecodesIdentity(t *testing.T) {
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.UnaryInterceptor(TenantInterceptor()))
	captured := make(chan string, 1)
	aihrv1.RegisterKnowledgeServiceServer(server, &captureServer{onSearch: func(ctx context.Context) {
		captured <- "called"
	}})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	connection, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	client := aihrv1.NewKnowledgeServiceClient(connection)
	ctx := context.Background()
	ctx = metadata.AppendToOutgoingContext(ctx, MetadataTenantID, "t_1")
	ctx = metadata.AppendToOutgoingContext(ctx, MetadataUserID, "u_1")
	ctx = metadata.AppendToOutgoingContext(ctx, MetadataMembershipID, "mem_1")
	if _, err := client.GetCitation(ctx, &aihrv1.GetCitationRequest{CitationId: "cit_1"}); err != nil {
		t.Fatalf("call with identity: %v", err)
	}
	select {
	case <-captured:
	default:
		t.Fatal("handler was not invoked")
	}
}

type captureServer struct {
	aihrv1.UnimplementedKnowledgeServiceServer
	onSearch func(ctx context.Context)
}

func (s *captureServer) GetCitation(context.Context, *aihrv1.GetCitationRequest) (*aihrv1.Citation, error) {
	s.onSearch(context.Background())
	return &aihrv1.Citation{CitationId: "cit_1"}, nil
}
