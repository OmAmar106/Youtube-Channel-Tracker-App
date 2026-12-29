package ui

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"youtube-channel-tracker/internal/model"
	"youtube-channel-tracker/internal/store"
	syncmgr "youtube-channel-tracker/internal/sync"
	"youtube-channel-tracker/internal/thumbnail"
	"youtube-channel-tracker/internal/ytsource"
)

const (
	rootChannels    widget.TreeNodeID = "root/channels"
	rootWatched     widget.TreeNodeID = "root/watched"
	uidAllUnwatched widget.TreeNodeID = "unwatched/all"
	uidAllWatched   widget.TreeNodeID = "watched/all"
)

type selection struct {
	watched   bool
	channelID *int64
}

type App struct {
	fyneApp  fyne.App
	window   fyne.Window
	store    *store.Store
	syncMgr  *syncmgr.Manager
	source   *ytsource.YtDlpSource
	thumbs   *thumbnail.Cache
	ytBinary string

	sel        selection
	channels   []model.Channel
	videos     []model.Video
	markOnOpen bool

	sidebar    *widget.Tree
	videoList  *widget.List
	search     *widget.Entry
	status     *widget.Label
	syncStatus *widget.Label
	lastSync   *widget.Label
	progress   *widget.ProgressBarInfinite
	syncBtn    *widget.Button
	syncAllBtn *widget.Button
	deleteBtn  *widget.Button
}

func New(fyneApp fyne.App, s *store.Store, mgr *syncmgr.Manager, src *ytsource.YtDlpSource, thumbs *thumbnail.Cache, ytBinary string) (*App, error) {
	a := &App{
		fyneApp:  fyneApp,
		window:   fyneApp.NewWindow("YouTube Channel Tracker"),
		store:    s,
		syncMgr:  mgr,
		source:   src,
		thumbs:   thumbs,
		ytBinary: ytBinary,
	}
	v, err := s.GetSetting(store.SettingMarkWatchedOnOpen, "false")
	if err != nil {
		return nil, err
	}
	a.markOnOpen = v == "true"
	a.window.Resize(fyne.NewSize(1100, 720))
	a.buildUI()
	a.setupShortcuts()
	a.subscribeSync()
	a.sidebar.OpenAllBranches()
	a.sidebar.Select(uidAllUnwatched)
	a.refresh()
	return a, nil
}

func (a *App) Run() {
	a.window.ShowAndRun()
	a.syncMgr.Stop()
}

