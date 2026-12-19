package post_handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"unicode/utf8"

	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/models"
	"pinstack-api-gateway/internal/utils"

	"github.com/go-chi/chi/v5"
	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const maxBodyBytes = 32 * 1024

type CommentContentRequest struct {
	Content string `json:"content" binding:"required"`
} // @name comment_handler.ContentRequest

type CommentPage struct {
	Comments   []models.Comment `json:"comments"`
	NextCursor *string          `json:"next_cursor" extensions:"x-nullable"`
} // @name comment_handler.Page

// ListComments godoc
// @Summary List comments on a post
// @Description Returns comments from newest to oldest, ordered by creation time and ID. Use the cursor only with the post that returned it.
// @Tags comments
// @Produce json
// @Param post_id path int true "Post ID"
// @Param limit query int false "Maximum number of comments" default(20) minimum(1) maximum(100)
// @Param cursor query string false "The next_cursor returned by the previous page"
// @Success 200 {object} utils.Response{data=CommentPage} "Comment page"
// @Failure 400 {object} utils.ErrorResponse "Invalid post ID or pagination parameters"
// @Failure 404 {object} utils.ErrorResponse "Post not found"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "Post Service unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/comments [get]
func (h *PostHandler) ListComments(w http.ResponseWriter, r *http.Request) {
	postID, ok := readCommentRouteID(w, r, "post_id")
	if !ok {
		return
	}
	limit, before, err := commentQuery(r.URL.RawQuery, postID)
	if err != nil {
		utils.SendError(w, http.StatusBadRequest, "invalid comment pagination")
		return
	}
	comments, next, err := h.postClient.ListComments(r.Context(), postID, before, limit)
	if err != nil {
		h.sendCommentError(w, "list", postID, err)
		return
	}
	if comments == nil {
		comments = []models.Comment{}
	}
	response := CommentPage{Comments: comments}
	if next != nil {
		encoded := encodeCommentCursor(next)
		response.NextCursor = &encoded
	}
	utils.Send(w, http.StatusOK, response)
}

// CreateComment godoc
// @Summary Add a comment to a post
// @Description Text must contain 1 to 2000 Unicode code points after trimming whitespace.
// @Tags comments
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param post_id path int true "Post ID"
// @Param body body CommentContentRequest true "Comment text"
// @Success 201 {object} utils.Response{data=models.Comment} "Created comment"
// @Failure 400 {object} utils.ErrorResponse "Invalid ID or comment body"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 404 {object} utils.ErrorResponse "Post not found"
// @Failure 413 {object} utils.ErrorResponse "Request body exceeds 32 KiB"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/comments [post]
func (h *PostHandler) CreateComment(w http.ResponseWriter, r *http.Request) {
	postID, ok := readCommentRouteID(w, r, "post_id")
	if !ok {
		return
	}
	authorID, ok := readCommentAuthorID(w, r)
	if !ok {
		return
	}
	content, ok := readCommentContent(w, r)
	if !ok {
		return
	}
	comment, err := h.postClient.CreateComment(r.Context(), postID, authorID, content)
	if err != nil {
		h.sendCommentError(w, "create", postID, err)
		return
	}
	utils.Send(w, http.StatusCreated, comment)
}

// UpdateComment godoc
// @Summary Edit your comment
// @Description Replaces the text and updates updated_at. The comment keeps its position in the list.
// @Tags comments
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param post_id path int true "Post ID"
// @Param comment_id path int true "Comment ID"
// @Param body body CommentContentRequest true "New comment text"
// @Success 200 {object} utils.Response{data=models.Comment} "Updated comment"
// @Failure 400 {object} utils.ErrorResponse "Invalid IDs or comment body"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 403 {object} utils.ErrorResponse "The current user does not own the comment"
// @Failure 404 {object} utils.ErrorResponse "Post or comment not found"
// @Failure 413 {object} utils.ErrorResponse "Request body exceeds 32 KiB"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/comments/{comment_id} [put]
func (h *PostHandler) UpdateComment(w http.ResponseWriter, r *http.Request) {
	postID, ok := readCommentRouteID(w, r, "post_id")
	if !ok {
		return
	}
	commentID, ok := readCommentRouteID(w, r, "comment_id")
	if !ok {
		return
	}
	authorID, ok := readCommentAuthorID(w, r)
	if !ok {
		return
	}
	content, ok := readCommentContent(w, r)
	if !ok {
		return
	}
	comment, err := h.postClient.UpdateComment(r.Context(), postID, commentID, authorID, content)
	if err != nil {
		h.sendCommentError(w, "update", postID, err)
		return
	}
	utils.Send(w, http.StatusOK, comment)
}

