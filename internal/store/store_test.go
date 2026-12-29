package store

import (
	"path/filepath"
	"testing"
	"time"

	"youtube-channel-tracker/internal/model"
)

func TestStoreVideosWatchedAndSync(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ch, err := s.AddChannel("Test Channel", "https://www.youtube.com/@test/videos")
	if err != nil {
		t.Fatal(err)
	}
	if ch.Name != "Test Channel" || ch.LastSyncedAt != nil {
		t.Fatalf("unexpected channel: %+v", ch)
	}
	if _, err := s.AddChannel("Test Channel", "https://www.youtube.com/@test/videos"); err == nil {
		t.Fatal("expected duplicate channel error")
	}

	videos := []model.Video{
		{YouTubeID: "bbb", Title: "Second Video", PublishedAt: time.Unix(2000, 0), Duration: 60},
		{YouTubeID: "aaa", Title: "First Video", PublishedAt: time.Unix(1000, 0), Duration: 120},
	}
	n, err := s.UpsertVideos(ch.ID, videos)
	if err != nil || n != 2 {
		t.Fatalf("upsert: n=%d err=%v", n, err)
	}

	all, err := s.ListVideos(model.VideoQuery{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list all: %d videos err=%v", len(all), err)
	}
	if all[0].YouTubeID != "bbb" {
		t.Fatalf("expected newest first, got %q", all[0].YouTubeID)
	}
	if err := s.SetWatched(all[0].ID, true); err != nil {
		t.Fatal(err)
	}

	w := true
	watched, err := s.ListVideos(model.VideoQuery{Watched: &w})
	if err != nil || len(watched) != 1 || watched[0].YouTubeID != "bbb" || watched[0].WatchedAt == nil {
		t.Fatalf("watched list: %+v err=%v", watched, err)
	}
	f := false
	unwatched, err := s.ListVideos(model.VideoQuery{Watched: &f, ChannelID: &ch.ID, Search: "first"})
	if err != nil || len(unwatched) != 1 || unwatched[0].YouTubeID != "aaa" {
		t.Fatalf("unwatched search: %+v err=%v", unwatched, err)
	}

	ch, err = s.GetChannel(ch.ID)
	if err != nil || ch.UnwatchedCount != 1 || ch.WatchedCount != 1 {
		t.Fatalf("counts: %+v err=%v", ch, err)
	}

	videos[1].Title = "First Video Updated"
	if _, err := s.UpsertVideos(ch.ID, videos); err != nil {
		t.Fatal(err)
	}
	all, err = s.ListVideos(model.VideoQuery{})
	if err != nil || len(all) != 2 {
		t.Fatalf("re-upsert changed count: %d err=%v", len(all), err)
	}
	for _, v := range all {
		if v.YouTubeID == "bbb" && v.WatchedAt == nil {
			t.Fatal("re-upsert cleared watched_at")
		}
		if v.YouTubeID == "aaa" && v.Title != "First Video Updated" {
			t.Fatalf("title not updated: %q", v.Title)
		}
	}

	now := time.Now()
	if err := s.SetLastSynced(ch.ID, now); err != nil {
		t.Fatal(err)
	}
	ch, err = s.GetChannel(ch.ID)
	if err != nil || ch.LastSyncedAt == nil || ch.LastSyncedAt.Unix() != now.Unix() {
		t.Fatalf("last synced: %+v err=%v", ch, err)
	}

	if err := s.SetSetting(SettingMarkWatchedOnOpen, "true"); err != nil {
		t.Fatal(err)
	}
	val, err := s.GetSetting(SettingMarkWatchedOnOpen, "false")
	if err != nil || val != "true" {
		t.Fatalf("setting: %q err=%v", val, err)
	}

	if _, err := s.UpsertVideos(ch.ID, []model.Video{
		{YouTubeID: "ccc", Title: "Undated"},
	}); err != nil {
		t.Fatal(err)
	}
	undated, err := s.ListVideos(model.VideoQuery{Search: "Undated"})
	if err != nil || len(undated) != 1 || !undated[0].PublishedAt.IsZero() {
		t.Fatalf("undated video: %+v err=%v", undated, err)
	}

	if err := s.DeleteChannel(ch.ID); err != nil {
		t.Fatal(err)
	}
	all, err = s.ListVideos(model.VideoQuery{})
	if err != nil || len(all) != 0 {
		t.Fatalf("cascade delete failed: %d err=%v", len(all), err)
	}
}

func TestReverseChronologicalOrder(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "order.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ch, err := s.AddChannel("Order Channel", "https://www.youtube.com/@order/videos")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertVideos(ch.ID, []model.Video{
		{YouTubeID: "newest"},
		{YouTubeID: "middle"},
		{YouTubeID: "oldest"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListVideos(model.VideoQuery{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"newest", "middle", "oldest"}
	if len(got) != len(want) {
		t.Fatalf("got %d videos", len(got))
	}
	for i, id := range want {
		if got[i].YouTubeID != id || got[i].Position != i+1 {
			t.Fatalf("position %d: got %q (%d), want %q (%d)", i, got[i].YouTubeID, got[i].Position, id, i+1)
		}
	}
}
