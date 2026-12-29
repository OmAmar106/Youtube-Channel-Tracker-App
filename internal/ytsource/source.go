package ytsource

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ChannelInfo struct {
	Name      string
	URL       string
	AvatarURL string
}

type VideoInfo struct {
	YouTubeID   string
	Title       string
	PublishedAt time.Time
	Duration    int
}

type VideoSource interface {
	ResolveChannel(ctx context.Context, rawURL string) (ChannelInfo, error)
	FetchChannel(ctx context.Context, rawURL string, onItem func(int)) ([]VideoInfo, error)
	FetchRecent(ctx context.Context, rawURL string, known func(string) bool, max int, onItem func(int)) ([]VideoInfo, error)
}

type YtDlpSource struct {
	mu     sync.RWMutex
	Binary string
}

func (s *YtDlpSource) SetBinary(bin string) {
	s.mu.Lock()
	s.Binary = bin
	s.mu.Unlock()
}

func (s *YtDlpSource) bin() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.Binary != "" {
		return s.Binary
	}
	return "yt-dlp"
}

type singleJSON struct {
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	Channel    string           `json:"channel"`
	Uploader   string           `json:"uploader"`
	ChannelID  string           `json:"channel_id"`
	Webpage    string           `json:"webpage_url"`
	Duration   *float64         `json:"duration"`
	Timestamp  *float64         `json:"timestamp"`
	UploadDate string           `json:"upload_date"`
	Thumbnails []thumbnailEntry `json:"thumbnails"`
}

type thumbnailEntry struct {
	URL string `json:"url"`
}

func (s *YtDlpSource) ResolveChannel(ctx context.Context, rawURL string) (ChannelInfo, error) {
	target, err := NormalizeURL(rawURL)
	if err != nil {
		return ChannelInfo{}, err
	}
	cmd := exec.CommandContext(ctx, s.bin(),
		"--flat-playlist", "--dump-single-json", "--skip-download",
		"--no-warnings", "--playlist-end", "1", target)
	out, err := runOutput(cmd)
	if err != nil {
		return ChannelInfo{}, fmt.Errorf("yt-dlp resolve channel: %w", err)
	}
	var meta singleJSON
	if err := json.Unmarshal(out, &meta); err != nil {
		return ChannelInfo{}, fmt.Errorf("parse yt-dlp channel info: %w", err)
	}
	name := firstNonEmpty(meta.Channel, meta.Uploader)
	if name == "" {
		name = strings.TrimSuffix(meta.Title, " - Videos")
	}
	if name == "" {
		name = meta.ChannelID
	}
	if name == "" {
		return ChannelInfo{}, errors.New("could not determine channel name")
	}
	return ChannelInfo{Name: name, URL: target, AvatarURL: avatarFromThumbnails(meta.Thumbnails)}, nil
}

func avatarFromThumbnails(thumbs []thumbnailEntry) string {
	for _, th := range thumbs {
		if idx := strings.IndexByte(th.URL, '='); idx > 0 {
			return th.URL[:idx] + "=s88-c-k-c0x00ffffff-no-rj"
		}
	}
	return ""
}

func (s *YtDlpSource) FetchChannel(ctx context.Context, rawURL string, onItem func(int)) ([]VideoInfo, error) {
	return s.FetchRecent(ctx, rawURL, nil, 0, onItem)
}

func (s *YtDlpSource) FetchRecent(ctx context.Context, rawURL string, known func(string) bool, max int, onItem func(int)) ([]VideoInfo, error) {
	target, err := NormalizeURL(rawURL)
	if err != nil {
		return nil, err
	}
	args := []string{"--flat-playlist", "--dump-json", "--skip-download", "--no-warnings", "--lazy-playlist"}
	if max > 0 {
		args = append(args, "--playlist-end", strconv.Itoa(max))
	}
	args = append(args, target)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, s.bin(), args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start yt-dlp: %w", err)
	}
	dec := json.NewDecoder(bufio.NewReaderSize(stdout, 64*1024))
	var videos []VideoInfo
	var decodeErr error
	stopped := false
	for {
		var entry singleJSON
		if err := dec.Decode(&entry); err != nil {
			if !errors.Is(err, io.EOF) && !stopped && !errors.Is(err, context.Canceled) {
				decodeErr = fmt.Errorf("parse yt-dlp video: %w", err)
			}
			break
		}
		if entry.ID == "" {
			continue
		}
		if known != nil && known(entry.ID) {
			stopped = true
			break
		}
		videos = append(videos, VideoInfo{
			YouTubeID:   entry.ID,
			Title:       firstNonEmpty(entry.Title, entry.ID),
			PublishedAt: parsePublishTime(entry),
			Duration:    int(entry.DurationVal()),
		})
		if onItem != nil {
			onItem(len(videos))
		}
		if max > 0 && len(videos) >= max {
			stopped = true
			break
		}
	}
	if stopped {
		cancel()
	}
	waitErr := cmd.Wait()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if waitErr != nil && !stopped && !errors.Is(runCtx.Err(), context.Canceled) {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return nil, fmt.Errorf("yt-dlp fetch channel: %w", waitErr)
		}
		return nil, fmt.Errorf("yt-dlp fetch channel: %w: %s", waitErr, detail)
	}
	return videos, nil
}

func (m *singleJSON) DurationVal() float64 {
	if m.Duration == nil {
		return 0
	}
	return *m.Duration
}

func parsePublishTime(e singleJSON) time.Time {
	if e.Timestamp != nil && *e.Timestamp > 0 {
		return time.Unix(int64(*e.Timestamp), 0)
	}
	if len(e.UploadDate) == 8 {
		if t, err := time.Parse("20060102", e.UploadDate); err == nil {
			return t
		}
	}
	return time.Time{}
}

func runOutput(cmd *exec.Cmd) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter a YouTube channel URL or @handle")
	}
	if strings.HasPrefix(raw, "@") {
		handle := strings.SplitN(strings.TrimPrefix(raw, "/"), "/", 2)[0]
		if handle == "@" {
			return "", errors.New("enter a valid @handle")
		}
		return "https://www.youtube.com/" + handle + "/videos", nil
	}
	input := raw
	if !strings.Contains(input, "://") {
		input = "https://" + input
	}
	u, err := url.Parse(input)
	if err != nil {
		return "", fmt.Errorf("invalid channel URL: %w", err)
	}
	host := strings.ToLower(strings.TrimPrefix(u.Host, "www."))
	if host != "youtube.com" && host != "m.youtube.com" && host != "youtu.be" {
		return "", errors.New("enter a YouTube channel URL or @handle")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i, p := range parts {
		if p == "videos" || p == "streams" || p == "shorts" {
			parts = parts[:i]
			break
		}
	}
	if len(parts) == 0 || parts[0] == "" {
		return "", errors.New("URL does not point to a channel")
	}
	switch {
	case parts[0] == "channel" || parts[0] == "c" || parts[0] == "user":
		if len(parts) < 2 || parts[1] == "" {
			return "", errors.New("URL does not point to a channel")
		}
		return "https://www.youtube.com/" + parts[0] + "/" + parts[1] + "/videos", nil
	case strings.HasPrefix(parts[0], "@"):
		return "https://www.youtube.com/" + parts[0] + "/videos", nil
	default:
		return "", errors.New("URL does not point to a channel (expected /@handle, /channel/..., /c/... or /user/...)")
	}
}
