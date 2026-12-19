package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/soloda1/pinstack-proto-definitions/gen/go/pinstack-proto-definitions/post/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const likeRoute = "/api/v1/posts/42/likes/me"

type likeRouteRPC struct {
	pb.UnimplementedPostServiceServer
	set    func(context.Context, *pb.PostLikeRequest) (*emptypb.Empty, error)
	remove func(context.Context, *pb.PostLikeRequest) (*emptypb.Empty, error)
	get    func(context.Context, *pb.PostLikeRequest) (*pb.PostLikeSummary, error)
	post   func(*pb.GetPostRequest) (*pb.Post, error)
	list   func(*pb.ListPostsRequest) (*pb.ListPostsResponse, error)
	feed   func(*pb.ListPostsByAuthorsRequest) (*pb.ListPostsByAuthorsResponse, error)
}

func (s likeRouteRPC) SetPostLike(ctx context.Context, req *pb.PostLikeRequest) (*emptypb.Empty, error) {
	return s.set(ctx, req)
}
func (s likeRouteRPC) RemovePostLike(ctx context.Context, req *pb.PostLikeRequest) (*emptypb.Empty, error) {
	return s.remove(ctx, req)
}
func (s likeRouteRPC) GetPostLike(ctx context.Context, req *pb.PostLikeRequest) (*pb.PostLikeSummary, error) {
	return s.get(ctx, req)
}
func (s likeRouteRPC) GetPost(_ context.Context, req *pb.GetPostRequest) (*pb.Post, error) {
	return s.post(req)
}
func (s likeRouteRPC) ListPosts(_ context.Context, req *pb.ListPostsRequest) (*pb.ListPostsResponse, error) {
	return s.list(req)
}
func (s likeRouteRPC) ListPostsByAuthors(_ context.Context, req *pb.ListPostsByAuthorsRequest) (*pb.ListPostsByAuthorsResponse, error) {
	return s.feed(req)
}

func TestLikeRoutesUseJWTActor(t *testing.T) {
	var liked atomic.Bool
	assertActor := func(ctx context.Context, req *pb.PostLikeRequest) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5100*time.Millisecond {
			t.Error("Post Service did not receive the like RPC deadline")
		}
		if req.GetPostId() != 42 || req.GetUserId() != 7 {
			t.Errorf("wrong target post or JWT actor: post=%d user=%d", req.GetPostId(), req.GetUserId())
		}
	}
	router, token := setupPostRoute(t, likeRouteRPC{
		set: func(ctx context.Context, req *pb.PostLikeRequest) (*emptypb.Empty, error) {
			assertActor(ctx, req)
			liked.Store(true)
			return &emptypb.Empty{}, nil
		},
		remove: func(ctx context.Context, req *pb.PostLikeRequest) (*emptypb.Empty, error) {
			assertActor(ctx, req)
			liked.Store(false)
			return &emptypb.Empty{}, nil
		},
		get: func(ctx context.Context, req *pb.PostLikeRequest) (*pb.PostLikeSummary, error) {
			assertActor(ctx, req)
			if liked.Load() {
				return &pb.PostLikeSummary{LikesCount: 1, LikedByMe: true}, nil
			}
			return &pb.PostLikeSummary{}, nil
		},
	}, feedRouteUser{}, nil)

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		checkPostRouteStatus(t, requestPostRoute(router, method, likeRoute, "", ""), http.StatusUnauthorized)
		checkPostRouteStatus(t, requestPostRoute(router, method, likeRoute, "invalid", ""), http.StatusUnauthorized)
		checkPostRouteStatus(t, requestPostRoute(router, method, "/api/v1/posts/0/likes/me", token, ""), http.StatusBadRequest)
	}
	unset := requestPostRoute(router, http.MethodGet, likeRoute+"?user_id=99", token, "")
	checkPostRouteStatus(t, unset, http.StatusOK)
	empty := readPostRouteData[map[string]json.RawMessage](t, unset)
	if string(empty["likes_count"]) != "0" || string(empty["liked_by_me"]) != "false" {
		t.Fatalf("zero state was not explicit: %s", unset.Body.String())
	}

	set := requestPostRoute(router, http.MethodPut, likeRoute+"?user_id=99", token, `{"user_id":99}`)
	checkPostRouteStatus(t, set, http.StatusNoContent)
	if set.Body.Len() != 0 {
		t.Fatal("PUT returned a body with 204")
	}
	filled := requestPostRoute(router, http.MethodGet, likeRoute, token, "")
	checkPostRouteStatus(t, filled, http.StatusOK)
	state := readPostRouteData[map[string]json.RawMessage](t, filled)
	if string(state["likes_count"]) != "1" || string(state["liked_by_me"]) != "true" {
		t.Fatalf("unexpected like state: %s", filled.Body.String())
	}
	removed := requestPostRoute(router, http.MethodDelete, likeRoute+"?user_id=99", token, "")
	checkPostRouteStatus(t, removed, http.StatusNoContent)
	if removed.Body.Len() != 0 || liked.Load() {
		t.Fatal("DELETE did not remove the actor's like and return an empty response")
	}
}

