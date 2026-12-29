package ui

import (
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"youtube-channel-tracker/internal/thumbnail"
)

type sidebarItem struct {
	kind      string
	watched   bool
	channelID int64
	label     string
	count     int
	icon      fyne.Resource
	avatarURL string
	avatarKey string
}

type sidebarRow struct {
	widget.BaseWidget
	icon     *widget.Icon
	image    *canvas.Image
	label    *widget.Label
	count    *widget.Label
	avatarID string
	cache    *thumbnail.Cache
}

func newSidebarRow(cache *thumbnail.Cache) *sidebarRow {
	r := &sidebarRow{
		icon:  widget.NewIcon(theme.GridIcon()),
		image: &canvas.Image{FillMode: canvas.ImageFillContain},
		label: widget.NewLabel(""),
		count: widget.NewLabel(""),
		cache: cache,
	}
	r.image.SetMinSize(fyne.NewSize(32, 32))
	r.label.Truncation = fyne.TextTruncateClip
	r.label.Wrapping = fyne.TextWrapOff
	r.count.Alignment = fyne.TextAlignTrailing
	r.count.Truncation = fyne.TextTruncateClip
	r.ExtendBaseWidget(r)
	return r
}

func (r *sidebarRow) Set(item sidebarItem) {
	if item.kind == "section" {
		r.icon.Hide()
		r.image.Hide()
		r.count.SetText("")
		r.label.TextStyle = fyne.TextStyle{Bold: true}
		r.label.SetText(item.label)
		r.Refresh()
		return
	}
	r.label.TextStyle = fyne.TextStyle{}
	r.label.SetText(item.label)
	r.count.SetText(strconv.Itoa(item.count))
	r.avatarID = item.avatarKey

	if item.avatarURL != "" {
		r.icon.Hide()
		r.image.Show()
		r.image.Resource = nil
		r.cache.RequestURL(item.avatarURL, item.avatarKey, func(path string) {
			fyne.Do(func() {
				if r.avatarID != item.avatarKey {
					return
				}
				r.image.File = path
				r.image.Refresh()
			})
		})
	} else {
		r.image.Hide()
		r.icon.SetResource(item.icon)
		r.icon.Show()
	}
	r.Refresh()
}

func (r *sidebarRow) CreateRenderer() fyne.WidgetRenderer {
	left := container.NewGridWrap(fyne.NewSize(34, 34), container.NewStack(r.icon, r.image))
	return widget.NewSimpleRenderer(container.NewBorder(nil, nil, left, r.count, r.label))
}
