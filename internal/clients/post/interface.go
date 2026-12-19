package post_client

import (
	"context"
	"pinstack-api-gateway/internal/models"
)

type PostClient interface {
	CommentClient
	LikeClient
	CreatePost(ctx context.Context, post *models.CreatePostDTO) (*models.PostDetailed, error)
	GetPostByID(ctx context.Context, id int64) (*models.PostDetailed, error)
	ListPosts(ctx context.Context, filters *models.PostFilters) ([]*models.PostDetailed, int64, error)
	ListPostsByAuthors(ctx context.Context, viewerID int64, authorIDs []int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error)
	UpdatePost(ctx context.Context, id int64, post *models.UpdatePostDTO) error
	DeletePost(ctx context.Context, userID int64, id int64) error
}

type CommentClient interface {
	CreateComment(ctx context.Context, postID, authorID int64, content string) (*models.Comment, error)
	ListComments(ctx context.Context, postID int64, before *models.CommentCursor, limit int32) ([]models.Comment, *models.CommentCursor, error)
	UpdateComment(ctx context.Context, postID, commentID, authorID int64, content string) (*models.Comment, error)
	DeleteComment(ctx context.Context, postID, commentID, authorID int64) error
}

type LikeClient interface {
	SetPostLike(ctx context.Context, postID, userID int64) error
	RemovePostLike(ctx context.Context, postID, userID int64) error
	GetPostLike(ctx context.Context, postID, userID int64) (*models.PostLikeSummary, error)
}
