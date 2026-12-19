package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"pinstack-api-gateway/config"
	"pinstack-api-gateway/internal/clients/decorator"
	post_client "pinstack-api-gateway/internal/clients/post"
	relation_client "pinstack-api-gateway/internal/clients/relation"
	user_client "pinstack-api-gateway/internal/clients/user"
	comment_handler "pinstack-api-gateway/internal/handlers/comment"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/models"

	"github.com/golang-jwt/jwt/v5"
	pb "github.com/soloda1/pinstack-proto-definitions/gen/go/pinstack-proto-definitions/post/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const commentTestPath = "/api/v1/posts/42/comments"

var commentTestTime = time.Date(2026, 12, 1, 0, 0, 0, 123456000, time.UTC)

type commentRouteRPC struct {
	pb.UnimplementedPostServiceServer
	create  func(context.Context, *pb.CreateCommentRequest) (*pb.Comment, error)
	list    func(context.Context, *pb.ListCommentsRequest) (*pb.ListCommentsResponse, error)
	update  func(context.Context, *pb.UpdateCommentRequest) (*pb.Comment, error)
	delete  func(context.Context, *pb.DeleteCommentRequest) (*emptypb.Empty, error)
	getPost func(context.Context, *pb.GetPostRequest) (*pb.Post, error)
}

func (s commentRouteRPC) CreateComment(ctx context.Context, req *pb.CreateCommentRequest) (*pb.Comment, error) {
	return s.create(ctx, req)
}

func (s commentRouteRPC) ListComments(ctx context.Context, req *pb.ListCommentsRequest) (*pb.ListCommentsResponse, error) {
	return s.list(ctx, req)
}

func (s commentRouteRPC) UpdateComment(ctx context.Context, req *pb.UpdateCommentRequest) (*pb.Comment, error) {
	return s.update(ctx, req)
}

func (s commentRouteRPC) DeleteComment(ctx context.Context, req *pb.DeleteCommentRequest) (*emptypb.Empty, error) {
	return s.delete(ctx, req)
}

func (s commentRouteRPC) GetPost(ctx context.Context, req *pb.GetPostRequest) (*pb.Post, error) {
	return s.getPost(ctx, req)
}

type postRouteMetrics struct{ feedRouteMetrics }

func (postRouteMetrics) IncGRPCClientRequestsTotal(string, string, string)              {}
func (postRouteMetrics) ObserveGRPCClientRequestDuration(string, string, time.Duration) {}
func (postRouteMetrics) IncProxyRequestsTotal(string, string, string)                   {}
func (postRouteMetrics) ObserveProxyRequestDuration(string, string, time.Duration)      {}

func setupCommentRoute(t *testing.T, rpc pb.PostServiceServer, users user_client.UserClient) (http.Handler, string) {
	t.Helper()
	return setupPostRoute(t, rpc, users, nil)
}

