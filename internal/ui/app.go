package ui

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"image/color"

	"youtube-channel-tracker/internal/model"
	"youtube-channel-tracker/internal/store"
	syncmgr "youtube-channel-tracker/internal/sync"
	"youtube-channel-tracker/internal/thumbnail"
	"youtube-channel-tracker/internal/ytsource"
)

//go:embed icon.png
var appIconBytes []byte

var appIcon = fyne.NewStaticResource("icon.png", appIconBytes)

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
	maxVideos  int

	sidebarItems   []sidebarItem
	sidebarGuard   bool
	sidebarVisible bool
	sidebarPanel   fyne.CanvasObject
	sidebarToggle  *widget.Button
	sidebarList    *widget.List
	limitEntry     *widget.Entry
	videoList      *widget.List
	search         *widget.Entry
	viewLabel      *widget.Label
	status         *widget.Label
	syncStatus     *widget.Label
	lastSync       *widget.Label
	progress       *widget.ProgressBarInfinite
	syncBtn        *widget.Button
	syncAllBtn     *widget.Button
	deleteBtn      *widget.Button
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
	limit, err := s.GetSetting(store.SettingMaxVideosPerSync, "30")
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(limit))
	if err != nil || n < 0 {
		n = 30
	}
	mgr.SetMaxVideos(n)
	a.maxVideos = n
	a.sidebarVisible = true
	fyneApp.SetIcon(appIcon)
	a.window.SetIcon(appIcon)
	a.window.Resize(fyne.NewSize(1180, 760))
	a.window.CenterOnScreen()
	a.buildUI()
	a.setupShortcuts()
	a.subscribeSync()
	a.refresh()
	return a, nil
}

func (a *App) Run() {
	go func() {
		time.Sleep(250 * time.Millisecond)
		fyne.Do(func() { a.window.CenterOnScreen() })
	}()
	a.window.ShowAndRun()
	a.syncMgr.Stop()
}

