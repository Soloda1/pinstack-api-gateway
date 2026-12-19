package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"pinstack-api-gateway/config"
	post_client "pinstack-api-gateway/internal/clients/post"
	relation_client "pinstack-api-gateway/internal/clients/relation"
	user_client "pinstack-api-gateway/internal/clients/user"
	feed_handler "pinstack-api-gateway/internal/handlers/feed"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/metrics"
	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type feedRouteUser struct {
	user_client.UserClient
}

func (feedRouteUser) GetUser(_ context.Context, id int64) (*models.User, error) {
	return &models.User{ID: id}, nil
}

type feedRouteRelation struct {
	relation_client.RelationClient
	list func(int64) ([]int64, error)
}

func (s feedRouteRelation) ListFolloweeIDs(_ context.Context, id, _ int64, _ int32) ([]int64, int64, error) {
	ids, err := s.list(id)
	return ids, 0, err
}

type feedRoutePost struct {
	post_client.PostClient
	list func(*models.PostCursor, int32) ([]*models.PostDetailed, *models.PostCursor, error)
}

func (s feedRoutePost) ListPostsByAuthors(_ context.Context, _ int64, _ []int64, cursor *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
	return s.list(cursor, limit)
}

type feedRouteMetrics struct {
	metrics.MetricsProvider
}

func (feedRouteMetrics) IncHTTPRequestsTotal(string, string, string)              {}
func (feedRouteMetrics) IncHTTPResponsesTotal(string, string, string)             {}
func (feedRouteMetrics) ObserveHTTPRequestDuration(string, string, time.Duration) {}
func (feedRouteMetrics) IncAuthorizationTotal(string, string)                     {}

func setupFeedRoute(t *testing.T, relations relation_client.RelationClient, posts post_client.PostClient) (http.Handler, string) {
	t.Helper()
	const secret = "feed-test-signing-key"
	router := NewRouter(logger.New("test"), feedRouteUser{}, nil, posts, relations, nil, feedRouteMetrics{})
	router.Setup(&config.Config{HTTPServer: config.HTTPServer{Timeout: 5}, JWT: config.JWT{Secret: secret}})
	claims := &middlewares.Claims{
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))},
		UserID:           7,
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return router.GetRouter(), token
}

func requestFeed(router http.Handler, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func TestFeedRouteAuthenticatesAndValidatesBeforeFetching(t *testing.T) {
	router, token := setupFeedRoute(t, feedRouteRelation{list: func(int64) ([]int64, error) {
		t.Fatal("invalid request reached the feed")
		return nil, nil
	}}, nil)
	if res := requestFeed(router, "/api/v1/feed", ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("without token: status = %d, body = %s", res.Code, res.Body)
	}
	if res := requestFeed(router, "/api/v1/feed", "bad-token"); res.Code != http.StatusUnauthorized {
		t.Fatalf("malformed token: status = %d, body = %s", res.Code, res.Body)
	}
	for _, query := range []string{"limit=0", "limit=-1", "limit=101", "limit=", "limit=2&limit=3", "cursor=", "cursor=bad", "cursor=%zz"} {
		if res := requestFeed(router, "/api/v1/feed?"+query, token); res.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, body = %s", query, res.Code, res.Body)
		}
	}
}

func TestFeedRouteUsesJWTViewerAndRoundTripsCursor(t *testing.T) {
	relations := feedRouteRelation{list: func(viewerID int64) ([]int64, error) {
		if viewerID != 7 {
			t.Fatalf("viewer ID = %d, want the JWT viewer", viewerID)
		}
		return []int64{12}, nil
	}}
	created := time.Date(2026, 12, 5, 0, 0, 0, 123456000, time.UTC)
	posts := feedRoutePost{list: func(cursor *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
		if cursor == nil {
			if limit != 20 {
				t.Fatalf("default limit = %d", limit)
			}
			return []*models.PostDetailed{{
				Post:   &models.Post{ID: 42, AuthorID: 12, Title: "first", CreatedAt: created},
				Author: &models.User{ID: 12, Username: "author", Email: "private@example.test"},
			}}, &models.PostCursor{CreatedAt: created, PostID: 42}, nil
		}
		if limit != 1 || cursor.PostID != 42 || !cursor.CreatedAt.Equal(created) {
			t.Fatalf("cursor lost precision or limit: cursor=%v limit=%d", cursor, limit)
		}
		return []*models.PostDetailed{{Post: &models.Post{ID: 41, AuthorID: 12}}}, nil, nil
	}}
	router, token := setupFeedRoute(t, relations, posts)
	first := requestFeed(router, "/api/v1/feed?user_id=1234", token)
	if first.Code != http.StatusOK {
		t.Fatalf("first page: status = %d, body = %s", first.Code, first.Body)
	}
	var page struct {
		Data feed_handler.Response `json:"data"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data.Posts) != 1 || page.Data.Posts[0].ID != 42 || page.Data.Posts[0].Author.Username != "author" || page.Data.NextCursor == nil {
		t.Fatalf("unexpected first page: %s", first.Body)
	}
	last := requestFeed(router, "/api/v1/feed?limit=1&cursor="+url.QueryEscape(*page.Data.NextCursor), token)
	if last.Code != http.StatusOK {
		t.Fatalf("last page: status = %d, body = %s", last.Code, last.Body)
	}
	if err := json.Unmarshal(last.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data.Posts) != 1 || page.Data.Posts[0].ID != 41 || page.Data.Posts[0].Author.Username != "unknown" || page.Data.NextCursor != nil {
		t.Fatalf("unexpected last page: %s", last.Body)
	}
}

func TestFeedRouteEmptyAndUnavailable(t *testing.T) {
	for _, tt := range []struct {
		name     string
		ids      []int64
		err      error
		want     int
		wantBody string
	}{
		{"empty", nil, nil, http.StatusOK, `{"status":200,"data":{"posts":[],"next_cursor":null}}` + "\n"},
		{"relation service down", nil, status.Error(codes.Unavailable, "unavailable"), http.StatusServiceUnavailable, ""},
		{"post service timed out", []int64{12}, status.Error(codes.DeadlineExceeded, "timeout"), http.StatusGatewayTimeout, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			relation := feedRouteRelation{list: func(int64) ([]int64, error) {
				if len(tt.ids) == 0 {
					return nil, tt.err
				}
				return tt.ids, nil
			}}
			posts := feedRoutePost{list: func(*models.PostCursor, int32) ([]*models.PostDetailed, *models.PostCursor, error) {
				if len(tt.ids) == 0 {
					t.Fatal("unexpected post service call")
				}
				return nil, nil, tt.err
			}}
			router, token := setupFeedRoute(t, relation, posts)
			res := requestFeed(router, "/api/v1/feed", token)
			if res.Code != tt.want || (tt.wantBody != "" && res.Body.String() != tt.wantBody) {
				t.Fatalf("status = %d, body = %s", res.Code, res.Body)
			}
		})
	}
}
