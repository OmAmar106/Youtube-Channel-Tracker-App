package ui

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"youtube-channel-tracker/internal/model"
	"youtube-channel-tracker/internal/store"
	syncmgr "youtube-channel-tracker/internal/sync"
	"youtube-channel-tracker/internal/thumbnail"
	"youtube-channel-tracker/internal/ytsource"
)

type stubSource struct{}

func (stubSource) ResolveChannel(context.Context, string) (ytsource.ChannelInfo, error) {
	return ytsource.ChannelInfo{}, nil
}
func (stubSource) FetchChannel(context.Context, string, func(int)) ([]ytsource.VideoInfo, error) {
	return nil, nil
}

func TestSelectionAndFilters(t *testing.T) {
	fyneApp := test.NewApp()
	s, err := store.Open(filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ch, err := s.AddChannel("Channel A", "https://www.youtube.com/@a/videos")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertVideos(ch.ID, []model.Video{
		{YouTubeID: "a", Title: "Unwatched", PublishedAt: time.Unix(100, 0)},
		{YouTubeID: "b", Title: "Watched", PublishedAt: time.Unix(200, 0)},
	}); err != nil {
		t.Fatal(err)
	}
	videos, _ := s.ListVideos(model.VideoQuery{})
	for _, v := range videos {
		if v.YouTubeID == "b" {
			if err := s.SetWatched(v.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}

	mgr := syncmgr.New(s, stubSource{})
	defer mgr.Stop()
	a := &App{
		fyneApp: fyneApp,
		window:  fyneApp.NewWindow("test"),
		store:   s,
		syncMgr: mgr,
		thumbs:  thumbnail.New(t.TempDir()),
	}
	a.buildUI()
	a.refresh()
	if got := a.childUIDs(""); len(got) != 2 {
		t.Fatalf("root children: %v", got)
	}
	if got := a.childUIDs(rootWatched); len(got) != 2 {
		t.Fatalf("watched children: %v", got)
	}

	a.sel = selection{}
	a.refresh()
	if len(a.videos) != 1 || a.videos[0].YouTubeID != "a" {
		t.Fatalf("all unwatched: %+v", a.videos)
	}
	uid := channelUID(true, ch.ID)
	a.sel = parseUID(uid)
	if !a.sel.watched || a.sel.channelID == nil || *a.sel.channelID != ch.ID {
		t.Fatalf("parsed selection: %+v", a.sel)
	}
	a.refresh()
	if len(a.videos) != 1 || a.videos[0].YouTubeID != "b" {
		t.Fatalf("channel watched: %+v", a.videos)
	}
	a.sel = parseUID(uidAllWatched)
	a.refresh()
	if len(a.videos) != 1 || a.videos[0].YouTubeID != "b" {
		t.Fatalf("all watched: %+v", a.videos)
	}
}
