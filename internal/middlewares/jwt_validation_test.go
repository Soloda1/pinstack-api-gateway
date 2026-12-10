package middlewares

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	userclient "pinstack-api-gateway/internal/clients/user"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
)

type activeAccountStub struct {
	userclient.UserClient
	err error
}

func (stub activeAccountStub) GetUser(_ context.Context, id int64) (*models.User, error) {
	if stub.err != nil {
		return nil, stub.err
	}
	return &models.User{ID: id}, nil
}

func TestJWTValidationChecksCurrentAccount(t *testing.T) {
	const userID int64 = 42
	const secret = "local-middleware-test"
	claims := &Claims{
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))},
		UserID:           userID,
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		lookupErr  error
		wantStatus int
	}{
		{"active account", nil, http.StatusNoContent},
		{"deleted account", custom_errors.ErrUserNotFound, http.StatusUnauthorized},
		{"user service unavailable", custom_errors.ErrExternalServiceError, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			reachedHandler := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reachedHandler = true
				claims, err := GetClaimsFromContext(r.Context())
				if err != nil || claims.UserID != userID {
					t.Fatalf("unexpected claims: %v, %v", claims, err)
				}
				w.WriteHeader(http.StatusNoContent)
			})
			request := httptest.NewRequest(http.MethodGet, "/api/v1/notification/feed", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			JWTValidationMiddleware(secret, activeAccountStub{err: test.lookupErr}, logger.New("test"))(next).ServeHTTP(response, request)

			if response.Code != test.wantStatus || reachedHandler != (test.lookupErr == nil) {
				t.Fatalf("HTTP %d, handler reached: %v; want HTTP %d", response.Code, reachedHandler, test.wantStatus)
			}
		})
	}
}
