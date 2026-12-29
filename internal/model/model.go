package model

import "time"

type Channel struct {
	ID             int64
	Name           string
	URL            string
	CreatedAt      time.Time
	LastSyncedAt   *time.Time
	UnwatchedCount int
	WatchedCount   int
}

type Video struct {
	ID            int64
	ChannelID     int64
	YouTubeID     string
	Title         string
	PublishedAt   time.Time
	Duration      int
	ThumbnailPath string
	WatchedAt     *time.Time
	CreatedAt     time.Time
}

type VideoQuery struct {
	ChannelID *int64
	Watched   *bool
	Search    string
}
