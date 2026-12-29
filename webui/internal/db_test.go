package internal

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultSettingsAutoStart(t *testing.T) {
	if !DefaultSettings().AutoStart {
		t.Fatal("new client settings should enable auto start")
	}
}

func TestDefaultLogRetentionDays(t *testing.T) {
	if got := DefaultSettings().LogRetentionDays; got != 1 {
		t.Fatalf("client default log retention = %d, want 1", got)
	}
	if got := DefaultServerConfig().LogRetentionDays; got != 1 {
		t.Fatalf("server default log retention = %d, want 1", got)
	}
	if got := NormalizeSettings(Settings{LogRetentionDays: 0}).LogRetentionDays; got != 1 {
		t.Fatalf("normalized log retention = %d, want 1", got)
	}
}

func TestInitDBDropsLegacyLogsTable(t *testing.T) {
	tests := []struct {
		name string
		init func(*sql.DB) (*InitResult, error)
	}{
		{name: "server", init: InitServerDB},
		{name: "client", init: InitClientDB},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, err := OpenDB(filepath.Join(t.TempDir(), tt.name+".db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`CREATE TABLE logs (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				ts INTEGER NOT NULL,
				level TEXT NOT NULL,
				stream TEXT NOT NULL,
				source TEXT NOT NULL,
				text TEXT NOT NULL
			)`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO logs(ts,level,stream,source,text) VALUES(1,'INFO','stdout','core','old')"); err != nil {
				t.Fatal(err)
			}
			if _, err := tt.init(db); err != nil {
				t.Fatal(err)
			}
			var name string
			err = db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='logs'").Scan(&name)
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("legacy logs table should be dropped: name=%q err=%v", name, err)
			}
		})
	}
}

func TestInitClientDBMigratesAutoStartOnce(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := InitClientDB(db); err != nil {
		t.Fatal(err)
	}
	settings, err := LoadSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	settings.AutoStart = false
	if _, err := SaveSettings(db, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM web_meta WHERE key=?", MetaAutoStartMigrated); err != nil {
		t.Fatal(err)
	}

	if _, err := InitClientDB(db); err != nil {
		t.Fatal(err)
	}
	settings, err = LoadSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.AutoStart {
		t.Fatal("existing client settings should be migrated to auto start")
	}

	settings.AutoStart = false
	if _, err := SaveSettings(db, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := InitClientDB(db); err != nil {
		t.Fatal(err)
	}
	settings, err = LoadSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if settings.AutoStart {
		t.Fatal("explicitly disabled auto start should stay disabled")
	}
}
