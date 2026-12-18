package models

import "time"

// PostCursor is the exclusive boundary of the next chronological page.
type PostCursor struct {
	CreatedAt time.Time
	PostID    int64
}
