package post_handler

import (
	"net/http"
	"strconv"

	post_client "pinstack-api-gateway/internal/clients/post"
	user_client "pinstack-api-gateway/internal/clients/user"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/utils"

	"github.com/go-chi/chi/v5"
	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
)

type PostHandler struct {
	postClient post_client.PostClient
	userClient user_client.UserClient
	log        *logger.Logger
}

func NewPostHandler(postClient post_client.PostClient, userClient user_client.UserClient, log *logger.Logger) *PostHandler {
	return &PostHandler{
		postClient: postClient,
		userClient: userClient,
		log:        log,
	}
}

func readPostRouteID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		utils.SendError(w, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return id, true
}

func readPostUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	claims, err := middlewares.GetClaimsFromContext(r.Context())
	if err != nil || claims == nil || claims.UserID <= 0 {
		utils.SendError(w, http.StatusUnauthorized, custom_errors.ErrUnauthenticated.Error())
		return 0, false
	}
	return claims.UserID, true
}
