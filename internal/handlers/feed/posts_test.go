package feed_handler

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"pinstack-api-gateway/internal/models"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type relationStub func(context.Context, int64, int64, int32) ([]int64, int64, error)

func (s relationStub) ListFolloweeIDs(ctx context.Context, viewerID, afterID int64, limit int32) ([]int64, int64, error) {
	return s(ctx, viewerID, afterID, limit)
}

type postStub func(context.Context, []int64, *models.PostCursor, int32) ([]*models.PostDetailed, *models.PostCursor, error)

func (s postStub) ListPostsByAuthors(ctx context.Context, _ int64, authorIDs []int64, before *models.PostCursor, limit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
	return s(ctx, authorIDs, before, limit)
}

func TestFeedHandlerLoadsAllFolloweesInOnePostRequest(t *testing.T) {
	const viewerID = int64(7)
	const limit = int32(20)
	cursor := &models.PostCursor{PostID: 45}
	var afterIDs []int64
	relations := relationStub(func(_ context.Context, viewer, afterID int64, pageSize int32) ([]int64, int64, error) {
		if viewer != viewerID || pageSize != 100 {
			t.Fatalf("viewer = %d, page size = %d", viewer, pageSize)
		}
		afterIDs = append(afterIDs, afterID)
		switch afterID {
		case 0:
			return []int64{12, 21}, 21, nil
		case 21:
			return []int64{24}, 0, nil
		default:
			t.Fatalf("unexpected continuation: %d", afterID)
			return nil, 0, nil
		}
	})
	calls := 0
	post := &models.PostDetailed{Post: &models.Post{ID: 42, AuthorID: 24}}
	posts := postStub(func(_ context.Context, authors []int64, gotCursor *models.PostCursor, gotLimit int32) ([]*models.PostDetailed, *models.PostCursor, error) {
		calls++
		if !reflect.DeepEqual(authors, []int64{12, 21, 24}) || gotCursor != cursor || gotLimit != limit {
			t.Fatalf("posts request = %v, %v, %d", authors, gotCursor, gotLimit)
		}
		return []*models.PostDetailed{post}, nil, nil
	})

	got, next, err := NewFeedHandler(nil, posts, relations).listPosts(t.Context(), viewerID, cursor, limit)

	if err != nil || len(got) != 1 || got[0] != post || next != nil || calls != 1 || !reflect.DeepEqual(afterIDs, []int64{0, 21}) {
		t.Fatalf("posts = %v, next = %v, err = %v, post calls = %d, relation cursors = %v", got, next, err, calls, afterIDs)
	}
}

func TestFeedHandlerDoesNotRequestPostsWithEmptyOrIncompleteFollowees(t *testing.T) {
	for _, test := range []struct {
		name string
		list relationStub
		code codes.Code
	}{
		{"no followees", func(context.Context, int64, int64, int32) ([]int64, int64, error) {
			return nil, 0, nil
		}, codes.OK},
		{"second page unavailable", func(_ context.Context, _, afterID int64, _ int32) ([]int64, int64, error) {
			if afterID == 0 {
				return []int64{12}, 12, nil
			}
			return nil, 0, status.Error(codes.Unavailable, "unavailable")
		}, codes.Unavailable},
		{"cursor cannot advance", func(context.Context, int64, int64, int32) ([]int64, int64, error) {
			return nil, 12, nil
		}, codes.Internal},
		{"unsorted IDs", func(context.Context, int64, int64, int32) ([]int64, int64, error) {
			return []int64{21, 12}, 0, nil
		}, codes.Internal},
	} {
		t.Run(test.name, func(t *testing.T) {
			posts := postStub(func(context.Context, []int64, *models.PostCursor, int32) ([]*models.PostDetailed, *models.PostCursor, error) {
				t.Fatal("unexpected posts request")
				return nil, nil, nil
			})
			got, next, err := NewFeedHandler(nil, posts, test.list).listPosts(t.Context(), 7, nil, 20)
			if len(got) != 0 || next != nil || status.Code(err) != test.code {
				t.Fatalf("posts = %v, cursor = %v, err = %v", got, next, err)
			}
		})
	}
}

func TestFeedHandlerReturnsNoPartialPostsOnErrorOrAuthorMismatch(t *testing.T) {
	relations := relationStub(func(context.Context, int64, int64, int32) ([]int64, int64, error) {
		return []int64{12}, 0, nil
	})
	for _, test := range []struct {
		name string
		post *models.Post
		err  error
		code codes.Code
	}{
		{"post service error", &models.Post{ID: 2, AuthorID: 12}, status.Error(codes.Unavailable, "unavailable"), codes.Unavailable},
		{"unexpected author", &models.Post{ID: 2, AuthorID: 7}, nil, codes.Internal},
		{"missing post", nil, nil, codes.Internal},
	} {
		t.Run(test.name, func(t *testing.T) {
			posts := postStub(func(context.Context, []int64, *models.PostCursor, int32) ([]*models.PostDetailed, *models.PostCursor, error) {
				return []*models.PostDetailed{{Post: test.post}}, &models.PostCursor{PostID: 2}, test.err
			})
			got, next, err := NewFeedHandler(nil, posts, relations).listPosts(t.Context(), 7, nil, 20)
			if got != nil || next != nil || status.Code(err) != test.code {
				t.Fatalf("posts = %v, cursor = %v, err = %v", got, next, err)
			}
		})
	}
}

func TestFeedHandlerStopsBeforeCallingDependenciesWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := NewFeedHandler(nil, nil, nil).listPosts(ctx, 7, nil, 20)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestFeedHandlerUsesOneDeadlineForDependencies(t *testing.T) {
	for _, shortParent := range []bool{false, true} {
		ctx := t.Context()
		started := time.Now()
		limit := started.Add(feedRequestTimeout)
		if shortParent {
			limit = started.Add(time.Second)
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, limit)
			defer cancel()
		}
		var followeesDeadline time.Time
		relations := relationStub(func(ctx context.Context, _, _ int64, _ int32) ([]int64, int64, error) {
			var ok bool
			followeesDeadline, ok = ctx.Deadline()
			if !ok || (shortParent && !followeesDeadline.Equal(limit)) || (!shortParent &&
				(followeesDeadline.Before(limit) || followeesDeadline.After(time.Now().Add(feedRequestTimeout)))) {
				t.Fatalf("unexpected dependency deadline: %v", followeesDeadline)
			}
			return []int64{12}, 0, nil
		})
		posts := postStub(func(ctx context.Context, _ []int64, _ *models.PostCursor, _ int32) ([]*models.PostDetailed, *models.PostCursor, error) {
			if got, ok := ctx.Deadline(); !ok || !got.Equal(followeesDeadline) {
				t.Fatalf("post deadline = %v, want %v", got, followeesDeadline)
			}
			return nil, nil, nil
		})
		if _, _, err := NewFeedHandler(nil, posts, relations).listPosts(ctx, 7, nil, 20); err != nil {
			t.Fatal(err)
		}
	}
}
