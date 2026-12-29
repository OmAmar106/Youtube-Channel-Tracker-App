package ui

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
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
func (stubSource) FetchRecent(context.Context, string, func(string) bool, int, func(int)) ([]ytsource.VideoInfo, error) {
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

	a.limitEntry.SetText("15")
	if a.syncMgr.MaxVideos() != 15 {
		t.Fatalf("manager limit not updated: %d", a.syncMgr.MaxVideos())
	}
	val, err := s.GetSetting(store.SettingMaxVideosPerSync, "")
	if err != nil || val != "15" {
		t.Fatalf("limit setting not saved: %q err=%v", val, err)
	}

	a.setSyncStatus("ERROR: unable to download api page\n  Retrying...\r\n  detail")
	if got := a.syncStatus.Text; strings.ContainsAny(got, "\r\n") || !strings.Contains(got, "Retrying... detail") {
		t.Fatalf("status not flattened: %q", got)
	}
}

type iconRecordingApp struct {
	fyne.App
	icon fyne.Resource
}

func (a *iconRecordingApp) SetIcon(r fyne.Resource) {
	a.icon = r
}

func TestAppIconUsesEmbeddedLogo(t *testing.T) {
	if !bytes.HasPrefix(appIconBytes, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("embedded app icon is not a PNG")
	}
	fyneApp := &iconRecordingApp{App: test.NewApp()}
	s, err := store.Open(filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mgr := syncmgr.New(s, stubSource{})
	defer mgr.Stop()
	if _, err := New(fyneApp, s, mgr, &ytsource.YtDlpSource{}, thumbnail.New(t.TempDir()), "yt-dlp"); err != nil {
		t.Fatal(err)
	}
	if fyneApp.icon == nil || !bytes.Equal(fyneApp.icon.Content(), appIconBytes) {
		t.Fatalf("app icon not set to embedded logo: %v", fyneApp.icon)
	}
}
