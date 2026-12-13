package internal

import (
	"database/sql"
	"regexp"
	"strings"
	"sync"
	"time"
)

type LogStore struct {
	db     *sql.DB
	queue  chan LogEntry
	done   chan struct{}
	once   sync.Once
	wg     sync.WaitGroup
}

func NewLogStore(db *sql.DB) *LogStore {
	s := &LogStore{
		db:    db,
		queue: make(chan LogEntry, 2048),
		done:  make(chan struct{}),
	}
	s.wg.Add(1)
	go s.writer()
	return s
}

func (s *LogStore) Add(level, stream, source, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	entry := LogEntry{TS: time.Now().UnixMilli(), Level: level, Stream: stream, Source: source, Text: text}
	select {
	case s.queue <- entry:
	default:
		// Never block the core process pipe.
	}
}

func (s *LogStore) writer() {
	defer s.wg.Done()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	batch := make([]LogEntry, 0, 128)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		tx, err := s.db.Begin()
		if err != nil {
			batch = batch[:0]
			return
		}
		stmt, err := tx.Prepare("INSERT INTO logs(ts,level,stream,source,text) VALUES(?,?,?,?,?)")
		if err == nil {
			for _, e := range batch {
				_, _ = stmt.Exec(e.TS, e.Level, e.Stream, e.Source, e.Text)
			}
			_ = stmt.Close()
		}
		_ = tx.Commit()
		batch = batch[:0]
	}
	for {
		select {
		case e := <-s.queue:
			batch = append(batch, e)
			if len(batch) >= 128 {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-s.done:
			for {
				select {
				case e := <-s.queue:
					batch = append(batch, e)
					if len(batch) >= 128 {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

func (s *LogStore) Close() {
	s.once.Do(func() {
		close(s.done)
		s.wg.Wait()
	})
}

func (s *LogStore) Query(since int64, limit int, level, q string, from, to int64) ([]LogEntry, int64, error) {
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	where := []string{"id > ?"}
	args := []interface{}{since}
	if level != "" {
		where = append(where, "level = ?")
		args = append(args, strings.ToUpper(level))
	}
	if q != "" {
		where = append(where, "text LIKE ?")
		args = append(args, "%"+q+"%")
	}
	if from > 0 {
		where = append(where, "ts >= ?")
		args = append(args, from)
	}
	if to > 0 {
		where = append(where, "ts <= ?")
		args = append(args, to)
	}
	query := "SELECT id,ts,level,stream,source,text FROM logs WHERE " + strings.Join(where, " AND ") + " ORDER BY id ASC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, since, err
	}
	defer rows.Close()
	out := make([]LogEntry, 0, limit)
	var next int64 = since
	for rows.Next() {
		var e LogEntry
		if err := rows.Scan(&e.ID, &e.TS, &e.Level, &e.Stream, &e.Source, &e.Text); err != nil {
			return nil, since, err
		}
		out = append(out, e)
		next = e.ID
	}
	return out, next, rows.Err()
}

func (s *LogStore) Clear() error {
	_, err := s.db.Exec("DELETE FROM logs")
	return err
}

func (s *LogStore) Cleanup(days int) error {
	if days <= 0 {
		days = 7
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	if _, err := s.db.Exec("DELETE FROM logs WHERE ts < ?", cutoff); err != nil {
		return err
	}
	_, _ = s.db.Exec("PRAGMA incremental_vacuum")
	return nil
}

func (s *LogStore) StartRetention(days int) {
	if days <= 0 {
		days = 7
	}
	_ = s.Cleanup(days)
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_ = s.Cleanup(days)
			case <-s.done:
				return
			}
		}
	}()
}

var (
	ansiPattern  = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	levelPattern = regexp.MustCompile(`^\s*\[(TRACE|DEBUG|INFO|WARN|ERROR|FATAL)\]\s*(?:\d{4}/\d{2}/\d{2}\s+\d{2}:\d{2}:\d{2}\s*)?(.*)$`)
)

func ParseLogLine(raw string) (level, text string) {
	raw = strings.TrimSpace(strings.TrimSuffix(ansiPattern.ReplaceAllString(raw, ""), "\r"))
	if m := levelPattern.FindStringSubmatch(raw); m != nil {
		return m[1], strings.TrimSpace(m[2])
	}
	return "INFO", raw
}
