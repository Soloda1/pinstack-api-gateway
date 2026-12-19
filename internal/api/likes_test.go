package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	post_client "pinstack-api-gateway/internal/clients/post"
	"pinstack-api-gateway/internal/models"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const likeRoute = "/api/v1/posts/42/likes/me"

type likeRoutePost struct {
	post_client.PostClient
	set    func(postID, userID int64) error
	remove func(postID, userID int64) error
	get    func(postID, userID int64) (*models.PostLikeSummary, error)
	post   func(postID int64) (*models.PostDetailed, error)
	list   func() ([]*models.PostDetailed, int64, error)
	feed   func(viewerID int64, authorIDs []int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error)
}

func (s likeRoutePost) SetPostLike(_ context.Context, postID, userID int64) error {
	return s.set(postID, userID)
}

func (s likeRoutePost) RemovePostLike(_ context.Context, postID, userID int64) error {
	return s.remove(postID, userID)
}

func (s likeRoutePost) GetPostLike(_ context.Context, postID, userID int64) (*models.PostLikeSummary, error) {
	return s.get(postID, userID)
}

func (s likeRoutePost) GetPostByID(_ context.Context, postID int64) (*models.PostDetailed, error) {
	return s.post(postID)
}

func (s likeRoutePost) ListPosts(_ context.Context, _ *models.PostFilters) ([]*models.PostDetailed, int64, error) {
	return s.list()
}

func (s likeRoutePost) ListPostsByAuthors(_ context.Context, viewerID int64, authorIDs []int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
	return s.feed(viewerID, authorIDs, before, limit)
}

func TestLikeRoutesUseJWTActor(t *testing.T) {
	liked := false
	assertActor := func(postID, userID int64) {
		t.Helper()
		if postID != 42 || userID != 7 {
			t.Fatalf("wrong target post or JWT actor: post=%d user=%d", postID, userID)
		}
	}
	router, token := setupPostRouter(t, likeRoutePost{
		set: func(postID, userID int64) error {
			assertActor(postID, userID)
			liked = true
			return nil
		},
		remove: func(postID, userID int64) error {
			assertActor(postID, userID)
			liked = false
			return nil
		},
		get: func(postID, userID int64) (*models.PostLikeSummary, error) {
			assertActor(postID, userID)
			if liked {
				return &models.PostLikeSummary{LikesCount: 1, LikedByMe: true}, nil
			}
			return &models.PostLikeSummary{}, nil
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
	if removed.Body.Len() != 0 || liked {
		t.Fatal("DELETE did not remove the actor's like and return an empty response")
	}
}

func TestPublicPostsAndFeedReturnLikeFields(t *testing.T) {
	stamp := time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)
	one, zero := int64(1), int64(0)
	liked, unliked := true, false
	first := &models.PostDetailed{Post: &models.Post{ID: 42, AuthorID: 12, LikesCount: &one}, LikedByMe: &liked}
	second := &models.PostDetailed{Post: &models.Post{ID: 41, AuthorID: 12, LikesCount: &zero}, LikedByMe: &unliked}
	router, token := setupPostRouter(t, likeRoutePost{
		post: func(postID int64) (*models.PostDetailed, error) {
			if postID == 99 {
				return &models.PostDetailed{Post: &models.Post{ID: 99, AuthorID: 12}}, nil
			}
			if postID != 42 {
				t.Fatalf("unexpected post ID: %d", postID)
			}
			return first, nil
		},
		list: func() ([]*models.PostDetailed, int64, error) {
			return []*models.PostDetailed{first, second}, 2, nil
		},
		feed: func(viewerID int64, authorIDs []int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
			if viewerID != 7 || !slices.Equal(authorIDs, []int64{12}) || limit != 1 {
				t.Fatalf("unexpected feed arguments: viewer=%d, authors=%v, limit=%d", viewerID, authorIDs, limit)
			}
			if before != nil {
				if before.PostID != 42 || !before.CreatedAt.Equal(stamp) {
					t.Fatalf("unexpected cursor: %+v", before)
				}
				return []*models.PostDetailed{second}, nil, nil
			}
			return []*models.PostDetailed{first}, &models.PostCursor{PostID: 42, CreatedAt: stamp}, nil
		},
	}, feedRouteUser{}, feedRouteRelation{list: func(viewerID int64) ([]int64, error) {
		if viewerID != 7 {
			t.Fatalf("unexpected viewer in subscriptions: %d", viewerID)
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
	for code, want := range map[codes.Code]int{
		codes.InvalidArgument:  http.StatusBadRequest,
		codes.NotFound:         http.StatusNotFound,
		codes.Unavailable:      http.StatusServiceUnavailable,
		codes.Unimplemented:    http.StatusServiceUnavailable,
		codes.DeadlineExceeded: http.StatusGatewayTimeout,
		codes.Internal:         http.StatusInternalServerError,
	} {
		t.Run(code.String(), func(t *testing.T) {
			router, token := setupPostRouter(t, likeRoutePost{
				get: func(int64, int64) (*models.PostLikeSummary, error) {
					return nil, status.Error(code, privateDetail)
				},
			}, feedRouteUser{}, nil)
			res := requestPostRoute(router, http.MethodGet, likeRoute, token, "")
			checkPostRouteStatus(t, res, want)
			if strings.Contains(res.Body.String(), privateDetail) || strings.Contains(res.Body.String(), `"data"`) {
				t.Errorf("error response included private details: %s", res.Body.String())
			}
		})
	}
}
