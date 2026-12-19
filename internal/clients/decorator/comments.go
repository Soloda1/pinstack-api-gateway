package decorator

import (
	"context"
	"time"

	"pinstack-api-gateway/internal/models"
)

const commentsPath = "/posts/{post_id}/comments"
const commentPath = commentsPath + "/{comment_id}"

func (c *PostClientWithMetrics) CreateComment(ctx context.Context, postID, authorID int64, content string) (result *models.Comment, err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("CreateComment", commentsPath, start, err) }()
	return c.client.CreateComment(ctx, postID, authorID, content)
}

func (c *PostClientWithMetrics) ListComments(ctx context.Context, postID int64, before *models.CommentCursor, limit int32) (page []models.Comment, next *models.CommentCursor, err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("ListComments", commentsPath, start, err) }()
	return c.client.ListComments(ctx, postID, before, limit)
}

func (c *PostClientWithMetrics) UpdateComment(ctx context.Context, postID, commentID, authorID int64, content string) (result *models.Comment, err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("UpdateComment", commentPath, start, err) }()
	return c.client.UpdateComment(ctx, postID, commentID, authorID, content)
}

func (c *PostClientWithMetrics) DeleteComment(ctx context.Context, postID, commentID, authorID int64) (err error) {
	start := time.Now()
	defer func() { c.recordPostRequest("DeleteComment", commentPath, start, err) }()
	return c.client.DeleteComment(ctx, postID, commentID, authorID)
}
