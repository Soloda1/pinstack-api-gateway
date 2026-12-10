package post_handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	postclient "pinstack-api-gateway/internal/clients/post"
	userclient "pinstack-api-gateway/internal/clients/user"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/models"

	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
)

type postCreatorStub struct {
	postclient.PostClient
	create func(*models.CreatePostDTO) (*models.PostDetailed, error)
}

func (s postCreatorStub) CreatePost(_ context.Context, post *models.CreatePostDTO) (*models.PostDetailed, error) {
	return s.create(post)
}

type postAuthorStub struct {
	userclient.UserClient
	get func(int64) (*models.User, error)
}

func (s postAuthorStub) GetUser(_ context.Context, id int64) (*models.User, error) {
	return s.get(id)
}

func TestCreateResolvesAuthorBeforeTheWrite(t *testing.T) {
	for _, test := range []struct {
		name            string
		authorAvailable bool
		status          int
	}{
		{"author becomes unavailable during creation", true, http.StatusCreated},
		{"author unavailable before creation", false, http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			const authorID, postID = int64(7), int64(42)
			committed := false
			post := postCreatorStub{create: func(dto *models.CreatePostDTO) (*models.PostDetailed, error) {
				if dto.AuthorID != authorID {
					t.Fatalf("author ID = %d, want %d", dto.AuthorID, authorID)
				}
				committed = true
				return &models.PostDetailed{Post: &models.Post{ID: postID, AuthorID: authorID, Title: dto.Title}}, nil
			}}
			author := postAuthorStub{get: func(id int64) (*models.User, error) {
				if !test.authorAvailable || committed {
					return nil, custom_errors.ErrExternalServiceError
				}
				return &models.User{ID: id, Username: "author", Email: "author@example.test"}, nil
			}}
			ctx := context.WithValue(t.Context(), middlewares.ClaimsKey, &middlewares.Claims{UserID: authorID})
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/posts", strings.NewReader(
				`{"title":"Post title","content":"Post content"}`,
			))
			response := httptest.NewRecorder()
			NewPostHandler(post, author, logger.New("test")).Create(response, request)

			if response.Code != test.status || committed != test.authorAvailable {
				t.Fatalf("response status = %d, committed = %v; want %d, committed = %v", response.Code, committed, test.status, test.authorAvailable)
			}
			if committed {
				var responseBody struct {
					Data CreatePostResponse `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
					t.Fatal(err)
				}
				data := responseBody.Data
				if data.ID != postID || data.AuthorID != authorID || data.AuthorUsername != "author" || data.AuthorEmail != "author@example.test" {
					t.Fatalf("unexpected post or author in response: %+v", data)
				}
			}
		})
	}
}