func (a *App) buildUI() {
	a.sidebar = widget.NewTree(a.childUIDs, a.isBranch,
		func(bool) fyne.CanvasObject {
			lbl := widget.NewLabel("")
			lbl.Truncation = fyne.TextTruncateEllipsis
			lbl.Wrapping = fyne.TextWrapOff
			return lbl
		},
		a.updateTreeNode)
	a.sidebar.OnSelected = func(uid widget.TreeNodeID) {
		if a.isBranch(uid) {
			a.sidebar.ToggleBranch(uid)
			return
		}
		a.sel = parseUID(uid)
		a.refresh()
	}

	a.search = widget.NewEntry()
	a.search.SetPlaceHolder("Search titles...")
	a.search.OnChanged = func(string) { a.refresh() }

	a.status = widget.NewLabel("")
	a.status.Truncation = fyne.TextTruncateEllipsis
	a.syncStatus = widget.NewLabel("")
	a.syncStatus.Truncation = fyne.TextTruncateEllipsis
	a.lastSync = widget.NewLabel("")
	a.lastSync.Truncation = fyne.TextTruncateEllipsis
	a.progress = widget.NewProgressBarInfinite()
	a.progress.Hide()

	addBtn := widget.NewButtonWithIcon("Add Channel", theme.ContentAddIcon(), a.showAddChannel)
	a.syncBtn = widget.NewButtonWithIcon("Sync", theme.ViewRefreshIcon(), a.syncSelected)
	a.syncAllBtn = widget.NewButtonWithIcon("Sync All", theme.ViewRefreshIcon(), a.syncAll)
	settingsBtn := widget.NewButtonWithIcon("Settings", theme.SettingsIcon(), a.showSettings)
	a.deleteBtn = widget.NewButtonWithIcon("Remove Channel", theme.DeleteIcon(), a.confirmDeleteChannel)
	a.deleteBtn.Importance = widget.DangerImportance

	buttonBar := container.NewGridWithColumns(5, addBtn, a.syncBtn, a.syncAllBtn, a.deleteBtn, settingsBtn)
	searchBox := container.NewGridWrap(fyne.NewSize(220, a.search.MinSize().Height), a.search)
	infoBar := container.NewBorder(nil, nil, a.status, searchBox, a.syncStatus)
	infoRow := container.NewBorder(nil, nil, nil, a.lastSync, infoBar)

	a.videoList = widget.NewList(
		func() int { return len(a.videos) },
		func() fyne.CanvasObject {
			return newVideoRow(a.thumbs, a.openVideo, a.setWatched)
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= len(a.videos) {
				return
			}
			v := a.videos[id]
			row := obj.(*videoRow)
			row.SetVideo(v, a.channelName(v.ChannelID))
		},
	)

	sidebarScroll := container.NewBorder(widget.NewLabel("Library"), nil, nil, nil, a.sidebar)
	content := container.NewBorder(
		container.NewVBox(buttonBar, infoRow, a.progress),
		nil, &minWidthBox{CanvasObject: sidebarScroll, width: 280}, nil,
		a.videoList,
	)
	a.window.SetContent(content)
}

type minWidthBox struct {
	fyne.CanvasObject
	width float32
}

func (b *minWidthBox) MinSize() fyne.Size {
	s := b.CanvasObject.MinSize()
	s.Width = fyne.Max(s.Width, b.width)
	return s
}

func (a *App) setupShortcuts() {
	c := a.window.Canvas()
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) { a.showAddChannel() })
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierControl},
		func(fyne.Shortcut) { a.syncSelected() })
}

func (a *App) subscribeSync() {
	a.syncMgr.Subscribe(func(e syncmgr.Event) {
		fyne.Do(func() {
			switch e.Phase {
			case syncmgr.PhaseStarted:
				a.progress.Show()
				a.progress.Start()
				a.syncStatus.SetText("Syncing " + e.ChannelName + "...")
			case syncmgr.PhaseProgress:
				a.syncStatus.SetText(fmt.Sprintf("Syncing %s... (%d videos)", e.ChannelName, e.Count))
			case syncmgr.PhaseDone:
				a.syncStatus.SetText(fmt.Sprintf("Synced %s: %d videos", e.ChannelName, e.Count))
			case syncmgr.PhaseError:
				a.syncStatus.SetText("Sync failed (" + e.ChannelName + "): " + e.Err.Error())
			}
			if e.Phase == syncmgr.PhaseDone || e.Phase == syncmgr.PhaseError {
				if a.syncMgr.ActiveCount() == 0 {
					a.progress.Stop()
					a.progress.Hide()
				}
				a.refresh()
			}
			a.updateButtons()
		})
	})
}

func (a *App) isBranch(uid widget.TreeNodeID) bool {
	return uid == "" || uid == rootChannels || uid == rootWatched
}

func (a *App) childUIDs(uid widget.TreeNodeID) []widget.TreeNodeID {
	switch uid {
	case "":
		return []widget.TreeNodeID{rootChannels, rootWatched}
	case rootChannels:
		out := []widget.TreeNodeID{uidAllUnwatched}
		for _, ch := range a.channels {
			out = append(out, channelUID(false, ch.ID))
		}
		return out
	case rootWatched:
		out := []widget.TreeNodeID{uidAllWatched}
		for _, ch := range a.channels {
			if ch.WatchedCount > 0 {
				out = append(out, channelUID(true, ch.ID))
			}
		}
		return out
	default:
		return nil
	}
}

