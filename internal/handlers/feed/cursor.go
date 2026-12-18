package feed_handler

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"pinstack-api-gateway/internal/models"
)

var errInvalidCursor = errors.New("invalid feed cursor")

func encodeCursor(cursor *models.PostCursor) string {
	value := cursor.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(cursor.PostID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func decodeCursor(value string) (*models.PostCursor, error) {
	if len(value) > 128 {
		return nil, errInvalidCursor
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return nil, errInvalidCursor
	}
	timestamp, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return nil, errInvalidCursor
	}
	created, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		return nil, errInvalidCursor
	}
	created = created.UTC()
	postID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || postID <= 0 || created.Year() < 1 || created.Year() > 9999 {
		return nil, errInvalidCursor
	}
	return &models.PostCursor{CreatedAt: created, PostID: postID}, nil
}
