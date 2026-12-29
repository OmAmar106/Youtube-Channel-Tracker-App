package sync

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"youtube-channel-tracker/internal/model"
	"youtube-channel-tracker/internal/store"
	"youtube-channel-tracker/internal/ytsource"
)

type fakeSource struct {
	videos []ytsource.VideoInfo
	err    error
}

func (f *fakeSource) ResolveChannel(context.Context, string) (ytsource.ChannelInfo, error) {
	return ytsource.ChannelInfo{Name: "Fake", URL: "https://www.youtube.com/@fake/videos"}, nil
}

func (f *fakeSource) FetchChannel(_ context.Context, _ string, onItem func(int)) ([]ytsource.VideoInfo, error) {
	for i := range f.videos {
		if onItem != nil {
			onItem(i + 1)
		}
	}
	return f.videos, f.err
}

func TestManagerSync(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ch, err := s.AddChannel("Fake", "https://www.youtube.com/@fake/videos")
	if err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{videos: []ytsource.VideoInfo{
		{YouTubeID: "a", Title: "A", PublishedAt: time.Unix(100, 0)},
		{YouTubeID: "b", Title: "B", PublishedAt: time.Unix(200, 0)},
	}}
	m := New(s, src)
	defer m.Stop()

	events := make(chan Event, 16)
	m.Subscribe(func(e Event) { events <- e })
	if !m.Sync(ch.ID) {
		t.Fatal("expected sync to start")
	}
	if m.Sync(ch.ID) {
		t.Fatal("duplicate sync should be ignored")
	}
	waitDone(t, events)

	videos, err := s.ListVideos(model.VideoQuery{})
	if err != nil || len(videos) != 2 {
		t.Fatalf("videos after sync: %d err=%v", len(videos), err)
	}
	got, err := s.GetChannel(ch.ID)
	if err != nil || got.LastSyncedAt == nil {
		t.Fatalf("last_synced_at missing: %+v err=%v", got, err)
	}

	for _, v := range videos {
		if v.YouTubeID == "a" {
			if err := s.SetWatched(v.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	src.videos[0].Title = "A Updated"
	if !m.Sync(ch.ID) {
		t.Fatal("expected second sync to start")
	}
	waitDone(t, events)
	videos, err = s.ListVideos(model.VideoQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range videos {
		if v.YouTubeID == "a" {
			if v.Title != "A Updated" || v.WatchedAt == nil {
				t.Fatalf("sync did not preserve state or update title: %+v", v)
			}
		}
	}

	src.err = errors.New("boom")
	m.Sync(ch.ID)
	e := waitDone(t, events)
	if e.Phase != PhaseError || e.Err == nil {
		t.Fatalf("expected error event, got %+v", e)
	}
}

func waitDone(t *testing.T, events <-chan Event) Event {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case e := <-events:
			if e.Phase == PhaseDone || e.Phase == PhaseError {
				return e
			}
		case <-deadline:
			t.Fatal("timed out waiting for sync completion")
		}
	}
}
