package ui

import (
	"context"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"youtube-channel-tracker/internal/store"
	syncmgr "youtube-channel-tracker/internal/sync"
	"youtube-channel-tracker/internal/thumbnail"
	"youtube-channel-tracker/internal/ytsource"
)

type layoutSource struct{}

func (layoutSource) ResolveChannel(context.Context, string) (ytsource.ChannelInfo, error) {
	return ytsource.ChannelInfo{}, nil
}
func (layoutSource) FetchChannel(context.Context, string, func(int)) ([]ytsource.VideoInfo, error) {
	return nil, nil
}

func TestToolbarButtonsFit(t *testing.T) {
	fyneApp := test.NewApp()
	s, err := store.Open(filepath.Join(t.TempDir(), "layout.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mgr := syncmgr.New(s, layoutSource{})
	defer mgr.Stop()
	a := &App{
		fyneApp: fyneApp,
		window:  fyneApp.NewWindow("layout"),
		store:   s,
		syncMgr: mgr,
		thumbs:  thumbnail.New(t.TempDir()),
	}
	a.buildUI()
	a.sidebar.OpenAllBranches()

	min := a.window.Content().MinSize()
	top := a.window.Content().(*fyne.Container).Objects[1].(*fyne.Container)
	for _, width := range []float32{min.Width, 1100} {
		size := fyne.NewSize(width, 720)
		a.window.Resize(size)
		a.window.Content().Resize(size)
		bar := top.Objects[0].(*fyne.Container)
		for _, obj := range bar.Objects {
			btn := obj.(*widget.Button)
			if btn.Size().Width < btn.MinSize().Width {
				t.Fatalf("at width %.0f: %q button too narrow: %v < %v", width, btn.Text, btn.Size(), btn.MinSize())
			}
			if btn.Position().X+btn.Size().Width > width {
				t.Fatalf("at width %.0f: %q button clipped at %.1f", width, btn.Text, btn.Position().X+btn.Size().Width)
			}
		}
	}

	progress := top.Objects[2].(*widget.ProgressBarInfinite)
	if progress.Visible() || progress.Running() {
		t.Fatal("progress bar should be hidden when idle")
	}

	sidebarBox := a.window.Content().(*fyne.Container).Objects[2]
	if sidebarBox.Size().Width < 280 {
		t.Fatalf("sidebar too narrow: %v", sidebarBox.Size())
	}
	if a.sidebar.Size().Width < 200 {
		t.Fatalf("tree too narrow: %v", a.sidebar.Size())
	}

	entry := widget.NewEntry()
	addForm := dialog.NewForm("Add Channel", "Add", "Cancel",
		[]*widget.FormItem{widget.NewFormItem("Channel URL", entry)}, func(bool) {}, a.window)
	if addForm.MinSize().Width > 500 || addForm.MinSize().Height > 180 {
		t.Fatalf("add form unexpectedly large: %v", addForm.MinSize())
	}
	settingsForm := dialog.NewForm("Settings", "Save", "Cancel",
		[]*widget.FormItem{
			widget.NewFormItem("Tracking", widget.NewCheck("Mark as watched when opening", nil)),
			widget.NewFormItem("yt-dlp executable", widget.NewEntry()),
		}, func(bool) {}, a.window)
	if settingsForm.MinSize().Width > 540 || settingsForm.MinSize().Height > 220 {
		t.Fatalf("settings form unexpectedly large: %v", settingsForm.MinSize())
	}
}
