package ui

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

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

func TestSidebarSelectionFiltersList(t *testing.T) {
	fyneApp := test.NewApp()
	s, err := store.Open(filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	chA, err := s.AddChannel("Channel A", "https://www.youtube.com/@a/videos")
	if err != nil {
		t.Fatal(err)
	}
	chB, err := s.AddChannel("Channel B", "https://www.youtube.com/@b/videos")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetChannelAvatar(chA.ID, "https://yt3.googleusercontent.com/avatarA=s88-c-k-c0x00ffffff-no-rj"); err != nil {
		t.Fatal(err)
	}
	s.UpsertVideos(chA.ID, []model.Video{
		{YouTubeID: "a", Title: "A Unwatched", PublishedAt: time.Unix(100, 0)},
		{YouTubeID: "b", Title: "A Watched", PublishedAt: time.Unix(200, 0)},
	})
	s.UpsertVideos(chB.ID, []model.Video{
		{YouTubeID: "c", Title: "B Unwatched", PublishedAt: time.Unix(300, 0)},
	})
	videos, _ := s.ListVideos(model.VideoQuery{})
	for _, v := range videos {
		if v.YouTubeID == "b" {
			s.SetWatched(v.ID, true)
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

	foundAvatar := false
	for _, it := range a.sidebarItems {
		if it.channelID == chA.ID && it.avatarURL != "" && it.avatarKey == "avatar_1" {
			foundAvatar = true
		}
	}
	if !foundAvatar {
		t.Fatalf("sidebar channel row missing avatar: %+v", a.sidebarItems)
	}

	selectItem := func(watched bool, channelID int64) {
		t.Helper()
		for i, it := range a.sidebarItems {
			if it.kind == "section" || it.watched != watched || it.channelID != channelID {
				continue
			}
			a.sidebarList.Select(widget.ListItemID(i))
			return
		}
		t.Fatalf("sidebar item not found: watched=%v channel=%d", watched, channelID)
	}

	selectItem(false, 0)
	if a.sel.channelID != nil || len(a.videos) != 2 {
		t.Fatalf("all unwatched: sel=%+v videos=%+v", a.sel, a.videos)
	}
	selectItem(false, chA.ID)
	if a.sel.channelID == nil || *a.sel.channelID != chA.ID {
		t.Fatalf("channel A selection: %+v", a.sel)
	}
	if len(a.videos) != 1 || a.videos[0].YouTubeID != "a" {
		t.Fatalf("channel A videos: %+v", a.videos)
	}
	selectItem(true, chA.ID)
	if !a.sel.watched || len(a.videos) != 1 || a.videos[0].YouTubeID != "b" {
		t.Fatalf("channel A watched: sel=%+v videos=%+v", a.sel, a.videos)
	}
	selectItem(true, 0)
	if !a.sel.watched || a.sel.channelID != nil || len(a.videos) != 1 {
		t.Fatalf("all watched: sel=%+v videos=%+v", a.sel, a.videos)
	}
}
