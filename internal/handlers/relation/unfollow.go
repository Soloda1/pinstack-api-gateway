package relation_handler

import (
	"encoding/json"
	"errors"
	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
	"log/slog"
	"net/http"
	"pinstack-api-gateway/internal/middlewares"
	"pinstack-api-gateway/internal/utils"

	"github.com/go-playground/validator/v10"
)

type UnfollowRequest struct {
	FolloweeID int64 `json:"followee_id" validate:"required,gt=0"`
}

type UnfollowResponse struct {
	Message string `json:"message"`
}

// Unfollow godoc
// @Summary Unfollow user
// @Description Unfollow another user
// @Tags relation
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body UnfollowRequest true "Unfollow request"
// @Success 200 {object} utils.Response{data=UnfollowResponse} "Unfollowed successfully"
// @Failure 400 {object} utils.ErrorResponse "Bad request"
// @Failure 401 {object} utils.ErrorResponse "Unauthorized"
// @Failure 404 {object} utils.ErrorResponse "User not found or relation not found"
// @Failure 500 {object} utils.ErrorResponse "Internal server error"
// @Failure 503 {object} utils.ErrorResponse "Required service unavailable"
// @Router /relation/unfollow [post]
func (h *RelationHandler) Unfollow(w http.ResponseWriter, r *http.Request) {
	var req UnfollowRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.log.Debug("Failed to decode unfollow request", slog.String("error", err.Error()))
		utils.SendError(w, http.StatusBadRequest, custom_errors.ErrInvalidInput.Error())
		return
	}

	validate := validator.New()
	if err := validate.StructPartial(req, "FolloweeID"); err != nil {
		h.log.Debug("Failed to validate unfollow request", slog.String("error", err.Error()))
		utils.SendError(w, http.StatusBadRequest, custom_errors.ErrValidationFailed.Error())
		return
	}

	claims, err := middlewares.GetClaimsFromContext(r.Context())
	if err != nil {
		h.log.Debug("No user claims in context", slog.String("error", err.Error()))
		utils.SendError(w, http.StatusUnauthorized, custom_errors.ErrUnauthenticated.Error())
		return
	}

	err = h.relationClient.Unfollow(r.Context(), claims.UserID, req.FolloweeID)
	if err != nil {
		h.log.Error("unfollow failed", slog.String("error", err.Error()))

		switch {
		case errors.Is(err, custom_errors.ErrValidationFailed):
			utils.SendError(w, http.StatusBadRequest, custom_errors.ErrValidationFailed.Error())
			return
		case errors.Is(err, custom_errors.ErrSelfUnfollow):
			utils.SendError(w, http.StatusBadRequest, custom_errors.ErrSelfUnfollow.Error())
			return
		case errors.Is(err, custom_errors.ErrFollowRelationNotFound):
			utils.SendError(w, http.StatusNotFound, custom_errors.ErrFollowRelationNotFound.Error())
			return
		case errors.Is(err, custom_errors.ErrUserNotFound):
			utils.SendError(w, http.StatusNotFound, custom_errors.ErrUserNotFound.Error())
			return
		default:
			utils.SendError(w, http.StatusInternalServerError, custom_errors.ErrExternalServiceError.Error())
			return
		}
	}

	response := UnfollowResponse{
		Message: "Unfollowed successfully",
	}
	utils.Send(w, http.StatusOK, response)
}
