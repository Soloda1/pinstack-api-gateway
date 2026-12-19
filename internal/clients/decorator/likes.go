package decorator

import (
	"context"
	"time"

	"pinstack-api-gateway/internal/models"
)

const postLikePath = "/posts/{post_id}/likes/me"

func (c *PostClientWithMetrics) SetPostLike(ctx context.Context, postID, userID int64) (err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("SetPostLike", postLikePath, start, err) }()
	return c.client.SetPostLike(ctx, postID, userID)
}

func (c *PostClientWithMetrics) RemovePostLike(ctx context.Context, postID, userID int64) (err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("RemovePostLike", postLikePath, start, err) }()
	return c.client.RemovePostLike(ctx, postID, userID)
}

func (c *PostClientWithMetrics) GetPostLike(ctx context.Context, postID, userID int64) (summary *models.PostLikeSummary, err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("GetPostLike", postLikePath, start, err) }()
	return c.client.GetPostLike(ctx, postID, userID)
}