func TestPublicPostsAndFeedReturnLikeFields(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)
	first := &pb.Post{Id: 42, AuthorId: 12, LikesCount: proto.Int64(1)}
	second := &pb.Post{Id: 41, AuthorId: 12, LikesCount: proto.Int64(0)}
	router, token := setupPostRoute(t, likeRouteRPC{
		post: func(req *pb.GetPostRequest) (*pb.Post, error) {
			if req.GetId() == 99 {
				// Older Post Service leaves the optional count unset.
				return &pb.Post{Id: 99, AuthorId: 12}, nil
			}
			return first, nil
		},
		list: func(_ *pb.ListPostsRequest) (*pb.ListPostsResponse, error) {
			return &pb.ListPostsResponse{Posts: []*pb.Post{first, second}, Total: 2}, nil
		},
		feed: func(req *pb.ListPostsByAuthorsRequest) (*pb.ListPostsByAuthorsResponse, error) {
			if req.ViewerId == nil || req.GetViewerId() != 7 || len(req.GetAuthorIds()) != 1 || req.GetAuthorIds()[0] != 12 || req.GetLimit() != 1 {
				t.Error("feed did not pass the JWT viewer and the selected author page")
				return nil, status.Error(codes.Internal, "unexpected feed viewer or page")
			}
			if before := req.GetBefore(); before != nil {
				if before.GetPostId() != 42 || !before.GetCreatedAt().AsTime().Equal(stamp) {
					t.Error("feed cursor lost its position or precision")
					return nil, status.Error(codes.Internal, "unexpected cursor")
				}
				return &pb.ListPostsByAuthorsResponse{Posts: []*pb.FeedPost{{Post: second, LikedByMe: proto.Bool(false)}}}, nil
			}
			return &pb.ListPostsByAuthorsResponse{
				Posts:      []*pb.FeedPost{{Post: first, LikedByMe: proto.Bool(true)}},
				NextCursor: &pb.PostCursor{PostId: 42, CreatedAt: timestamppb.New(stamp)},
			}, nil
		},
	}, feedRouteUser{}, feedRouteRelation{list: func(viewerID int64) ([]int64, error) {
		if viewerID != 7 {
			t.Error("feed subscriptions used a different viewer")
		}
		return []int64{12}, nil
	}})

	detail := requestPostRoute(router, http.MethodGet, "/api/v1/posts/42", "", "")
	checkPostRouteStatus(t, detail, http.StatusOK)
	item := readPostRouteData[map[string]json.RawMessage](t, detail)
	if string(item["likes_count"]) != "1" || item["liked_by_me"] != nil {
		t.Fatalf("wrong public post fields: %s", detail.Body.String())
	}
	legacy := requestPostRoute(router, http.MethodGet, "/api/v1/posts/99", "", "")
	checkPostRouteStatus(t, legacy, http.StatusOK)
	if item := readPostRouteData[map[string]json.RawMessage](t, legacy); item["likes_count"] != nil {
		t.Fatalf("Gateway invented a count for the older service: %s", legacy.Body.String())
	}

	type page struct {
		Posts      []map[string]json.RawMessage `json:"posts"`
		NextCursor *string                      `json:"next_cursor"`
	}
	list := requestPostRoute(router, http.MethodGet, "/api/v1/posts/list", "", "")
	checkPostRouteStatus(t, list, http.StatusOK)
	public := readPostRouteData[page](t, list)
	if len(public.Posts) != 2 || string(public.Posts[0]["id"]) != "42" || string(public.Posts[0]["likes_count"]) != "1" ||
		string(public.Posts[1]["likes_count"]) != "0" || public.Posts[0]["liked_by_me"] != nil || public.Posts[1]["liked_by_me"] != nil {
		t.Fatalf("wrong public list fields: %s", list.Body.String())
	}

	start := requestPostRoute(router, http.MethodGet, "/api/v1/feed?limit=1&viewer_id=99", token, "")
	checkPostRouteStatus(t, start, http.StatusOK)
	feed := readPostRouteData[page](t, start)
	if len(feed.Posts) != 1 || string(feed.Posts[0]["id"]) != "42" || string(feed.Posts[0]["liked_by_me"]) != "true" || feed.NextCursor == nil {
		t.Fatalf("wrong first feed page: %s", start.Body.String())
	}
	query := url.Values{"limit": {"1"}, "cursor": {*feed.NextCursor}}.Encode()
	end := requestPostRoute(router, http.MethodGet, "/api/v1/feed?"+query, token, "")
	checkPostRouteStatus(t, end, http.StatusOK)
	last := readPostRouteData[page](t, end)
	if len(last.Posts) != 1 || string(last.Posts[0]["id"]) != "41" || string(last.Posts[0]["likes_count"]) != "0" ||
		string(last.Posts[0]["liked_by_me"]) != "false" || last.NextCursor != nil {
		t.Fatalf("wrong last feed page: %s", end.Body.String())
	}
}

func TestLikeRouteMapsUpstreamErrors(t *testing.T) {
	const privateDetail = "private upstream detail"
	router, token := setupPostRoute(t, likeRouteRPC{
		get: func(_ context.Context, req *pb.PostLikeRequest) (*pb.PostLikeSummary, error) {
			return nil, status.Error(codes.Code(req.GetPostId()), privateDetail)
		},
	}, feedRouteUser{}, nil)
	for code, want := range map[codes.Code]int{
		codes.InvalidArgument:  http.StatusBadRequest,
		codes.NotFound:         http.StatusNotFound,
		codes.Unavailable:      http.StatusServiceUnavailable,
		codes.Unimplemented:    http.StatusServiceUnavailable,
		codes.DeadlineExceeded: http.StatusGatewayTimeout,
		codes.Internal:         http.StatusInternalServerError,
	} {
		path := "/api/v1/posts/" + strconv.Itoa(int(code)) + "/likes/me"
		res := requestPostRoute(router, http.MethodGet, path, token, "")
		checkPostRouteStatus(t, res, want)
		if strings.Contains(res.Body.String(), privateDetail) || strings.Contains(res.Body.String(), `"data"`) {
			t.Errorf("error response included private details: %s", res.Body.String())
		}
	}
}
