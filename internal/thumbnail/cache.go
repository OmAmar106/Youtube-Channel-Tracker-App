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
	if id == "" || cb == nil {
		return
	}
	if p, err := os.Stat(c.path(id)); err == nil && p.Size() > 0 {
		cb(c.path(id))
		return
	}
	c.mu.Lock()
	if waiters, ok := c.inflight[id]; ok {
		c.inflight[id] = append(waiters, cb)
		c.mu.Unlock()
		return
	}
	c.inflight[id] = []func(string){cb}
	c.mu.Unlock()

	go func() {
		c.sem <- struct{}{}
		defer func() { <-c.sem }()
		path, _ := c.download(context.Background(), id)
		c.mu.Lock()
		waiters := c.inflight[id]
		delete(c.inflight, id)
		c.mu.Unlock()
		for _, fn := range waiters {
			fn(path)
		}
	}()
}

func (c *Cache) download(ctx context.Context, id string) (string, error) {
	path := c.path(id)
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return path, nil
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", id), nil)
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