func (a *App) buildUI() {
	a.sidebarVisible = true
	a.sidebarList = widget.NewList(
		func() int { return len(a.sidebarItems) },
		func() fyne.CanvasObject { return newSidebarRow(a.thumbs) },
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= len(a.sidebarItems) {
				return
			}
			obj.(*sidebarRow).Set(a.sidebarItems[id])
		},
	)
	a.sidebarList.OnSelected = func(id widget.ListItemID) {
		if a.sidebarGuard || id >= len(a.sidebarItems) {
			return
		}
		item := a.sidebarItems[id]
		if item.kind == "section" {
			a.sidebarGuard = true
			a.sidebarList.Unselect(id)
			a.sidebarGuard = false
			return
		}
		a.sel = selection{watched: item.watched}
		if item.channelID != 0 {
			chID := item.channelID
			a.sel.channelID = &chID
		}
		a.refresh()
	}

	a.search = widget.NewEntry()
	a.search.SetPlaceHolder("Search titles...")
	a.search.OnChanged = func(string) { a.refresh() }

	a.limitEntry = widget.NewEntry()
	a.limitEntry.SetText(strconv.Itoa(a.maxVideos))
	a.limitEntry.OnChanged = func(text string) {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 0 {
			return
		}
		a.maxVideos = n
		a.syncMgr.SetMaxVideos(n)
		_ = a.store.SetSetting(store.SettingMaxVideosPerSync, strconv.Itoa(n))
	}

	a.viewLabel = widget.NewLabel("")
	a.viewLabel.TextStyle = fyne.TextStyle{Bold: true}
	a.viewLabel.Truncation = fyne.TextTruncateClip
	a.status = widget.NewLabel("")
	a.status.Truncation = fyne.TextTruncateClip
	a.syncStatus = widget.NewLabel("")
	a.syncStatus.Truncation = fyne.TextTruncateClip
	a.lastSync = widget.NewLabel("")
	a.lastSync.Truncation = fyne.TextTruncateClip
	a.progress = widget.NewProgressBarInfinite()
	a.progress.Hide()

	addBtn := widget.NewButtonWithIcon("Add Channel", theme.ContentAddIcon(), a.showAddChannel)
	a.syncBtn = widget.NewButtonWithIcon("Sync", theme.ViewRefreshIcon(), a.syncSelected)
	a.syncAllBtn = widget.NewButtonWithIcon("Sync All", theme.ViewRefreshIcon(), a.syncAll)
	settingsBtn := widget.NewButtonWithIcon("Settings", theme.SettingsIcon(), a.showSettings)
	a.deleteBtn = widget.NewButtonWithIcon("Remove", theme.DeleteIcon(), a.confirmDeleteChannel)
	a.deleteBtn.Importance = widget.DangerImportance

	a.sidebarToggle = widget.NewButtonWithIcon("", theme.MenuIcon(), a.toggleSidebar)
	title := widget.NewLabel("YouTube Channel Tracker")
	title.TextStyle = fyne.TextStyle{Bold: true}
	title.Truncation = fyne.TextTruncateClip
	headerRow := container.NewBorder(nil, nil, container.NewHBox(a.sidebarToggle, title), a.lastSync, nil)

	buttonBar := container.NewGridWithColumns(5, addBtn, a.syncBtn, a.syncAllBtn, a.deleteBtn, settingsBtn)
	limitBox := container.NewGridWrap(fyne.NewSize(56, a.limitEntry.MinSize().Height), a.limitEntry)
	limitControls := container.NewHBox(widget.NewLabel("Check latest"), limitBox)
	searchBox := container.NewGridWrap(fyne.NewSize(220, a.search.MinSize().Height), a.search)
	filterBar := container.NewBorder(nil, nil, nil, container.NewHBox(limitControls, searchBox), a.status)
	statusRow := container.NewBorder(nil, nil, nil, nil, a.syncStatus)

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
			obj.(*videoRow).SetVideo(v, a.channelName(v.ChannelID))
		},
	)

	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(300, 1))
	sidebarBg := canvas.NewRectangle(theme.Color(theme.ColorNameHeaderBackground))
	sidebarScroll := container.NewPadded(container.NewBorder(nil, nil, nil, nil, a.sidebarList, spacer))
	a.sidebarPanel = container.NewStack(sidebarBg, sidebarScroll)
	listPanel := container.NewPadded(container.NewBorder(a.viewLabel, nil, nil, nil, a.videoList))
	top := container.NewPadded(container.NewVBox(headerRow, buttonBar, filterBar, statusRow, a.progress))
	content := container.NewBorder(top, nil, a.sidebarPanel, nil, listPanel)
	a.window.SetContent(content)
}

