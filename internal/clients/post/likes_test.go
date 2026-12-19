package post_client

import (
	"context"
	"slices"
	"testing"
	"time"

	"pinstack-api-gateway/internal/models"

	pb "github.com/soloda1/pinstack-proto-definitions/gen/go/pinstack-proto-definitions/post/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type likeRPCStub struct {
	pb.PostServiceClient
	set    func(context.Context, *pb.PostLikeRequest) (*emptypb.Empty, error)
	remove func(context.Context, *pb.PostLikeRequest) (*emptypb.Empty, error)
	get    func(context.Context, *pb.PostLikeRequest) (*pb.PostLikeSummary, error)
	feed   func(*pb.ListPostsByAuthorsRequest) (*pb.ListPostsByAuthorsResponse, error)
}

func (s likeRPCStub) SetPostLike(ctx context.Context, req *pb.PostLikeRequest, _ ...grpc.CallOption) (*emptypb.Empty, error) {
	return s.set(ctx, req)
}

func (s likeRPCStub) RemovePostLike(ctx context.Context, req *pb.PostLikeRequest, _ ...grpc.CallOption) (*emptypb.Empty, error) {
	return s.remove(ctx, req)
}

func (s likeRPCStub) GetPostLike(ctx context.Context, req *pb.PostLikeRequest, _ ...grpc.CallOption) (*pb.PostLikeSummary, error) {
	return s.get(ctx, req)
}

func (s likeRPCStub) ListPostsByAuthors(_ context.Context, req *pb.ListPostsByAuthorsRequest, _ ...grpc.CallOption) (*pb.ListPostsByAuthorsResponse, error) {
	return s.feed(req)
}

func TestPostLikeClientMapsRequestAndSetsDeadline(t *testing.T) {
	checkRequest := func(ctx context.Context, req *pb.PostLikeRequest) {
		t.Helper()
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > likeRPCTimeout {
			t.Fatalf("unexpected deadline: %v", deadline)
		}
		if req.GetPostId() != 42 || req.GetUserId() != 7 {
			t.Fatalf("unexpected like request: %v", req)
		}
	}
	client := &postClient{client: likeRPCStub{
		set: func(ctx context.Context, req *pb.PostLikeRequest) (*emptypb.Empty, error) {
			checkRequest(ctx, req)
			return &emptypb.Empty{}, nil
		},
		remove: func(ctx context.Context, req *pb.PostLikeRequest) (*emptypb.Empty, error) {
			checkRequest(ctx, req)
			return &emptypb.Empty{}, nil
		},
		get: func(ctx context.Context, req *pb.PostLikeRequest) (*pb.PostLikeSummary, error) {
			checkRequest(ctx, req)
			return &pb.PostLikeSummary{LikesCount: 2, LikedByMe: true}, nil
		},
	}}
	ctx := t.Context()
	if err := client.SetPostLike(ctx, 42, 7); err != nil {
		t.Fatal(err)
	}
	summary, err := client.GetPostLike(ctx, 42, 7)
	if err != nil || summary == nil || summary.LikesCount != 2 || !summary.LikedByMe {
		t.Fatalf("unexpected like summary: %v, error: %v", summary, err)
	}
	if err := client.RemovePostLike(ctx, 42, 7); err != nil {
		t.Fatal(err)
	}
}

func TestPostLikeClientRejectsInvalidSummary(t *testing.T) {
	for _, response := range []*pb.PostLikeSummary{nil, {LikesCount: -1}} {
		client := &postClient{client: likeRPCStub{
			get: func(context.Context, *pb.PostLikeRequest) (*pb.PostLikeSummary, error) {
				return response, nil
			},
		}}
		summary, err := client.GetPostLike(t.Context(), 42, 7)
		if summary != nil || status.Code(err) != codes.Internal {
			t.Fatalf("response %v yielded summary %v and error %v", response, summary, err)
		}
	}
}

func TestFeedClientPreservesOptionalLikeFields(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)
	client := &postClient{client: likeRPCStub{
		feed: func(req *pb.ListPostsByAuthorsRequest) (*pb.ListPostsByAuthorsResponse, error) {
			if req.GetViewerId() != 7 || !slices.Equal(req.GetAuthorIds(), []int64{12}) || req.GetLimit() != 2 ||
				req.GetBefore().GetPostId() != 43 || !req.GetBefore().GetCreatedAt().AsTime().Equal(stamp) {
				t.Fatalf("unexpected feed request: %v", req)
			}
			return &pb.ListPostsByAuthorsResponse{
				Posts: []*pb.FeedPost{
					{Post: &pb.Post{Id: 42, AuthorId: 12, LikesCount: proto.Int64(0)}, LikedByMe: proto.Bool(false)},
					{Post: &pb.Post{Id: 41, AuthorId: 12}},
				},
				NextCursor: &pb.PostCursor{PostId: 41, CreatedAt: timestamppb.New(stamp)},
			}, nil
		},
	}}

	posts, next, err := client.ListPostsByAuthors(t.Context(), 7, []int64{12}, &models.PostCursor{PostID: 43, CreatedAt: stamp}, 2)
	if err != nil || len(posts) != 2 || next == nil || next.PostID != 41 || !next.CreatedAt.Equal(stamp) {
		t.Fatalf("unexpected feed page: posts=%v, next=%v, err=%v", posts, next, err)
	}
	if count, liked := posts[0].Post.LikesCount, posts[0].LikedByMe; count == nil || *count != 0 || liked == nil || *liked {
		t.Fatal("explicit zero count or false like state was lost")
	}
	if posts[1].Post.LikesCount != nil || posts[1].LikedByMe != nil {
		t.Fatal("missing like fields were filled in")
	}
}
