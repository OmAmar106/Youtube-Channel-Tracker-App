package main

import (
	"fmt"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2/app"

	"youtube-channel-tracker/internal/store"
	syncmgr "youtube-channel-tracker/internal/sync"
	"youtube-channel-tracker/internal/thumbnail"
	"youtube-channel-tracker/internal/ui"
	"youtube-channel-tracker/internal/ytsource"
)

func main() {
	fyneApp := app.NewWithID("com.github.omamar.youtube-channel-tracker")
	configBase, err := os.UserConfigDir()
	if err != nil {
		fatal(err)
	}
	cacheBase, err := os.UserCacheDir()
	if err != nil {
		fatal(err)
	}
	dataDir := filepath.Join(configBase, "youtube-channel-tracker")
	s, err := store.Open(filepath.Join(dataDir, "tracker.db"))
	if err != nil {
		fatal(err)
	}
	defer s.Close()

	ytBin, err := s.GetSetting(store.SettingYtDlpBinary, "yt-dlp")
	if err != nil {
		fatal(err)
	}
	src := &ytsource.YtDlpSource{Binary: ytBin}
	mgr := syncmgr.New(s, src)
	thumbs := thumbnail.New(filepath.Join(cacheBase, "youtube-channel-tracker", "thumbs"))

	window, err := ui.New(fyneApp, s, mgr, src, thumbs, ytBin)
	if err != nil {
		fatal(err)
	}
	window.Run()
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "youtube-channel-tracker:", err)
	os.Exit(1)
}