func setupPostRoute(t *testing.T, rpc pb.PostServiceServer, users user_client.UserClient, relations relation_client.RelationClient) (http.Handler, string) {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterPostServiceServer(server, rpc)
	t.Cleanup(server.Stop)
	go func() { _ = server.Serve(listener) }()

	conn, err := grpc.NewClient("passthrough:///post-route-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	const secret = "post-route-test-signing-key"
	log := logger.New("test")
	metrics := postRouteMetrics{}
	client := decorator.NewPostClientWithMetrics(post_client.NewPostClient(conn, log), metrics)
	router := NewRouter(log, users, nil, client, relations, nil, metrics)
	router.Setup(&config.Config{HTTPServer: config.HTTPServer{Timeout: 15}, JWT: config.JWT{Secret: secret}})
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

func requestPostRoute(router http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func checkPostRouteStatus(t *testing.T, res *httptest.ResponseRecorder, want int) {
	t.Helper()
	if res.Code != want {
		t.Fatalf("status = %d, want %d, response = %q", res.Code, want, res.Body.String())
	}
}

func readPostRouteData[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var body struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

func rpcComment(postID, commentID, authorID int64, content string) *pb.Comment {
	return &pb.Comment{
		Id: commentID, PostId: postID, AuthorId: authorID, Content: content,
		CreatedAt: timestamppb.New(commentTestTime), UpdatedAt: timestamppb.New(commentTestTime),
	}
}

func TestCommentRoutesWriteThroughPostGRPC(t *testing.T) {
	router, token := setupCommentRoute(t, commentRouteRPC{
		create: func(ctx context.Context, req *pb.CreateCommentRequest) (*pb.Comment, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > 5100*time.Millisecond {
				t.Error("Post Service did not receive the comment deadline")
			}
			if req.GetPostId() != 42 || req.GetAuthorId() != 7 || req.GetContent() != "Привет" {
				t.Error("create RPC did not carry the matching post, JWT actor and content")
				return nil, status.Error(codes.Internal, "unexpected create request")
			}
			return rpcComment(42, 17, 7, req.GetContent()), nil
		},
		update: func(_ context.Context, req *pb.UpdateCommentRequest) (*pb.Comment, error) {
			if req.GetAuthorId() != 7 || req.GetPostId() != 42 || req.GetCommentId() != 17 || req.GetContent() != "Правка" {
				t.Error("update RPC did not carry the matching post, comment, JWT actor and content")
				return nil, status.Error(codes.Internal, "unexpected update request")
			}
			result := rpcComment(42, 17, 7, req.GetContent())
			result.UpdatedAt = timestamppb.New(commentTestTime.Add(time.Second))
			return result, nil
		},
		delete: func(_ context.Context, req *pb.DeleteCommentRequest) (*emptypb.Empty, error) {
			if req.GetAuthorId() != 7 || req.GetPostId() != 42 || req.GetCommentId() != 17 {
				t.Error("delete RPC did not carry the matching post, comment and JWT actor")
				return nil, status.Error(codes.Internal, "unexpected delete request")
			}
			return &emptypb.Empty{}, nil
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
	router, _ := setupCommentRoute(t, commentRouteRPC{
		list: func(_ context.Context, req *pb.ListCommentsRequest) (*pb.ListCommentsResponse, error) {
			if req.GetPostId() == 44 {
				return &pb.ListCommentsResponse{}, nil
			}
			if req.GetPostId() != 42 {
				t.Error("invalid cursor or post ID reached Post Service")
				return nil, status.Error(codes.Internal, "unexpected post ID")
			}
			if before := req.GetBefore(); before != nil {
				if req.GetLimit() != 1 || before.GetPostId() != 42 || before.GetCommentId() != 17 ||
					!before.GetCreatedAt().AsTime().Equal(commentTestTime) {
					t.Error("comment cursor lost post, ID or timestamp precision")
					return nil, status.Error(codes.Internal, "unexpected cursor")
				}
				return &pb.ListCommentsResponse{Comments: []*pb.Comment{rpcComment(42, 16, 8, "Раньше")}}, nil
			}
			if req.GetLimit() != 20 {
				t.Error("list without limit did not use the documented default")
			}
			return &pb.ListCommentsResponse{
				Comments:   []*pb.Comment{rpcComment(42, 17, 7, "Позже")},
				NextCursor: &pb.CommentCursor{PostId: 42, CommentId: 17, CreatedAt: timestamppb.New(commentTestTime)},
			}, nil
		},
		getPost: func(_ context.Context, req *pb.GetPostRequest) (*pb.Post, error) {
			if req.GetId() != 42 {
				t.Error("existing post route lost its path parameter")
			}
			return nil, status.Error(codes.NotFound, "post not found")
		},
	}, nil)
	res := requestPostRoute(router, http.MethodGet, commentTestPath, "", "")
	checkPostRouteStatus(t, res, http.StatusOK)
	page := readPostRouteData[comment_handler.Page](t, res)
	if len(page.Comments) != 1 || page.Comments[0].ID != 17 || page.NextCursor == nil {
		t.Fatalf("unexpected first comment page: %+v", page)
	}
	query := url.Values{"limit": {"1"}, "cursor": {*page.NextCursor}}.Encode()
	res = requestPostRoute(router, http.MethodGet, commentTestPath+"?"+query, "", "")
	checkPostRouteStatus(t, res, http.StatusOK)
	last := readPostRouteData[comment_handler.Page](t, res)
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
	router, token := setupCommentRoute(t, commentRouteRPC{
		list: func(_ context.Context, req *pb.ListCommentsRequest) (*pb.ListCommentsResponse, error) {
			if req.GetPostId() == 500 {
				return &pb.ListCommentsResponse{Comments: []*pb.Comment{rpcComment(99, 17, 7, "wrong post")}}, nil
			}
			return nil, status.Error(codes.Code(req.GetPostId()), privateError)
		},
		update: func(_ context.Context, req *pb.UpdateCommentRequest) (*pb.Comment, error) {
			if req.GetPostId() == 42 {
				return nil, status.Error(codes.PermissionDenied, privateError)
			}
			return nil, status.Error(codes.NotFound, privateError)
		},
	}, feedRouteUser{})
	for code, want := range map[codes.Code]int{
		codes.InvalidArgument:  http.StatusBadRequest,
		codes.NotFound:         http.StatusNotFound,
		codes.Unavailable:      http.StatusServiceUnavailable,
		codes.Unimplemented:    http.StatusServiceUnavailable,
		codes.DeadlineExceeded: http.StatusGatewayTimeout,
		codes.Internal:         http.StatusInternalServerError,
	} {
		path := "/api/v1/posts/" + strconv.FormatUint(uint64(code), 10) + "/comments"
		res := requestPostRoute(router, http.MethodGet, path, "", "")
		checkPostRouteStatus(t, res, want)
		if strings.Contains(res.Body.String(), privateError) || strings.Contains(res.Body.String(), `"data"`) {
			t.Errorf("error response included upstream details: %s", res.Body.String())
		}
	}
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodGet, "/api/v1/posts/500/comments", "", ""), http.StatusInternalServerError)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodPut, commentTestPath+"/17", token, `{"content":"Чужой текст"}`), http.StatusForbidden)
	checkPostRouteStatus(t, requestPostRoute(router, http.MethodPut, "/api/v1/posts/44/comments/17", token, `{"content":"Другой пост"}`), http.StatusNotFound)
}
