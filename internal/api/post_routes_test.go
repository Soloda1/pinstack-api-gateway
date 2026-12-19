package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pinstack-api-gateway/config"
	post_client "pinstack-api-gateway/internal/clients/post"
	relation_client "pinstack-api-gateway/internal/clients/relation"
	user_client "pinstack-api-gateway/internal/clients/user"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/middlewares"

	"github.com/golang-jwt/jwt/v5"
)

func setupPostRouter(t *testing.T, posts post_client.PostClient, users user_client.UserClient, relations relation_client.RelationClient) (http.Handler, string) {
	t.Helper()
	const secret = "post-route-test-signing-key"
	router := NewRouter(logger.New("test"), users, nil, posts, relations, nil, feedRouteMetrics{})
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
