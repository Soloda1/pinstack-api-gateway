package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	post_client "pinstack-api-gateway/internal/clients/post"
	user_client "pinstack-api-gateway/internal/clients/user"
	post_handler "pinstack-api-gateway/internal/handlers/post"
	"pinstack-api-gateway/internal/models"

	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const commentTestPath = "/api/v1/posts/42/comments"

var commentTestTime = time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)

type commentRoutePost struct {
	post_client.PostClient
	create func(postID, authorID int64, content string) (*models.Comment, error)
	list   func(postID int64, before *models.CommentCursor, limit int32) ([]models.Comment, *models.CommentCursor, error)
	update func(postID, commentID, authorID int64, content string) (*models.Comment, error)
	delete func(postID, commentID, authorID int64) error
	get    func(postID int64) (*models.PostDetailed, error)
}

func (s commentRoutePost) CreateComment(_ context.Context, postID, authorID int64, content string) (*models.Comment, error) {
	return s.create(postID, authorID, content)
}

func (s commentRoutePost) ListComments(_ context.Context, postID int64, before *models.CommentCursor, limit int32) ([]models.Comment, *models.CommentCursor, error) {
	return s.list(postID, before, limit)
}

func (s commentRoutePost) UpdateComment(_ context.Context, postID, commentID, authorID int64, content string) (*models.Comment, error) {
	return s.update(postID, commentID, authorID, content)
}

func (s commentRoutePost) DeleteComment(_ context.Context, postID, commentID, authorID int64) error {
	return s.delete(postID, commentID, authorID)
}

func (s commentRoutePost) GetPostByID(_ context.Context, postID int64) (*models.PostDetailed, error) {
	return s.get(postID)
}

func setupCommentRoute(t *testing.T, posts post_client.PostClient, users user_client.UserClient) (http.Handler, string) {
	t.Helper()
	return setupPostRouter(t, posts, users, nil)
}

func commentResult(id, authorID int64, content string) models.Comment {
	return models.Comment{
		ID:        id,
		PostID:    42,
		AuthorID:  authorID,
		Content:   content,
		CreatedAt: commentTestTime,
		UpdatedAt: commentTestTime,
	}
}

func TestCommentRoutesUseVerifiedAuthor(t *testing.T) {
	router, token := setupCommentRoute(t, commentRoutePost{
		create: func(postID, authorID int64, content string) (*models.Comment, error) {
			if postID != 42 || authorID != 7 || content != "Привет" {
				t.Fatalf("unexpected create arguments: post=%d, author=%d, content=%q", postID, authorID, content)
			}
			result := commentResult(17, authorID, content)
			return &result, nil
		},
		update: func(postID, commentID, authorID int64, content string) (*models.Comment, error) {
			if postID != 42 || authorID != 7 || commentID != 17 || content != "Правка" {
				t.Fatalf("unexpected update arguments: post=%d, comment=%d, author=%d, content=%q", postID, commentID, authorID, content)
			}
			result := commentResult(commentID, authorID, content)
			result.UpdatedAt = commentTestTime.Add(time.Second)
			return &result, nil
		},
		delete: func(postID, commentID, authorID int64) error {
			if postID != 42 || authorID != 7 || commentID != 17 {
				t.Fatalf("unexpected delete arguments: post=%d, comment=%d, author=%d", postID, commentID, authorID)
			}
			return nil
		},
	}, feedRouteUser{})

	item := commentTestPath + "/17"
	for _, request := range []struct{ method, path string }{
		{http.MethodPost, commentTestPath}, {http.MethodPut, item}, {http.MethodDelete, item},
	} {
		checkPostRouteStatus(t, requestPostRoute(router, request.method, request.path, "", "{}"), http.StatusUnauthorized)
		checkPostRouteStatus(t, requestPostRoute(router, request.method, request.path, "malformed", "{}"), http.StatusUnauthorized)
	}

	for _, body := range []string{
		`{"content":"Привет","author_id":99}`, `{"content":"Привет","post_id":999}`,
		`{"content":"Привет"}{}`, `{"content":4}`, `{"content":null}`, `null`, `{}`,
		"{\"content\":\"" + string([]byte{0xff}) + "\"}",
	} {
		checkPostRouteStatus(t, requestPostRoute(router, http.MethodPost, commentTestPath, token, body), http.StatusBadRequest)
	}
	overLimit := `{"content":"` + strings.Repeat("x", 32*1024) + `"}`
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodPost, commentTestPath, token, overLimit), http.StatusRequestEntityTooLarge)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodPut, item, token, overLimit), http.StatusRequestEntityTooLarge)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodDelete, commentTestPath+"/0", token, ""), http.StatusBadRequest)

	created := requestPostRoute(router, http.MethodPost, commentTestPath+"?author_id=99", token, `{"content":"Привет"}`)
	checkPostRouteStatus(t, created, http.StatusCreated)
	first := readPostRouteData[models.Comment](t, created)
	if first.ID != 17 || first.AuthorID != 7 || first.Content != "Привет" || !first.CreatedAt.Equal(commentTestTime) {
		t.Fatalf("unexpected created comment: %+v", first)
	}
	updated := requestPostRoute(router, http.MethodPut, item, token, `{"content":"Правка"}`)
	checkPostRouteStatus(t, updated, http.StatusOK)
	edited := readPostRouteData[models.Comment](t, updated)
	if edited.ID != first.ID || edited.AuthorID != first.AuthorID || edited.Content != "Правка" ||
		!edited.CreatedAt.Equal(first.CreatedAt) || !edited.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("unexpected edited comment: %+v", edited)
	}
	deleted := requestPostRoute(router, http.MethodDelete, item, token, "")
	checkPostRouteStatus(t, deleted, http.StatusNoContent)
	if deleted.Body.Len() != 0 {
		t.Fatal("204 had a response body")
	}
}

