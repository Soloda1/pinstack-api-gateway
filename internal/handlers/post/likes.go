package post_handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"pinstack-api-gateway/internal/utils"

	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// SetPostLike godoc
// @Summary Like a post
// @Description Repeating the request leaves one like from the current user.
// @Tags likes
// @Security BearerAuth
// @Param post_id path int true "Post ID"
// @Success 204 "Like set"
// @Failure 400 {object} utils.ErrorResponse "Invalid post ID"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 404 {object} utils.ErrorResponse "Post not found"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/likes/me [put]
func (h *PostHandler) SetPostLike(w http.ResponseWriter, r *http.Request) {
	postID, userID, ok := readLikeTarget(w, r)
	if !ok {
		return
	}
	if err := h.postClient.SetPostLike(r.Context(), postID, userID); err != nil {
		h.sendLikeError(w, "set", postID, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemovePostLike godoc
// @Summary Remove your like from a post
// @Description An existing post without a like from the current user also returns 204.
// @Tags likes
// @Security BearerAuth
// @Param post_id path int true "Post ID"
// @Success 204 "Like removed"
// @Failure 400 {object} utils.ErrorResponse "Invalid post ID"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 404 {object} utils.ErrorResponse "Post not found"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/likes/me [delete]
func (h *PostHandler) RemovePostLike(w http.ResponseWriter, r *http.Request) {
	postID, userID, ok := readLikeTarget(w, r)
	if !ok {
		return
	}
	if err := h.postClient.RemovePostLike(r.Context(), postID, userID); err != nil {
		h.sendLikeError(w, "remove", postID, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetPostLike godoc
// @Summary Get the like count and your like status
// @Tags likes
// @Produce json
// @Security BearerAuth
// @Param post_id path int true "Post ID"
// @Success 200 {object} utils.Response{data=models.PostLikeSummary} "Like count and personal status"
// @Failure 400 {object} utils.ErrorResponse "Invalid post ID"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 404 {object} utils.ErrorResponse "Post not found"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/likes/me [get]
func (h *PostHandler) GetPostLike(w http.ResponseWriter, r *http.Request) {
	postID, userID, ok := readLikeTarget(w, r)
	if !ok {
		return
	}
	summary, err := h.postClient.GetPostLike(r.Context(), postID, userID)
	if err != nil {
		h.sendLikeError(w, "get", postID, err)
		return
	}
	utils.Send(w, http.StatusOK, summary)
}

func readLikeTarget(w http.ResponseWriter, r *http.Request) (postID, userID int64, ok bool) {
	userID, ok = readPostUserID(w, r)
	if !ok {
		return 0, 0, false
	}
	postID, ok = readPostRouteID(w, r, "post_id")
	return postID, userID, ok
}

func (h *PostHandler) sendLikeError(w http.ResponseWriter, operation string, postID int64, err error) {
	code := status.Code(err)
	switch {
	case code == codes.InvalidArgument:
		utils.SendError(w, http.StatusBadRequest, "invalid post like request")
	case code == codes.NotFound:
		utils.SendError(w, http.StatusNotFound, custom_errors.ErrPostNotFound.Error())
	case code == codes.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
		utils.SendError(w, http.StatusGatewayTimeout, "post like request timed out")
	case code == codes.Unavailable || code == codes.Unimplemented:
		utils.SendError(w, http.StatusServiceUnavailable, custom_errors.ErrExternalServiceUnavailable.Error())
	default:
		h.log.Error("Post like request failed", slog.String("operation", operation), slog.Int64("post_id", postID), slog.String("grpc_code", code.String()))
		utils.SendError(w, http.StatusInternalServerError, custom_errors.ErrExternalServiceError.Error())
	}
}
