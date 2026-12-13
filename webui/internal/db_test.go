package internal

import (
	"path/filepath"
	"testing"
)

func TestDefaultSettingsAutoStart(t *testing.T) {
	if !DefaultSettings().AutoStart {
		t.Fatal("new client settings should enable auto start")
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
