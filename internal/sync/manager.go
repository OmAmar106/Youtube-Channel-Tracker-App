package sync

import (
	"context"
	"errors"
	"sync"
	"time"

	"youtube-channel-tracker/internal/model"
	"youtube-channel-tracker/internal/store"
	"youtube-channel-tracker/internal/ytsource"
)

type Phase string

const (
	PhaseStarted  Phase = "started"
	PhaseProgress Phase = "progress"
	PhaseDone     Phase = "done"
	PhaseError    Phase = "error"
)

type Event struct {
	ChannelID   int64
	ChannelName string
	Phase       Phase
	Count       int
	Err         error
}

type Manager struct {
	store  *store.Store
	source ytsource.VideoSource
	ctx    context.Context
	cancel context.CancelFunc
	sem    chan struct{}

	mu        sync.Mutex
	active    map[int64]bool
	subs      map[int]func(Event)
	nextID    int
	maxVideos int
}

func New(s *store.Store, src ytsource.VideoSource) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		store:     s,
		source:    src,
		ctx:       ctx,
		cancel:    cancel,
		sem:       make(chan struct{}, 3),
		active:    make(map[int64]bool),
		subs:      make(map[int]func(Event)),
		maxVideos: 30,
	}
}

func (m *Manager) SetMaxVideos(n int) {
	if n < 0 {
		n = 0
	}
	m.mu.Lock()
	m.maxVideos = n
	m.mu.Unlock()
}

func (m *Manager) MaxVideos() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.maxVideos
}

func (m *Manager) Subscribe(fn func(Event)) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.nextID
	m.nextID++
	m.subs[id] = fn
	return func() {
		m.mu.Lock()
		delete(m.subs, id)
		m.mu.Unlock()
	}
}

func (m *Manager) publish(e Event) {
	m.mu.Lock()
	subs := make([]func(Event), 0, len(m.subs))
	for _, fn := range m.subs {
		subs = append(subs, fn)
	}
	m.mu.Unlock()
	for _, fn := range subs {
		fn(e)
	}
}

func (m *Manager) Stop() {
	m.cancel()
}

func (m *Manager) IsSyncing(channelID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if channelID == 0 {
		return len(m.active) > 0
	}
	return m.active[channelID]
}

func (m *Manager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

func (m *Manager) Sync(channelID int64) bool {
	if !m.markActive(channelID) {
		return false
	}
	go m.run(channelID)
	return true
}

func (m *Manager) SyncAll() int {
	channels, err := m.store.ListChannels()
	if err != nil {
		m.publish(Event{Phase: PhaseError, Err: err})
		return 0
	}
	started := 0
	for _, ch := range channels {
		if m.Sync(ch.ID) {
			started++
		}
	}
	return started
}

func (m *Manager) markActive(channelID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active[channelID] {
		return false
	}
	m.active[channelID] = true
	return true
}

func (m *Manager) clearActive(channelID int64) {
	m.mu.Lock()
	delete(m.active, channelID)
	m.mu.Unlock()
}

func (m *Manager) run(channelID int64) {
	defer m.clearActive(channelID)
	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-m.ctx.Done():
		return
	}
	finish := func(e Event) {
		m.clearActive(channelID)
		m.publish(e)
	}
	ch, err := m.store.GetChannel(channelID)
	if err != nil {
		finish(Event{ChannelID: channelID, Phase: PhaseError, Err: err})
		return
	}
	m.publish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseStarted})
	if ch.AvatarURL == "" {
		if info, err := m.source.ResolveChannel(m.ctx, ch.URL); err == nil && info.AvatarURL != "" {
			_ = m.store.SetChannelAvatar(ch.ID, info.AvatarURL)
		}
	}

	known, err := m.store.KnownIDs(ch.ID)
	if err != nil {
		finish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseError, Err: err})
		return
	}
	items, err := m.source.FetchRecent(m.ctx, ch.URL, func(id string) bool { return known[id] }, m.MaxVideos(), func(n int) {
		if n == 1 || n%10 == 0 {
			m.publish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseProgress, Count: n})
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			m.clearActive(channelID)
			return
		}
		finish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseError, Err: err})
		return
	}
	videos := make([]model.Video, 0, len(items))
	for _, it := range items {
		videos = append(videos, model.Video{
			YouTubeID:   it.YouTubeID,
			Title:       it.Title,
			PublishedAt: it.PublishedAt,
			Duration:    it.Duration,
			CreatedAt:   time.Now(),
		})
	}
	if len(videos) > 0 {
		if err := m.store.ShiftPositions(ch.ID, len(videos)); err != nil {
			finish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseError, Err: err})
			return
		}
		if _, err := m.store.UpsertVideos(ch.ID, videos); err != nil {
			finish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseError, Err: err})
			return
		}
	}
	now := time.Now()
	if err := m.store.SetLastSynced(ch.ID, now); err != nil {
		finish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseError, Err: err})
		return
	}
	finish(Event{ChannelID: ch.ID, ChannelName: ch.Name, Phase: PhaseDone, Count: len(videos)})
}