// DeleteComment godoc
// @Summary Delete your comment
// @Tags comments
// @Produce json
// @Security BearerAuth
// @Param post_id path int true "Post ID"
// @Param comment_id path int true "Comment ID"
// @Success 204 "Comment deleted"
// @Failure 400 {object} utils.ErrorResponse "Invalid IDs"
// @Failure 401 {object} utils.ErrorResponse "Invalid or missing access token"
// @Failure 403 {object} utils.ErrorResponse "The current user does not own the comment"
// @Failure 404 {object} utils.ErrorResponse "Post or comment not found"
// @Failure 500 {object} utils.ErrorResponse "Internal service error"
// @Failure 503 {object} utils.ErrorResponse "A required service is unavailable"
// @Failure 504 {object} utils.ErrorResponse "Post Service timed out"
// @Router /posts/{post_id}/comments/{comment_id} [delete]
func (h *PostHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	postID, ok := readCommentRouteID(w, r, "post_id")
	if !ok {
		return
	}
	commentID, ok := readCommentRouteID(w, r, "comment_id")
	if !ok {
		return
	}
	authorID, ok := readCommentAuthorID(w, r)
	if !ok {
		return
	}
	if err := h.postClient.DeleteComment(r.Context(), postID, commentID, authorID); err != nil {
		h.sendCommentError(w, "delete", postID, err)
		return
	}
	utils.Send(w, http.StatusNoContent, nil)
}

func readCommentRouteID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		utils.SendError(w, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return id, true
}

func readCommentAuthorID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	claims, err := middlewares.GetClaimsFromContext(r.Context())
	if err != nil || claims == nil || claims.UserID <= 0 {
		utils.SendError(w, http.StatusUnauthorized, custom_errors.ErrUnauthenticated.Error())
		return 0, false
	}
	return claims.UserID, true
}

func readCommentContent(w http.ResponseWriter, r *http.Request) (string, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	var sizeError *http.MaxBytesError
	if errors.As(err, &sizeError) {
		utils.SendError(w, http.StatusRequestEntityTooLarge, "comment body too large")
		return "", false
	}
	if err != nil || !utf8.Valid(body) {
		utils.SendError(w, http.StatusBadRequest, "invalid comment body")
		return "", false
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var request CommentContentRequest
	if err := decoder.Decode(&request); err != nil || request.Content == "" || decoder.Decode(new(any)) != io.EOF {
		utils.SendError(w, http.StatusBadRequest, "invalid comment body")
		return "", false
	}
	return request.Content, true
}

func (h *PostHandler) sendCommentError(w http.ResponseWriter, operation string, postID int64, err error) {
	code := status.Code(err)
	switch {
	case code == codes.InvalidArgument:
		utils.SendError(w, http.StatusBadRequest, "invalid comment request")
	case code == codes.NotFound:
		utils.SendError(w, http.StatusNotFound, "post or comment not found")
	case code == codes.PermissionDenied:
		utils.SendError(w, http.StatusForbidden, custom_errors.ErrForbidden.Error())
	case code == codes.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
		utils.SendError(w, http.StatusGatewayTimeout, "comment request timed out")
	case code == codes.Unavailable || code == codes.Unimplemented:
		utils.SendError(w, http.StatusServiceUnavailable, custom_errors.ErrExternalServiceUnavailable.Error())
	default:
		h.log.Error("Comment request failed", slog.String("operation", operation), slog.Int64("post_id", postID), slog.String("grpc_code", code.String()))
		utils.SendError(w, http.StatusInternalServerError, custom_errors.ErrExternalServiceError.Error())
	}
}
