package internal

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultRetentionDays = 1
	logTimeLayout        = "2006-01-02 15:04:05.000"
)

var (
	logFileNamePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.log$`)
	diskLogLinePattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3}) \[([A-Z]+)\] \[([^\]]*)\] \[([^\]]*)\] (.*)$`)
	logTextReplacer    = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	logFieldReplacer   = strings.NewReplacer("[", " ", "]", " ", "\r", " ", "\n", " ")
)

type LogStore struct {
	dir     string
	fileMu  sync.Mutex
	queue   chan LogEntry
	done    chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
	retMu   sync.RWMutex
	retDays int
	retOnce sync.Once
}

func NewLogStore(dir string) (*LogStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("日志目录不能为空")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建日志目录失败: %w", err)
	}
	s := &LogStore{
		dir:     dir,
		queue:   make(chan LogEntry, 2048),
		done:    make(chan struct{}),
		retDays: defaultRetentionDays,
	}
	s.wg.Add(1)
	go s.writer()
	return s, nil
}

func (s *LogStore) Add(level, stream, source, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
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
		_ = s.writeBatch(batch)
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

func (s *LogStore) writeBatch(batch []LogEntry) error {
	byDay := make(map[string][]LogEntry)
	days := make([]string, 0, 1)
	for _, e := range batch {
		day := time.UnixMilli(e.TS).In(time.Local).Format("2006-01-02")
		if _, ok := byDay[day]; !ok {
			days = append(days, day)
		}
		byDay[day] = append(byDay[day], e)
	}
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	var firstErr error
	for _, day := range days {
		if err := s.appendDay(day, byDay[day]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *LogStore) appendDay(day string, entries []LogEntry) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.dir, day+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(formatLogLine(e))
		b.WriteByte('\n')
	}
	_, writeErr := f.WriteString(b.String())
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func formatLogLine(e LogEntry) string {
	level := sanitizeLogField(e.Level)
	if level == "" {
		level = "INFO"
	}
	source := sanitizeLogField(e.Source)
	if source == "" {
		source = "-"
	}
	stream := sanitizeLogField(e.Stream)
	if stream == "" {
		stream = "-"
	}
	text := strings.TrimSpace(logTextReplacer.Replace(e.Text))
	return fmt.Sprintf("%s [%s] [%s] [%s] %s",
		time.UnixMilli(e.TS).In(time.Local).Format(logTimeLayout),
		strings.ToUpper(level), source, stream, text)
}

func sanitizeLogField(v string) string {
	return strings.TrimSpace(logFieldReplacer.Replace(strings.TrimSpace(v)))
}

func parseLogFileLine(raw string) (LogEntry, bool) {
	raw = strings.TrimRight(raw, "\r\n")
	if strings.TrimSpace(raw) == "" {
		return LogEntry{}, false
	}
	m := diskLogLinePattern.FindStringSubmatch(raw)
	if m == nil {
		return LogEntry{}, false
	}
	ts, err := time.ParseInLocation(logTimeLayout, m[1], time.Local)
	if err != nil {
		return LogEntry{}, false
	}
	source := m[3]
	if source == "-" {
		source = ""
	}
	stream := m[4]
	if stream == "-" {
		stream = ""
	}
	return LogEntry{TS: ts.UnixMilli(), Level: m[2], Source: source, Stream: stream, Text: m[5]}, true
}

func (s *LogStore) Close() {
	s.once.Do(func() {
		close(s.done)
		s.wg.Wait()
	})
}

func (s *LogStore) logFiles() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if logFileNamePattern.MatchString(name) {
			files = append(files, filepath.Join(s.dir, name))
		}
	}
	sort.Strings(files)
	return files, nil
}

func (s *LogStore) Query(since int64, limit int, level, q string, from, to int64) ([]LogEntry, int64, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 20000 {
		limit = 20000
	}
	level = strings.ToUpper(strings.TrimSpace(level))
	needle := strings.ToLower(strings.TrimSpace(q))
	files, err := s.logFiles()
	if err != nil {
		return nil, since, err
	}
	ring := make([]LogEntry, limit)
	count := 0
	var seq int64
	stop := false
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, since, err
		}
		reader := bufio.NewReaderSize(f, 64*1024)
		for {
			raw, readErr := reader.ReadString('\n')
			if raw != "" {
				if e, ok := parseLogFileLine(raw); ok {
					seq++
					e.ID = seq
					if e.ID > since &&
						(level == "" || e.Level == level) &&
						(needle == "" || strings.Contains(strings.ToLower(e.Text), needle)) &&
						(from <= 0 || e.TS >= from) &&
						(to <= 0 || e.TS <= to) {
						ring[count%limit] = e
						count++
						if since > 0 && count >= limit {
							stop = true
							break
						}
					}
				}
			}
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					_ = f.Close()
					return nil, since, readErr
				}
				break
			}
		}
		_ = f.Close()
		if stop {
			break
		}
	}
	if count == 0 {
		return []LogEntry{}, since, nil
	}
	n := count
	if n > limit {
		n = limit
	}
	start := (count - n) % limit
	out := make([]LogEntry, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, ring[(start+i)%limit])
	}
	return out, out[len(out)-1].ID, nil
}

func (s *LogStore) Clear() error {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	files, err := s.logFiles()
	if err != nil {
		return err
	}
	var firstErr error
	for _, path := range files {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *LogStore) Cleanup(days int) error {
	days = normalizeRetentionDays(days)
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	files, err := s.logFiles()
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	var firstErr error
	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), ".log")
		day, err := time.ParseInLocation("2006-01-02", name, time.Local)
		if err != nil {
			continue
		}
		if !day.AddDate(0, 0, 1).After(cutoff) {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func normalizeRetentionDays(days int) int {
	if days <= 0 {
		return defaultRetentionDays
	}
	return days
}

func (s *LogStore) SetRetention(days int) error {
	days = normalizeRetentionDays(days)
	s.retMu.Lock()
	s.retDays = days
	s.retMu.Unlock()
	return s.Cleanup(days)
}

func (s *LogStore) retentionDays() int {
	s.retMu.RLock()
	defer s.retMu.RUnlock()
	return normalizeRetentionDays(s.retDays)
}

func (s *LogStore) StartRetention(days int) {
	_ = s.SetRetention(days)
	s.retOnce.Do(func() {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					_ = s.Cleanup(s.retentionDays())
				case <-s.done:
					return
				}
			}
		}()
	})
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
