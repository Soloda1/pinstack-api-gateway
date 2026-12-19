package post_client

import (
	"context"
	"testing"
	"time"

	pb "github.com/soloda1/pinstack-proto-definitions/gen/go/pinstack-proto-definitions/post/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type commentRPCStub struct {
	pb.PostServiceClient
	create func(context.Context, *pb.CreateCommentRequest) (*pb.Comment, error)
	list   func(*pb.ListCommentsRequest) (*pb.ListCommentsResponse, error)
}

func (s commentRPCStub) CreateComment(ctx context.Context, req *pb.CreateCommentRequest, _ ...grpc.CallOption) (*pb.Comment, error) {
	return s.create(ctx, req)
}

func (s commentRPCStub) ListComments(_ context.Context, req *pb.ListCommentsRequest, _ ...grpc.CallOption) (*pb.ListCommentsResponse, error) {
	return s.list(req)
}

func TestCreateCommentSetsDeadlineAndMapsRequest(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)
	client := &postClient{client: commentRPCStub{
		create: func(ctx context.Context, req *pb.CreateCommentRequest) (*pb.Comment, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > commentRPCTimeout {
				t.Fatalf("unexpected deadline: %v", deadline)
			}
			if req.GetPostId() != 42 || req.GetAuthorId() != 7 || req.GetContent() != "Привет" {
				t.Fatalf("unexpected create request: %v", req)
			}
			return &pb.Comment{
				Id:        17,
				PostId:    req.GetPostId(),
				AuthorId:  req.GetAuthorId(),
				Content:   req.GetContent(),
				CreatedAt: timestamppb.New(stamp),
				UpdatedAt: timestamppb.New(stamp),
			}, nil
		},
	}}
	comment, err := client.CreateComment(t.Context(), 42, 7, "Привет")
	if err != nil {
		t.Fatal(err)
	}
	if comment.ID != 17 || comment.PostID != 42 || comment.AuthorID != 7 || comment.Content != "Привет" ||
		!comment.CreatedAt.Equal(stamp) || !comment.UpdatedAt.Equal(stamp) {
		t.Fatalf("unexpected comment: %+v", comment)
	}
}

func TestListCommentsRejectsCommentFromDifferentPost(t *testing.T) {
	stamp := timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC))
	client := &postClient{client: commentRPCStub{
		list: func(req *pb.ListCommentsRequest) (*pb.ListCommentsResponse, error) {
			if req.GetPostId() != 42 || req.GetLimit() != 20 {
				t.Fatalf("unexpected list request: %v", req)
			}
			return &pb.ListCommentsResponse{Comments: []*pb.Comment{{
				Id: 17, PostId: 99, AuthorId: 7, Content: "Другой пост", CreatedAt: stamp, UpdatedAt: stamp,
			}}}, nil
		},
	}}
	comments, cursor, err := client.ListComments(t.Context(), 42, nil, 20)
	if status.Code(err) != codes.Internal || comments != nil || cursor != nil {
		t.Fatalf("unexpected response: comments=%v, cursor=%v, err=%v", comments, cursor, err)
	}
}