func (a *App) updateTreeNode(uid widget.TreeNodeID, _ bool, obj fyne.CanvasObject) {
	lbl := obj.(*widget.Label)
	switch uid {
	case rootChannels:
		lbl.SetText(fmt.Sprintf("Channels (%d)", len(a.channels)))
	case rootWatched:
		total := 0
		for _, ch := range a.channels {
			total += ch.WatchedCount
		}
		lbl.SetText(fmt.Sprintf("Watched (%d)", total))
	case uidAllUnwatched:
		total := 0
		for _, ch := range a.channels {
			total += ch.UnwatchedCount
		}
		lbl.SetText(fmt.Sprintf("All Channels (%d)", total))
	case uidAllWatched:
		total := 0
		for _, ch := range a.channels {
			total += ch.WatchedCount
		}
		lbl.SetText(fmt.Sprintf("All Watched (%d)", total))
	default:
		sel := parseUID(uid)
		if sel.channelID == nil {
			lbl.SetText("")
			return
		}
		for _, ch := range a.channels {
			if ch.ID == *sel.channelID {
				count := ch.UnwatchedCount
				if sel.watched {
					count = ch.WatchedCount
				}
				lbl.SetText(fmt.Sprintf("%s (%d)", ch.Name, count))
				return
			}
		}
		lbl.SetText("")
	}
}

func channelUID(watched bool, id int64) widget.TreeNodeID {
	prefix := "unwatched"
	if watched {
		prefix = "watched"
	}
	return widget.TreeNodeID(prefix + "/ch/" + strconv.FormatInt(id, 10))
}

func parseUID(uid widget.TreeNodeID) selection {
	if uid == uidAllWatched || strings.HasPrefix(string(uid), "watched/") {
		s := selection{watched: true}
		if id, ok := parseChannelUID(uid, "watched/ch/"); ok {
			s.channelID = &id
		}
		return s
	}
	s := selection{}
	if id, ok := parseChannelUID(uid, "unwatched/ch/"); ok {
		s.channelID = &id
	}
	return s
}

