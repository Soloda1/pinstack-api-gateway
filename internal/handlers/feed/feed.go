package feed_handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	post_handler "pinstack-api-gateway/internal/handlers/post"
	"pinstack-api-gateway/internal/logger"
	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/models"
	"pinstack-api-gateway/internal/utils"

	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const defaultLimit = 20
const maxLimit = 100

type FeedHandler struct {
	log            *logger.Logger
	postClient     postsByAuthorsLister
	relationClient followeeIDsLister
}

func NewFeedHandler(log *logger.Logger, postClient postsByAuthorsLister, relationClient followeeIDsLister) *FeedHandler {
	return &FeedHandler{log: log, postClient: postClient, relationClient: relationClient}
}

type PostItem struct {
	post_handler.ListPostItem
	LikedByMe *bool `json:"liked_by_me,omitempty"`
}

type Response struct {
	Posts      []PostItem `json:"posts"`
	NextCursor *string    `json:"next_cursor" extensions:"x-nullable"`
}

// List godoc
// @Summary List posts from followed accounts
// @Description Posts are ordered by creation time and ID, newest first. Each post includes its like count and the current reader's like status. Omit cursor for the first page. An empty feed returns an empty posts array and a null next_cursor.
// @Tags feed
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Maximum number of posts" default(20) minimum(1) maximum(100)
// @Param cursor query string false "The next_cursor returned by the previous page"
// @Success 200 {object} utils.Response{data=Response} "Feed page"
// @Failure 400 {object} utils.ErrorResponse "Invalid pagination parameters"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Timed out waiting for a service"
// @Router /feed [get]
func (h *FeedHandler) List(w http.ResponseWriter, r *http.Request) {
	claims, err := middlewares.GetClaimsFromContext(r.Context())
	if err != nil || claims == nil || claims.UserID <= 0 {
		utils.SendError(w, http.StatusUnauthorized, custom_errors.ErrUnauthenticated.Error())
		return
	}
	limit, cursor, err := feedQuery(r.URL.RawQuery)
	if err != nil {
		utils.SendError(w, http.StatusBadRequest, custom_errors.ErrInvalidInput.Error())
		return
	}

	posts, next, err := h.listPosts(r.Context(), claims.UserID, cursor, limit)
	if err != nil {
		code := status.Code(err)
		h.log.Error("Failed to load feed", slog.String("grpc_code", code.String()), slog.Int64("viewer_id", claims.UserID))
		switch {
		case errors.Is(err, context.DeadlineExceeded) || code == codes.DeadlineExceeded:
			utils.SendError(w, http.StatusGatewayTimeout, "feed request timed out")
		case code == codes.Unavailable || code == codes.Unimplemented:
			utils.SendError(w, http.StatusServiceUnavailable, custom_errors.ErrExternalServiceUnavailable.Error())
		default:
			utils.SendError(w, http.StatusInternalServerError, custom_errors.ErrExternalServiceError.Error())
		}
		return
	}

	resp := Response{Posts: make([]PostItem, 0, len(posts))}
	for _, post := range posts {
		author := post.Author
		if author == nil {
			author = utils.GenerateUnknownAuthor()
		}
		resp.Posts = append(resp.Posts, PostItem{ListPostItem: post_handler.NewListPostItem(post, author), LikedByMe: post.LikedByMe})
	}
	if next != nil {
		value := encodeCursor(next)
		resp.NextCursor = &value
	}
	utils.Send(w, http.StatusOK, resp)
}

func feedQuery(raw string) (int32, *models.PostCursor, error) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return 0, nil, err
	}
	limit := int32(defaultLimit)
	if values, ok := params["limit"]; ok {
		if len(values) != 1 {
			return 0, nil, custom_errors.ErrInvalidInput
		}
		n, err := strconv.ParseInt(values[0], 10, 32)
		if err != nil || n < 1 || n > maxLimit {
			return 0, nil, custom_errors.ErrInvalidInput
		}
		limit = int32(n)
	}
	if values, ok := params["cursor"]; ok {
		if len(values) != 1 {
			return 0, nil, errInvalidCursor
		}
		cursor, err := decodeCursor(values[0])
		return limit, cursor, err
	}
	return limit, nil, nil
}
