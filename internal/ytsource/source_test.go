package ytsource

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"@handle", "https://www.youtube.com/@handle/videos", true},
		{"youtube.com/@handle/videos", "https://www.youtube.com/@handle/videos", true},
		{"https://www.youtube.com/@handle", "https://www.youtube.com/@handle/videos", true},
		{"https://www.youtube.com/channel/UCabc123", "https://www.youtube.com/channel/UCabc123/videos", true},
		{"https://www.youtube.com/c/SomeName", "https://www.youtube.com/c/SomeName/videos", true},
		{"https://www.youtube.com/watch?v=abc", "", false},
		{"https://example.com/@handle", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, err := NormalizeURL(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("NormalizeURL(%q) = %q, err=%v; want %q ok=%v", tc.in, got, err, tc.want, tc.ok)
		}
	}
}

func TestYtDlpSourceWithFakeBinary(t *testing.T) {
	script := filepath.Join(t.TempDir(), "yt-dlp")
	body := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --dump-single-json)
      echo '{"channel":"Fake Channel","channel_id":"UCfake","thumbnails":[{"url":"https://yt3.googleusercontent.com/abc=w1060-fcrop64=1"}]}'
      exit 0
      ;;
  esac
done
echo '{"id":"vid1","title":"One","duration":90,"timestamp":1700000000}'
echo '{"id":"vid2","title":"Two","duration":45,"upload_date":"20240102"}'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	src := &YtDlpSource{Binary: script}
	info, err := src.ResolveChannel(context.Background(), "@fake")
	if err != nil || info.Name != "Fake Channel" || info.URL != "https://www.youtube.com/@fake/videos" ||
		info.AvatarURL != "https://yt3.googleusercontent.com/abc=s88-c-k-c0x00ffffff-no-rj" {
		t.Fatalf("resolve: %+v err=%v", info, err)
	}
	count := 0
	videos, err := src.FetchChannel(context.Background(), "@fake", func(int) { count++ })
	if err != nil || len(videos) != 2 || count != 2 {
		t.Fatalf("fetch: %+v count=%d err=%v", videos, count, err)
	}
	if videos[0].YouTubeID != "vid1" || videos[0].Duration != 90 || videos[0].PublishedAt.Unix() != 1700000000 {
		t.Fatalf("first video: %+v", videos[0])
	}
	if videos[1].YouTubeID != "vid2" || videos[1].PublishedAt.Format("20060102") != "20240102" {
		t.Fatalf("second video: %+v", videos[1])
	}
	if !parsePublishTime(singleJSON{}).IsZero() {
		t.Fatal("missing publish date should return zero time")
	}
}

func TestFetchRecentStopsAtKnownAndMax(t *testing.T) {
	script := filepath.Join(t.TempDir(), "yt-dlp")
	body := `#!/bin/sh
for i in 1 2 3 4 5; do
  printf '{"id":"v%s","title":"Video %s","duration":10}\n' "$i" "$i"
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	src := &YtDlpSource{Binary: script}

	limited, err := src.FetchRecent(context.Background(), "@fake", nil, 2, nil)
	if err != nil || len(limited) != 2 || limited[0].YouTubeID != "v1" || limited[1].YouTubeID != "v2" {
		t.Fatalf("max limit: %+v err=%v", limited, err)
	}
	incremental, err := src.FetchRecent(context.Background(), "@fake", func(id string) bool { return id == "v3" }, 0, nil)
	if err != nil || len(incremental) != 2 || incremental[1].YouTubeID != "v2" {
		t.Fatalf("known stop: %+v err=%v", incremental, err)
	}
}