func parseChannelUID(uid widget.TreeNodeID, prefix string) (int64, bool) {
	text := string(uid)
	if !strings.HasPrefix(text, prefix) {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(text, prefix), 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

func (a *App) refresh() {
	channels, err := a.store.ListChannels()
	if err != nil {
		a.syncStatus.SetText("Database error: " + err.Error())
		return
	}
	a.channels = channels
	watched := a.sel.watched
	q := model.VideoQuery{
		Watched:   &watched,
		ChannelID: a.sel.channelID,
		Search:    strings.TrimSpace(a.search.Text),
	}
	videos, err := a.store.ListVideos(q)
	if err != nil {
		a.syncStatus.SetText("Database error: " + err.Error())
		return
	}
	a.videos = videos

	kind := "unwatched"
	if a.sel.watched {
		kind = "watched"
	}
	scope := "All Channels"
	if a.sel.channelID != nil {
		scope = a.channelName(*a.sel.channelID)
	}
	a.status.SetText(fmt.Sprintf("%s — %d %s videos", scope, len(videos), kind))
	if a.sel.channelID != nil {
		for _, ch := range a.channels {
			if ch.ID == *a.sel.channelID {
				if ch.LastSyncedAt == nil {
					a.lastSync.SetText("Last synced: never")
				} else {
					a.lastSync.SetText("Last synced: " + ch.LastSyncedAt.Format("2 Jan 2006 15:04"))
				}
				break
			}
		}
	} else {
		a.lastSync.SetText(fmt.Sprintf("%d channels", len(a.channels)))
	}
	a.sidebar.Refresh()
	a.videoList.Refresh()
	a.updateButtons()
}

func (a *App) updateButtons() {
	busy := a.syncMgr.ActiveCount() > 0
	setEnabled(a.syncBtn, !busy && a.sel.channelID != nil)
	setEnabled(a.syncAllBtn, !busy && len(a.channels) > 0)
	setEnabled(a.deleteBtn, a.sel.channelID != nil)
}

func setEnabled(b *widget.Button, enabled bool) {
	if enabled {
		b.Enable()
	} else {
		b.Disable()
	}
}

func (a *App) channelName(id int64) string {
	for _, ch := range a.channels {
		if ch.ID == id {
			return ch.Name
		}
	}
	return "Unknown channel"
}

func (a *App) syncSelected() {
	if a.sel.channelID == nil {
		a.syncAll()
		return
	}
	a.syncMgr.Sync(*a.sel.channelID)
	a.updateButtons()
}

func (a *App) syncAll() {
	a.syncMgr.SyncAll()
	a.updateButtons()
}

func (a *App) setWatched(id int64, watched bool) {
	if err := a.store.SetWatched(id, watched); err != nil {
		a.syncStatus.SetText("Database error: " + err.Error())
		return
	}
	a.refresh()
}

func (a *App) openVideo(v model.Video) {
	u, err := url.Parse("https://www.youtube.com/watch?v=" + url.QueryEscape(v.YouTubeID))
	if err != nil {
		dialog.ShowError(err, a.window)
		return
	}
	if err := a.fyneApp.OpenURL(u); err != nil {
		dialog.ShowError(fmt.Errorf("open browser: %w", err), a.window)
		return
	}
	if a.markOnOpen {
		a.setWatched(v.ID, true)
	}
}

func (a *App) showAddChannel() {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("https://www.youtube.com/@channel or @handle")
	form := dialog.NewForm("Add Channel", "Add", "Cancel",
		[]*widget.FormItem{widget.NewFormItem("Channel URL", entry)},
		func(ok bool) {
			if !ok {
				return
			}
			raw := strings.TrimSpace(entry.Text)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				info, err := a.source.ResolveChannel(ctx, raw)
				if err == nil {
					_, err = a.store.AddChannel(info.Name, info.URL)
				}
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, a.window)
						return
					}
					a.refresh()
					a.syncStatus.SetText("Channel added. Click Sync to fetch its videos.")
				})
			}()
		}, a.window)
	form.Resize(fyne.NewSize(520, 200))
	form.Show()
}

func (a *App) confirmDeleteChannel() {
	if a.sel.channelID == nil {
		return
	}
	id := *a.sel.channelID
	name := a.channelName(id)
	dialog.ShowConfirm("Remove Channel",
		"Remove "+name+" and its saved videos?",
		func(ok bool) {
			if !ok {
				return
			}
			if err := a.store.DeleteChannel(id); err != nil {
				dialog.ShowError(err, a.window)
				return
			}
			a.sel = selection{}
			a.sidebar.Select(uidAllUnwatched)
			a.refresh()
		}, a.window)
}

func (a *App) showSettings() {
	mark := widget.NewCheck("Mark as watched when opening", nil)
	mark.SetChecked(a.markOnOpen)
	bin := widget.NewEntry()
	bin.SetText(a.ytBinary)
	bin.SetPlaceHolder("yt-dlp")
	form := dialog.NewForm("Settings", "Save", "Cancel",
		[]*widget.FormItem{
			widget.NewFormItem("Tracking", mark),
			widget.NewFormItem("yt-dlp executable", bin),
		},
		func(ok bool) {
			if !ok {
				return
			}
			a.markOnOpen = mark.Checked
			a.ytBinary = strings.TrimSpace(bin.Text)
			if a.ytBinary == "" {
				a.ytBinary = "yt-dlp"
			}
			_ = a.store.SetSetting(store.SettingMarkWatchedOnOpen, strconv.FormatBool(a.markOnOpen))
			_ = a.store.SetSetting(store.SettingYtDlpBinary, a.ytBinary)
			a.source.SetBinary(a.ytBinary)
		}, a.window)
	form.Resize(fyne.NewSize(560, 240))
	form.Show()
}
