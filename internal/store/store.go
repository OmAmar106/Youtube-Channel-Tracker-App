package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"youtube-channel-tracker/internal/model"

	_ "modernc.org/sqlite"
)

const (
	SettingMarkWatchedOnOpen = "mark_watched_on_open"
	SettingYtDlpBinary       = "ytdlp_binary"
	SettingMaxVideosPerSync  = "max_videos_per_sync"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("exec %s: %w", pragma, err)
		}
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS channels (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	url TEXT NOT NULL UNIQUE,
	avatar_url TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	last_synced_at INTEGER
);
CREATE TABLE IF NOT EXISTS videos (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
	youtube_id TEXT NOT NULL,
	title TEXT NOT NULL,
	position INTEGER NOT NULL DEFAULT 0,
	published_at INTEGER NOT NULL,
	duration INTEGER NOT NULL DEFAULT 0,
	thumbnail_path TEXT NOT NULL DEFAULT '',
	watched_at INTEGER,
	created_at INTEGER NOT NULL,
	UNIQUE(channel_id, youtube_id)
);
CREATE INDEX IF NOT EXISTS idx_videos_channel_watched ON videos(channel_id, watched_at, published_at DESC);
CREATE INDEX IF NOT EXISTS idx_videos_watched ON videos(watched_at, published_at DESC);
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	for _, col := range []struct{ table, name, def string }{
		{"channels", "avatar_url", "TEXT NOT NULL DEFAULT ''"},
		{"videos", "position", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := s.addColumnIfMissing(col.table, col.name, col.def); err != nil {
			return fmt.Errorf("migrate %s.%s: %w", col.table, col.name, err)
		}
	}
	return nil
}

func (s *Store) addColumnIfMissing(table, name, def string) error {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var colName, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if colName == name {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec("ALTER TABLE " + table + " ADD COLUMN " + name + " " + def)
	return err
}

func timePtr(n sql.NullInt64) *time.Time {
	if !n.Valid {
		return nil
	}
	t := time.Unix(n.Int64, 0)
	return &t
}

func (s *Store) AddChannel(name, url string) (model.Channel, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(
		"INSERT INTO channels (name, url, created_at) VALUES (?, ?, ?)",
		name, url, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.Channel{}, fmt.Errorf("channel already added: %w", err)
		}
		return model.Channel{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Channel{}, err
	}
	return s.GetChannel(id)
}

func (s *Store) GetChannel(id int64) (model.Channel, error) {
	row := s.db.QueryRow(`
SELECT c.id, c.name, c.url, c.avatar_url, c.created_at, c.last_synced_at,
       COALESCE(SUM(CASE WHEN v.watched_at IS NULL THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN v.watched_at IS NOT NULL THEN 1 ELSE 0 END), 0)
FROM channels c
LEFT JOIN videos v ON v.channel_id = c.id
WHERE c.id = ?
GROUP BY c.id`, id)
	return scanChannel(row)
}

func (s *Store) ListChannels() ([]model.Channel, error) {
	rows, err := s.db.Query(`
SELECT c.id, c.name, c.url, c.avatar_url, c.created_at, c.last_synced_at,
       COALESCE(SUM(CASE WHEN v.watched_at IS NULL THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN v.watched_at IS NOT NULL THEN 1 ELSE 0 END), 0)
FROM channels c
LEFT JOIN videos v ON v.channel_id = c.id
GROUP BY c.id
ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Channel
	for rows.Next() {
		ch, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanChannel(row scanner) (model.Channel, error) {
	var ch model.Channel
	var created int64
	var synced sql.NullInt64
	err := row.Scan(&ch.ID, &ch.Name, &ch.URL, &ch.AvatarURL, &created, &synced, &ch.UnwatchedCount, &ch.WatchedCount)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Channel{}, ErrNotFound
	}
	if err != nil {
		return model.Channel{}, err
	}
	ch.CreatedAt = time.Unix(created, 0)
	ch.LastSyncedAt = timePtr(synced)
	return ch, nil
}

func (s *Store) DeleteChannel(id int64) error {
	res, err := s.db.Exec("DELETE FROM channels WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetLastSynced(id int64, t time.Time) error {
	_, err := s.db.Exec("UPDATE channels SET last_synced_at = ? WHERE id = ?", t.Unix(), id)
	return err
}

func (s *Store) SetChannelAvatar(id int64, url string) error {
	_, err := s.db.Exec("UPDATE channels SET avatar_url = ? WHERE id = ?", url, id)
	return err
}

func (s *Store) KnownIDs(channelID int64) (map[string]bool, error) {
	rows, err := s.db.Query("SELECT youtube_id FROM videos WHERE channel_id = ?", channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func (s *Store) ShiftPositions(channelID int64, delta int) error {
	if delta == 0 {
		return nil
	}
	_, err := s.db.Exec("UPDATE videos SET position = position + ? WHERE channel_id = ?", delta, channelID)
	return err
}

func (s *Store) UpsertVideos(channelID int64, videos []model.Video) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
INSERT INTO videos (channel_id, youtube_id, title, position, published_at, duration, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(channel_id, youtube_id) DO UPDATE SET
	title = excluded.title,
	position = excluded.position,
	published_at = CASE WHEN excluded.published_at > 0 THEN excluded.published_at ELSE videos.published_at END,
	duration = excluded.duration`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	now := time.Now().Unix()
	for i, v := range videos {
		pub := v.PublishedAt.Unix()
		if pub <= 0 {
			pub = 0
		}
		if _, err := stmt.Exec(channelID, v.YouTubeID, v.Title, i+1, pub, v.Duration, now); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(videos), nil
}

func (s *Store) ListVideos(q model.VideoQuery) ([]model.Video, error) {
	var conds []string
	var args []any
	if q.ChannelID != nil {
		conds = append(conds, "v.channel_id = ?")
		args = append(args, *q.ChannelID)
	}
	if q.Watched != nil {
		if *q.Watched {
			conds = append(conds, "v.watched_at IS NOT NULL")
		} else {
			conds = append(conds, "v.watched_at IS NULL")
		}
	}
	if q.Search != "" {
		conds = append(conds, "instr(lower(v.title), lower(?)) > 0")
		args = append(args, q.Search)
	}
	query := `
SELECT v.id, v.channel_id, v.youtube_id, v.title, v.position, v.published_at, v.duration,
       v.thumbnail_path, v.watched_at, v.created_at, c.name
FROM videos v
JOIN channels c ON c.id = v.channel_id`
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY CASE WHEN v.position = 0 THEN 1 ELSE 0 END, v.position ASC, v.published_at DESC, v.id DESC"
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Video
	for rows.Next() {
		var v model.Video
		var pub, created int64
		var watched sql.NullInt64
		var channelName string
		if err := rows.Scan(&v.ID, &v.ChannelID, &v.YouTubeID, &v.Title, &v.Position, &pub, &v.Duration,
			&v.ThumbnailPath, &watched, &created, &channelName); err != nil {
			return nil, err
		}
		if pub > 0 {
			v.PublishedAt = time.Unix(pub, 0)
		}
		v.CreatedAt = time.Unix(created, 0)
		v.WatchedAt = timePtr(watched)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) SetWatched(id int64, watched bool) error {
	var val any
	if watched {
		val = time.Now().Unix()
	}
	_, err := s.db.Exec("UPDATE videos SET watched_at = ? WHERE id = ?", val, id)
	return err
}

func (s *Store) GetSetting(key, fallback string) (string, error) {
	var val string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	return val, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
