# YouTube Channel Tracker

Native desktop YouTube channel video tracker for Ubuntu. Track your subscribed YouTube channels, see new videos, and mark them as watched — all from a local desktop app.

## Features

- Add YouTube channels by URL or `@handle`
- Sync videos from channels using `yt-dlp`
- Track watched / unwatched status per video
- Local SQLite database (no account required)
- Native Linux desktop UI built with [Fyne](https://fyne.io)
- Packaged as a `.deb` via GitHub Actions releases

## Screenshot

<img width="1181" height="794" alt="image" src="https://github.com/user-attachments/assets/565f3f09-7ebc-49dc-95cc-6ab7b4648422" />

## Requirements

- Go 1.22+
- `yt-dlp` installed and on your `PATH` (used to fetch channel data)
- Ubuntu / Linux with GTK or Wayland support

## Installation

### From release (recommended)

Download the latest `.deb` from the [Releases](https://github.com/omamar/Youtube-Channel-Tracker-App/releases) page and install:

```bash
sudo dpkg -i youtube-channel-tracker_<version>_amd64.deb
sudo apt-get install -f  # fix any missing dependencies
```

Then launch from your app menu or run:

```bash
youtube-channel-tracker
```

### From source

```bash
git clone https://github.com/omamar/Youtube-Channel-Tracker-App.git
cd Youtube-Channel-Tracker-App
go run ./cmd/youtube-channel-tracker
```

Or use the provided script:

```bash
./start.sh
```

## Usage

1. Launch the app.
2. Add a channel by pasting its YouTube URL or typing an `@handle`.
3. Sync channels to fetch their latest videos.
4. Click videos to mark them as watched/unwatched.
5. Use the sidebar to switch between channels.

## Project structure

```
cmd/youtube-channel-tracker/   # Application entry point
internal/
  model/                       # Data models (Channel, Video)
  store/                       # SQLite persistence layer
  sync/                        # Sync manager (fetches channels)
  ytsource/                    # yt-dlp integration
  ui/                          # Fyne UI
  thumbnail/                   # Thumbnail cache
start.sh                       # Run the app directly
```

## Data storage

The app stores its SQLite database and settings under your user config dir, typically:

```
~/.config/youtube-channel-tracker/tracker.db
```

Thumbnails are cached under your user cache dir:

```
~/.cache/youtube-channel-tracker/thumbs
```

## Building

```bash
go build -o youtube-channel-tracker ./cmd/youtube-channel-tracker
```

Releases are built automatically on GitHub tags (`v*`) and published as `.deb` packages.
