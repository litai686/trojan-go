package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogStoreWritesDailyFilesAndQueries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	store, err := NewLogStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("logs directory was not created: %v", err)
	}

	store.Add("INFO", "stdout", "core", "first line")
	store.Add("ERROR", "stderr", "core", "second [error] line")
	store.Add("SYSTEM", "system", "web", "third line")
	store.Close()

	path := filepath.Join(dir, time.Now().Format("2006-01-02")+".log")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("daily log file missing: %v", err)
	}
	text := string(data)
	for _, want := range []string{
		"[INFO] [core] [stdout] first line",
		"[ERROR] [core] [stderr] second [error] line",
		"[SYSTEM] [web] [system] third line",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("log file missing %q:\n%s", want, text)
		}
	}

	items, next, err := store.Query(0, 2, "", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d entries, want 2", len(items))
	}
	if items[0].Text != "second [error] line" || items[1].Text != "third line" {
		t.Fatalf("unexpected latest entries: %+v", items)
	}
	if items[0].ID != 2 || items[1].ID != 3 || next != 3 {
		t.Fatalf("unexpected ids: %d %d next %d", items[0].ID, items[1].ID, next)
	}
	if items[0].Level != "ERROR" || items[0].Source != "core" || items[0].Stream != "stderr" {
		t.Fatalf("parsed fields mismatch: %+v", items[0])
	}

	items, _, err = store.Query(0, 10, "error", "", 0, 0)
	if err != nil || len(items) != 1 || items[0].Text != "second [error] line" {
		t.Fatalf("level filter failed: %v %+v", err, items)
	}
	items, _, err = store.Query(0, 10, "", "first", 0, 0)
	if err != nil || len(items) != 1 || items[0].Text != "first line" {
		t.Fatalf("keyword filter failed: %v %+v", err, items)
	}

	items, next, err = store.Query(1, 10, "", "", 0, 0)
	if err != nil || len(items) != 2 || items[0].ID != 2 || items[1].ID != 3 || next != 3 {
		t.Fatalf("cursor query failed: %v %+v next=%d", err, items, next)
	}
	items, next, err = store.Query(1, 1, "", "", 0, 0)
	if err != nil || len(items) != 1 || items[0].ID != 2 || next != 2 {
		t.Fatalf("cursor limit failed: %v %+v next=%d", err, items, next)
	}
	items, next, err = store.Query(3, 10, "", "", 0, 0)
	if err != nil || len(items) != 0 || next != 3 {
		t.Fatalf("empty cursor query failed: %v %+v next=%d", err, items, next)
	}

	now := time.Now()
	items, _, err = store.Query(0, 10, "", "", now.Add(-time.Hour).UnixMilli(), now.Add(time.Hour).UnixMilli())
	if err != nil || len(items) != 3 {
		t.Fatalf("range query failed: %v %+v", err, items)
	}
	items, _, err = store.Query(0, 10, "", "", now.Add(time.Hour).UnixMilli(), 0)
	if err != nil || len(items) != 0 {
		t.Fatalf("future range query failed: %v %+v", err, items)
	}
}

func TestLogStoreCleanupByDayAndClear(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	store, err := NewLogStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Now()
	dayName := func(offset int) string {
		return now.AddDate(0, 0, offset).Format("2006-01-02") + ".log"
	}
	writeFile := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}

	for _, name := range []string{dayName(0), dayName(-1), dayName(-2), dayName(-3), "daemon.log"} {
		writeFile(name)
	}
	if err := store.Cleanup(0); err != nil {
		t.Fatal(err)
	}
	if !exists(dayName(0)) || !exists(dayName(-1)) {
		t.Fatal("today and yesterday logs should be kept for default 1 day retention")
	}
	if exists(dayName(-2)) || exists(dayName(-3)) {
		t.Fatal("logs older than 1 day should be removed")
	}
	if !exists("daemon.log") {
		t.Fatal("unrelated files must not be removed")
	}

	writeFile(dayName(-2))
	writeFile(dayName(-3))
	if err := store.SetRetention(2); err != nil {
		t.Fatal(err)
	}
	if !exists(dayName(-2)) {
		t.Fatal("2 day retention should keep the file from two days ago")
	}
	if exists(dayName(-3)) {
		t.Fatal("2 day retention should remove the file from three days ago")
	}
	if got := store.retentionDays(); got != 2 {
		t.Fatalf("retentionDays() = %d, want 2", got)
	}

	if err := store.Clear(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{dayName(0), dayName(-1), dayName(-2), "daemon.log"} {
		if name == "daemon.log" {
			continue
		}
		if exists(name) {
			t.Fatalf("%s should be removed by Clear", name)
		}
	}
	if !exists("daemon.log") {
		t.Fatal("Clear must not remove unrelated files")
	}
}
