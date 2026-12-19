package feed

import (
	"context"
	"fmt"
	"slices"
	"time"

	"pinstack-api-gateway/internal/models"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	followeePageSize   = 100
	feedRequestTimeout = 5 * time.Second
)

type FolloweeIDsLister interface {
	ListFolloweeIDs(ctx context.Context, followerID, afterID int64, limit int32) ([]int64, int64, error)
}

type PostsByAuthorsLister interface {
	ListPostsByAuthors(ctx context.Context, viewerID int64, authorIDs []int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error)
}

type Service struct {
	relations FolloweeIDsLister
	posts     PostsByAuthorsLister
}

func NewService(relations FolloweeIDsLister, posts PostsByAuthorsLister) *Service {
	return &Service{relations: relations, posts: posts}
}

func (s *Service) List(ctx context.Context, viewerID int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
	ctx, cancel := context.WithTimeout(ctx, feedRequestTimeout)
	defer cancel()

	authorIDs, err := s.followeeIDs(ctx, viewerID)
	if err != nil {
		return nil, nil, err
	}
	if len(authorIDs) == 0 {
		return []*models.PostDetailed{}, nil, nil
	}

	posts, next, err := s.posts.ListPostsByAuthors(ctx, viewerID, authorIDs, before, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("list feed posts: %w", err)
	}
	for _, item := range posts {
		if item == nil || item.Post == nil {
			return nil, nil, status.Error(codes.Internal, "post service returned an empty feed item")
		}
		if _, ok := slices.BinarySearch(authorIDs, item.Post.AuthorID); !ok {
			return nil, nil, status.Error(codes.Internal, "post service returned a post outside the feed")
		}
	}
	return posts, next, nil
}

func (s *Service) followeeIDs(ctx context.Context, viewerID int64) ([]int64, error) {
	var authorIDs []int64
	var afterID int64
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ids, nextID, err := s.relations.ListFolloweeIDs(ctx, viewerID, afterID, followeePageSize)
		if err != nil {
			return nil, fmt.Errorf("list feed followees: %w", err)
		}

		lastID := afterID
		for _, id := range ids {
			if id <= lastID {
				return nil, status.Error(codes.Internal, "relation service returned unordered followee IDs")
			}
			lastID = id
		}
		authorIDs = append(authorIDs, ids...)
		if nextID == 0 {
			return authorIDs, nil
		}
		if nextID != lastID || nextID <= afterID {
			return nil, status.Error(codes.Internal, "relation service returned an invalid followee cursor")
		}
		afterID = nextID
	}
}
