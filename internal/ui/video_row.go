package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"youtube-channel-tracker/internal/model"
	"youtube-channel-tracker/internal/thumbnail"
)

type videoRow struct {
	widget.BaseWidget

	thumb   *canvas.Image
	title   *widget.Label
	meta    *widget.Label
	check   *widget.Check
	open    *widget.Button
	cache   *thumbnail.Cache
	video   model.Video
	seq     int
	guard   bool
	onOpen  func(model.Video)
	onWatch func(int64, bool)
}

func newVideoRow(cache *thumbnail.Cache, onOpen func(model.Video), onWatch func(int64, bool)) *videoRow {
	r := &videoRow{
		cache:   cache,
		onOpen:  onOpen,
		onWatch: onWatch,
		thumb:   canvas.NewImageFromResource(theme.FileVideoIcon()),
		title:   widget.NewLabel(""),
		meta:    widget.NewLabel(""),
		check:   widget.NewCheck("Watched", nil),
		open:    widget.NewButtonWithIcon("Open in YouTube", theme.ViewFullScreenIcon(), nil),
	}
	r.thumb.FillMode = canvas.ImageFillContain
	r.thumb.SetMinSize(fyne.NewSize(128, 72))
	r.title.Wrapping = fyne.TextWrapWord
	r.title.Truncation = fyne.TextTruncateClip
	r.meta.Truncation = fyne.TextTruncateClip
	r.open.Importance = widget.LowImportance
	r.check.OnChanged = func(checked bool) {
		if r.guard {
			return
		}
		r.onWatch(r.video.ID, checked)
	}
	r.open.OnTapped = func() {
		r.onOpen(r.video)
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *videoRow) SetVideo(v model.Video, channelName string) {
	r.video = v
	r.seq++
	seq := r.seq
	r.title.SetText(v.Title)
	parts := []string{channelName}
	if !v.PublishedAt.IsZero() {
		parts = append(parts, v.PublishedAt.Format("2 Jan 2006"))
	}
	if d := formatDuration(v.Duration); d != "" {
		parts = append(parts, d)
	}
	r.meta.SetText(strings.Join(parts, "  •  "))
	r.guard = true
	r.check.SetChecked(v.WatchedAt != nil)
	r.guard = false

	r.thumb.File = ""
	r.thumb.Resource = theme.FileVideoIcon()
	r.thumb.Refresh()
	r.cache.Request(v.YouTubeID, func(path string) {
		fyne.Do(func() {
			if path == "" || r.seq != seq {
				return
			}
			r.thumb.Resource = nil
			r.thumb.File = path
			r.thumb.Refresh()
		})
	})
}

func (r *videoRow) DoubleTapped(_ *fyne.PointEvent) {
	r.onOpen(r.video)
}

func (r *videoRow) CreateRenderer() fyne.WidgetRenderer {
	actions := container.NewVBox(r.check, r.open)
	info := container.NewVBox(r.title, r.meta)
	content := container.NewBorder(nil, nil, r.thumb, actions, info)
	return widget.NewSimpleRenderer(content)
}

func formatDuration(sec int) string {
	if sec <= 0 {
		return ""
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

var _ fyne.DoubleTappable = (*videoRow)(nil)