func TestCommentRoutePublicPagination(t *testing.T) {
	router, _ := setupCommentRoute(t, commentRoutePost{
		list: func(postID int64, before *models.CommentCursor, limit int32) ([]models.Comment, *models.CommentCursor, error) {
			if postID == 44 {
				return nil, nil, nil
			}
			if postID != 42 {
				t.Fatalf("unexpected post ID: %d", postID)
			}
			if before != nil {
				if limit != 1 || before.PostID != 42 || before.CommentID != 17 || !before.CreatedAt.Equal(commentTestTime) {
					t.Fatalf("unexpected cursor: %+v, limit=%d", before, limit)
				}
				return []models.Comment{commentResult(16, 8, "Раньше")}, nil, nil
			}
			if limit != 20 {
				t.Fatalf("unexpected default limit: %d", limit)
			}
			return []models.Comment{commentResult(17, 7, "Позже")}, &models.CommentCursor{
				PostID: 42, CommentID: 17, CreatedAt: commentTestTime,
			}, nil
		},
		get: func(postID int64) (*models.PostDetailed, error) {
			if postID != 42 {
				t.Fatalf("unexpected post ID in get: %d", postID)
			}
			return nil, custom_errors.ErrPostNotFound
		},
	}, nil)
	res := requestPostRoute(router, http.MethodGet, commentTestPath, "", "")
	checkPostRouteStatus(t, res, http.StatusOK)
	page := readPostRouteData[post_handler.CommentPage](t, res)
	if len(page.Comments) != 1 || page.Comments[0].ID != 17 || page.NextCursor == nil {
		t.Fatalf("unexpected first comment page: %+v", page)
	}
	query := url.Values{"limit": {"1"}, "cursor": {*page.NextCursor}}.Encode()
	res = requestPostRoute(router, http.MethodGet, commentTestPath+"?"+query, "", "")
	checkPostRouteStatus(t, res, http.StatusOK)
	last := readPostRouteData[post_handler.CommentPage](t, res)
	if len(last.Comments) != 1 || last.Comments[0].ID != 16 || last.NextCursor != nil {
		t.Fatalf("unexpected last comment page: %+v", last)
	}
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodGet, "/api/v1/posts/44/comments?"+query, "", ""), http.StatusBadRequest)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodGet, "/api/v1/posts/0/comments", "", ""), http.StatusBadRequest)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodGet, "/api/v1/posts/42", "", ""), http.StatusNotFound)
	for _, invalid := range []string{"limit=0", "limit=101", "limit=2&limit=3", "cursor=", "cursor=bad", "cursor=%zz"} {
		checkPostRouteStatus(t, requestPostRoute(router, http.MethodGet, commentTestPath+"?"+invalid, "", ""), http.StatusBadRequest)
	}

	empty := requestPostRoute(router, http.MethodGet, "/api/v1/posts/44/comments", "", "")
	checkPostRouteStatus(t, empty, http.StatusOK)
	if empty.Body.String() != "{\"status\":200,\"data\":{\"comments\":[],\"next_cursor\":null}}\n" {
		t.Fatalf("unexpected empty comment page: %s", empty.Body.String())
	}
}

func TestCommentRoutesMapPostServiceErrors(t *testing.T) {
	const privateError = "private upstream detail"
	for code, want := range map[codes.Code]int{
		codes.InvalidArgument:  http.StatusBadRequest,
		codes.NotFound:         http.StatusNotFound,
		codes.Unavailable:      http.StatusServiceUnavailable,
		codes.Unimplemented:    http.StatusServiceUnavailable,
		codes.DeadlineExceeded: http.StatusGatewayTimeout,
		codes.Internal:         http.StatusInternalServerError,
	} {
		t.Run(code.String(), func(t *testing.T) {
			router, _ := setupCommentRoute(t, commentRoutePost{
				list: func(int64, *models.CommentCursor, int32) ([]models.Comment, *models.CommentCursor, error) {
					return nil, nil, status.Error(code, privateError)
				},
			}, nil)
			res := requestPostRoute(router, http.MethodGet, commentTestPath, "", "")
			checkPostRouteStatus(t, res, want)
			if strings.Contains(res.Body.String(), privateError) || strings.Contains(res.Body.String(), `"data"`) {
				t.Errorf("error response included upstream details: %s", res.Body.String())
			}
		})
	}

	router, token := setupCommentRoute(t, commentRoutePost{
		update: func(postID, _, _ int64, _ string) (*models.Comment, error) {
			if postID == 42 {
				return nil, status.Error(codes.PermissionDenied, privateError)
			}
			return nil, status.Error(codes.NotFound, privateError)
		},
	}, feedRouteUser{})
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodPut, commentTestPath+"/17", token, `{"content":"Чужой текст"}`), http.StatusForbidden)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodPut, "/api/v1/posts/44/comments/17", token, `{"content":"Другой пост"}`), http.StatusNotFound)
}
