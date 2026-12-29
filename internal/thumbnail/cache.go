package thumbnail

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Cache struct {
	Dir    string
	client *http.Client
	sem    chan struct{}

	mu       sync.Mutex
	inflight map[string][]func(string)
}

func New(dir string) *Cache {
	return &Cache{
		Dir:      dir,
		client:   &http.Client{Timeout: 8 * time.Second},
		sem:      make(chan struct{}, 8),
		inflight: make(map[string][]func(string)),
	}
}

func (c *Cache) path(id string) string {
	return filepath.Join(c.Dir, id+".jpg")
}

func (c *Cache) Request(id string, cb func(string)) {
	if id == "" {
		return
	}
	c.RequestURL(fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", id), id, cb)
}

func (c *Cache) RequestURL(url, key string, cb func(string)) {
	if url == "" || key == "" || cb == nil {
		return
	}
	if p, err := os.Stat(c.path(key)); err == nil && p.Size() > 0 {
		cb(c.path(key))
		return
	}
	c.mu.Lock()
	if waiters, ok := c.inflight[key]; ok {
		c.inflight[key] = append(waiters, cb)
		c.mu.Unlock()
		return
	}
	c.inflight[key] = []func(string){cb}
	c.mu.Unlock()

	go func() {
		c.sem <- struct{}{}
		defer func() { <-c.sem }()
		path, _ := c.download(context.Background(), url, key)
		c.mu.Lock()
		waiters := c.inflight[key]
		delete(c.inflight, key)
		c.mu.Unlock()
		for _, fn := range waiters {
			fn(path)
		}
	}()
}

func (c *Cache) download(ctx context.Context, url, key string) (string, error) {
	path := c.path(key)
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if err != nil {
		return "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("thumbnail status %d", resp.StatusCode)
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := f.ReadFrom(resp.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}
