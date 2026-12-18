package post_client

import (
	"context"
	"time"

	"pinstack-api-gateway/internal/models"

	pb "github.com/soloda1/pinstack-proto-definitions/gen/go/pinstack-proto-definitions/post/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const commentRPCTimeout = 5 * time.Second

func (c *postClient) CreateComment(ctx context.Context, postID, authorID int64, content string) (*models.Comment, error) {
	ctx, cancel := context.WithTimeout(ctx, commentRPCTimeout)
	defer cancel()
	result, err := c.client.CreateComment(ctx, &pb.CreateCommentRequest{PostId: postID, AuthorId: authorID, Content: content})
	if err != nil {
		return nil, err
	}
	return commentFromProto(result, postID)
}

func (c *postClient) ListComments(ctx context.Context, postID int64, before *models.CommentCursor, limit int32) ([]models.Comment, *models.CommentCursor, error) {
	ctx, cancel := context.WithTimeout(ctx, commentRPCTimeout)
	defer cancel()
	req := &pb.ListCommentsRequest{PostId: postID, Limit: limit}
	if before != nil {
		req.Before = &pb.CommentCursor{
			PostId:    before.PostID,
			CommentId: before.CommentID,
			CreatedAt: timestamppb.New(before.CreatedAt),
		}
	}
	result, err := c.client.ListComments(ctx, req)
	if err != nil {
		return nil, nil, err
	}

	page := make([]models.Comment, 0, len(result.GetComments()))
	for _, item := range result.GetComments() {
		comment, err := commentFromProto(item, postID)
		if err != nil {
			return nil, nil, err
		}
		page = append(page, *comment)
	}
	var next *models.CommentCursor
	if cursor := result.GetNextCursor(); cursor != nil {
		if cursor.GetPostId() != postID || cursor.GetCommentId() <= 0 || cursor.GetCreatedAt().CheckValid() != nil {
			return nil, nil, status.Error(codes.Internal, "post service returned an invalid comment cursor")
		}
		next = &models.CommentCursor{
			PostID:    cursor.GetPostId(),
			CommentID: cursor.GetCommentId(),
			CreatedAt: cursor.GetCreatedAt().AsTime(),
		}
	}
	return page, next, nil
}

func (c *postClient) UpdateComment(ctx context.Context, postID, commentID, authorID int64, content string) (*models.Comment, error) {
	ctx, cancel := context.WithTimeout(ctx, commentRPCTimeout)
	defer cancel()
	result, err := c.client.UpdateComment(ctx, &pb.UpdateCommentRequest{
		PostId: postID, CommentId: commentID, AuthorId: authorID, Content: content,
	})
	if err != nil {
		return nil, err
	}
	return commentFromProto(result, postID)
}

func (c *postClient) DeleteComment(ctx context.Context, postID, commentID, authorID int64) error {
	ctx, cancel := context.WithTimeout(ctx, commentRPCTimeout)
	defer cancel()
	_, err := c.client.DeleteComment(ctx, &pb.DeleteCommentRequest{PostId: postID, CommentId: commentID, AuthorId: authorID})
	return err
}

func commentFromProto(item *pb.Comment, postID int64) (*models.Comment, error) {
	if item.GetPostId() != postID || item.GetId() <= 0 || item.GetAuthorId() <= 0 ||
		item.GetCreatedAt().CheckValid() != nil || item.GetUpdatedAt().CheckValid() != nil {
		return nil, status.Error(codes.Internal, "post service returned an invalid comment")
	}
	return &models.Comment{
		ID:        item.GetId(),
		PostID:    item.GetPostId(),
		AuthorID:  item.GetAuthorId(),
		Content:   item.GetContent(),
		CreatedAt: item.GetCreatedAt().AsTime(),
		UpdatedAt: item.GetUpdatedAt().AsTime(),
	}, nil
}
