package post_handler

import (
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pinstack-api-gateway/internal/models"

	"github.com/soloda1/pinstack-proto-definitions/custom_errors"
)

const defaultCommentLimit = 20
const maxCommentLimit = 100

func commentQuery(raw string, postID int64) (int32, *models.CommentCursor, error) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return 0, nil, err
	}
	limit := int32(defaultCommentLimit)
	if values, ok := params["limit"]; ok {
		if len(values) != 1 {
			return 0, nil, custom_errors.ErrInvalidInput
		}
		size, err := strconv.ParseInt(values[0], 10, 32)
		if err != nil || size < 1 || size > maxCommentLimit {
			return 0, nil, custom_errors.ErrInvalidInput
		}
		limit = int32(size)
	}
	if values, ok := params["cursor"]; ok {
		if len(values) != 1 {
			return 0, nil, custom_errors.ErrInvalidInput
		}
		before, err := decodeCommentCursor(values[0], postID)
		return limit, before, err
	}
	return limit, nil, nil
}

func encodeCommentCursor(cursor *models.CommentCursor) string {
	value := cursor.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" +
		strconv.FormatInt(cursor.PostID, 10) + "|" + strconv.FormatInt(cursor.CommentID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func decodeCommentCursor(value string, expectedPostID int64) (*models.CommentCursor, error) {
	if len(value) > 128 {
		return nil, custom_errors.ErrInvalidInput
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return nil, custom_errors.ErrInvalidInput
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return nil, custom_errors.ErrInvalidInput
	}
	created, dateErr := time.Parse(time.RFC3339Nano, parts[0])
	postID, postErr := strconv.ParseInt(parts[1], 10, 64)
	commentID, commentErr := strconv.ParseInt(parts[2], 10, 64)
	created = created.UTC()
	if dateErr != nil || created.IsZero() || created.Year() < 1 || created.Year() > 9999 ||
		postErr != nil || postID != expectedPostID || commentErr != nil || commentID <= 0 {
		return nil, custom_errors.ErrInvalidInput
	}
	return &models.CommentCursor{PostID: postID, CommentID: commentID, CreatedAt: created}, nil
}