func (a *App) toggleSidebar() {
	a.sidebarVisible = !a.sidebarVisible
	if a.sidebarVisible {
		a.sidebarPanel.Show()
		a.sidebarToggle.SetIcon(theme.MenuIcon())
	} else {
		a.sidebarPanel.Hide()
		a.sidebarToggle.SetIcon(theme.MenuExpandIcon())
	}
	a.window.Content().Refresh()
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
				a.setSyncStatus("Syncing " + e.ChannelName)
			case syncmgr.PhaseProgress:
				a.setSyncStatus(fmt.Sprintf("Syncing %s (%d videos)", e.ChannelName, e.Count))
			case syncmgr.PhaseDone:
				if e.Count == 0 {
					a.setSyncStatus("Synced " + e.ChannelName + ": 0 videos (check yt-dlp version)")
				} else {
					a.setSyncStatus(fmt.Sprintf("Synced %s: %d videos", e.ChannelName, e.Count))
				}
			case syncmgr.PhaseError:
				a.setSyncStatus("Sync failed (" + e.ChannelName + "): " + e.Err.Error())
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

func (a *App) buildSidebarItems() {
	items := []sidebarItem{{kind: "section", label: "LIBRARY"}}
	totalUnwatched, totalWatched := 0, 0
	for _, ch := range a.channels {
		totalUnwatched += ch.UnwatchedCount
		totalWatched += ch.WatchedCount
	}
	items = append(items,
		sidebarItem{kind: "view", label: "All Channels", count: totalUnwatched, icon: theme.GridIcon()},
		sidebarItem{kind: "view", watched: true, label: "All Watched", count: totalWatched, icon: theme.HistoryIcon()},
		sidebarItem{kind: "section", label: "CHANNELS"},
	)
	for _, ch := range a.channels {
		items = append(items, sidebarItem{
			kind:      "channel",
			channelID: ch.ID,
			label:     ch.Name,
			count:     ch.UnwatchedCount,
			icon:      theme.MediaPlayIcon(),
			avatarURL: ch.AvatarURL,
			avatarKey: "avatar_" + strconv.FormatInt(ch.ID, 10),
		})
	}
	if totalWatched > 0 {
		items = append(items, sidebarItem{kind: "section", label: "WATCHED BY CHANNEL"})
		for _, ch := range a.channels {
			if ch.WatchedCount == 0 {
				continue
			}
			items = append(items, sidebarItem{
				kind:      "channel",
				watched:   true,
				channelID: ch.ID,
				label:     ch.Name,
				count:     ch.WatchedCount,
				icon:      theme.HistoryIcon(),
				avatarURL: ch.AvatarURL,
				avatarKey: "avatar_" + strconv.FormatInt(ch.ID, 10),
			})
		}
	}
	a.sidebarItems = items
}

func (a *App) sidebarItemIndex() int {
	for i, it := range a.sidebarItems {
		if it.kind == "section" {
			continue
		}
		if it.watched != a.sel.watched {
			continue
		}
		if a.sel.channelID == nil && it.channelID == 0 {
			return i
		}
		if a.sel.channelID != nil && it.channelID == *a.sel.channelID {
			return i
		}
	}
	return -1
}

func (a *App) refresh() {
	channels, err := a.store.ListChannels()
	if err != nil {
		a.setSyncStatus("Database error: " + err.Error())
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
		a.setSyncStatus("Database error: " + err.Error())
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
	if a.sel.watched {
		a.viewLabel.SetText(scope + " — Watched")
	} else {
		a.viewLabel.SetText(scope + " — Unwatched")
	}
	a.status.SetText(fmt.Sprintf("%d %s videos", len(videos), kind))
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
	a.buildSidebarItems()
	a.sidebarList.Refresh()
	a.sidebarGuard = true
	if idx := a.sidebarItemIndex(); idx >= 0 {
		a.sidebarList.Select(idx)
	} else {
		a.sidebarList.UnselectAll()
	}
	a.sidebarGuard = false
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

func (a *App) setSyncStatus(msg string) {
	a.syncStatus.SetText(oneLine(msg))
}

func oneLine(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	const max = 160
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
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
		a.setSyncStatus("Database error: " + err.Error())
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
	if err := openURLInFirefox(u.String()); err != nil {
		if err := a.fyneApp.OpenURL(u); err != nil {
			dialog.ShowError(fmt.Errorf("open browser: %w", err), a.window)
			return
		}
	}
	if a.markOnOpen {
		a.setWatched(v.ID, true)
	}
}

// openURLInFirefox opens the URL in Firefox if the firefox binary is available,
// regardless of the default browser. It returns nil if Firefox was launched.
func openURLInFirefox(url string) error {
	cmd := exec.Command("firefox", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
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
					var ch model.Channel
					ch, err = a.store.AddChannel(info.Name, info.URL)
					if err == nil && info.AvatarURL != "" {
						_ = a.store.SetChannelAvatar(ch.ID, info.AvatarURL)
					}
				}
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, a.window)
						return
					}
					a.refresh()
					a.setSyncStatus("Channel added. Click Sync to fetch its videos.")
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
