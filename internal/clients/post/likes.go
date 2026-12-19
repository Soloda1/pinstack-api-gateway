package post_client

import (
	"context"
	"time"

	"pinstack-api-gateway/internal/models"

	pb "github.com/soloda1/pinstack-proto-definitions/gen/go/pinstack-proto-definitions/post/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const likeRPCTimeout = 5 * time.Second

func (c *postClient) SetPostLike(ctx context.Context, postID, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, likeRPCTimeout)
	defer cancel()
	_, err := c.client.SetPostLike(ctx, &pb.PostLikeRequest{PostId: postID, UserId: userID})
	return err
}

func (c *postClient) RemovePostLike(ctx context.Context, postID, userID int64) error {
	ctx, cancel := context.WithTimeout(ctx, likeRPCTimeout)
	defer cancel()
	_, err := c.client.RemovePostLike(ctx, &pb.PostLikeRequest{PostId: postID, UserId: userID})
	return err
}

func (c *postClient) GetPostLike(ctx context.Context, postID, userID int64) (*models.PostLikeSummary, error) {
	ctx, cancel := context.WithTimeout(ctx, likeRPCTimeout)
	defer cancel()
	result, err := c.client.GetPostLike(ctx, &pb.PostLikeRequest{PostId: postID, UserId: userID})
	if err != nil {
		return nil, err
	}
	if result == nil || result.GetLikesCount() < 0 {
		return nil, status.Error(codes.Internal, "post service returned an invalid like summary")
	}
	return &models.PostLikeSummary{LikesCount: result.GetLikesCount(), LikedByMe: result.GetLikedByMe()}, nil
}
