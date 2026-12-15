package internal

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/p4gefau1t/trojan-go/common"
)

const (
	MetaToken      = "web_token"
	MetaSession    = "session_key"
	MetaSchema     = "schema_version"
	MetaActiveCert = "active_cert_id"
	MetaBootstrap  = "bootstrap_user_created"

	MetaAutoStartMigrated = "auto_start_default_migrated"
)

const serverSchema = `
CREATE TABLE IF NOT EXISTS server_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS certificates (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  cert_pem TEXT NOT NULL,
  key_pem TEXT NOT NULL,
  not_after INTEGER NOT NULL,
  sans_json TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS web_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS web_sessions (
  token_hash TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT NOT NULL,
  password TEXT NOT NULL,
  quota INTEGER NOT NULL DEFAULT 0,
  download INTEGER NOT NULL DEFAULT 0,
  upload INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS users_password ON users(password);
CREATE TABLE IF NOT EXISTS web_clients (
  hash TEXT PRIMARY KEY,
  username TEXT NOT NULL,
  quota INTEGER NOT NULL DEFAULT -1,
  ip_limit INTEGER NOT NULL DEFAULT 0,
  speed_limit_up INTEGER NOT NULL DEFAULT 0,
  speed_limit_down INTEGER NOT NULL DEFAULT 0,
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  level TEXT NOT NULL,
  stream TEXT NOT NULL,
  source TEXT NOT NULL,
  text TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS logs_ts ON logs(ts);
`

const clientSchema = `
CREATE TABLE IF NOT EXISTS client_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS profiles (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  config_json TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS web_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS web_sessions (
  token_hash TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  level TEXT NOT NULL,
  stream TEXT NOT NULL,
  source TEXT NOT NULL,
  text TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS logs_ts ON logs(ts);
`

type InitResult struct {
	Token              string
	TokenGenerated     bool
	BootstrapPassword  string
	BootstrapGenerated bool
}

func OpenDB(path string) (*sql.DB, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA auto_vacuum = INCREMENTAL;",
		"PRAGMA foreign_keys = ON;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	_ = os.Chmod(path, 0o600)
	return db, nil
}

// OpenDBReadOnly opens an existing database without changing journal mode or
// schema, so a control command can read the management token while the daemon
// keeps the writable connection open.
func OpenDBReadOnly(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA query_only = ON;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	return db, nil
}

func InitServerDB(db *sql.DB) (*InitResult, error) {
	if _, err := db.Exec(serverSchema); err != nil {
		return nil, err
	}
	res := &InitResult{}
	if err := ensureServerConfig(db); err != nil {
		return nil, err
	}
	token, generated, err := ensureMeta(db, MetaToken, 32)
	if err != nil {
		return nil, err
	}
	res.Token, res.TokenGenerated = token, generated
	if _, _, err := ensureMeta(db, MetaSession, 32); err != nil {
		return nil, err
	}
	if _, _, err := ensureMeta(db, MetaSchema, 0); err != nil {
		return nil, err
	}
	password, bootstrapped, err := ensureBootstrapUser(db)
	if err != nil {
		return nil, err
	}
	res.BootstrapPassword, res.BootstrapGenerated = password, bootstrapped
	return res, nil
}

func InitClientDB(db *sql.DB) (*InitResult, error) {
	if _, err := db.Exec(clientSchema); err != nil {
		return nil, err
	}
	res := &InitResult{}
	if err := ensureClientConfig(db); err != nil {
		return nil, err
	}
	if err := enableDefaultAutoStart(db); err != nil {
		return nil, err
	}
	token, generated, err := ensureMeta(db, MetaToken, 32)
	if err != nil {
		return nil, err
	}
	res.Token, res.TokenGenerated = token, generated
	if _, _, err := ensureMeta(db, MetaSession, 32); err != nil {
		return nil, err
	}
	if _, _, err := ensureMeta(db, MetaSchema, 0); err != nil {
		return nil, err
	}
	return res, nil
}

func ensureServerConfig(db *sql.DB) error {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM server_config").Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	data, err := json.Marshal(DefaultServerConfig())
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO server_config(id,json,updated_at) VALUES(1,?,?)", string(data), time.Now().UnixMilli())
	return err
}

func ensureClientConfig(db *sql.DB) error {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM client_config").Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	data, err := json.Marshal(DefaultSettings())
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO client_config(id,json,updated_at) VALUES(1,?,?)", string(data), time.Now().UnixMilli())
	return err
}

func enableDefaultAutoStart(db *sql.DB) error {
	if _, err := GetMeta(db, MetaAutoStartMigrated); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	settings, err := LoadSettings(db)
	if err != nil {
		return err
	}
	settings.AutoStart = true
	if _, err := SaveSettings(db, settings); err != nil {
		return err
	}
	return SetMeta(db, MetaAutoStartMigrated, "1")
}

func ensureMeta(db *sql.DB, key string, size int) (string, bool, error) {
	var value string
	err := db.QueryRow("SELECT value FROM web_meta WHERE key=?", key).Scan(&value)
	if err == nil && value != "" {
		return value, false, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	value, err = RandomToken(size)
	if err != nil {
		return "", false, err
	}
	_, err = db.Exec("INSERT INTO web_meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return value, true, err
}

func ensureBootstrapUser(db *sql.DB) (string, bool, error) {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&n); err != nil {
		return "", false, err
	}
	var created string
	_ = db.QueryRow("SELECT value FROM web_meta WHERE key=?", MetaBootstrap).Scan(&created)
	if n > 0 {
		if created == "" {
			_, _ = db.Exec("INSERT OR REPLACE INTO web_meta(key,value) VALUES(?,?)", MetaBootstrap, "1")
		}
		return "", false, nil
	}
	if created != "" {
		return "", false, nil
	}
	password, err := RandomPassword(24)
	if err != nil {
		return "", false, err
	}
	hash := common.SHA224String(password)
	now := time.Now().UnixMilli()
	tx, err := db.Begin()
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO users(username,password,quota,download,upload) VALUES(?,?,?,0,0)", "default", hash, -1); err != nil {
		return "", false, err
	}
	if _, err := tx.Exec(`INSERT INTO web_clients(hash,username,quota,ip_limit,speed_limit_up,speed_limit_down,note,created_at,updated_at)
		VALUES(?,?,?,0,0,0,'',?,?)`, hash, "default", -1, now, now); err != nil {
		return "", false, err
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO web_meta(key,value) VALUES(?,?)", MetaBootstrap, "1"); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return password, true, nil
}

func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func RandomPassword(n int) (string, error) {
	if n < 8 {
		n = 8
	}
	raw := make([]byte, (n*3)/4+1)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	s := base64.RawURLEncoding.EncodeToString(raw)
	if len(s) > n {
		s = s[:n]
	}
	return s, nil
}

func GetMeta(db *sql.DB, key string) (string, error) {
	var v string
	err := db.QueryRow("SELECT value FROM web_meta WHERE key=?", key).Scan(&v)
	return v, err
}

func SetMeta(db *sql.DB, key, value string) error {
	_, err := db.Exec("INSERT INTO web_meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		LocalAddr:        "0.0.0.0",
		LocalPort:        443,
		RemoteAddr:       "127.0.0.1",
		RemotePort:       80,
		DisableHTTPCheck: true,
		LogLevel:         1,
		LogRetentionDays: 7,
		ALPN:             []string{"http/1.1"},
	}
}

var defaultDirectSites = []string{
	"domain:baidu.com", "domain:bdstatic.com", "domain:qq.com", "domain:gtimg.com",
	"domain:tencent.com", "domain:taobao.com", "domain:tmall.com", "domain:alicdn.com",
	"domain:alipay.com", "domain:aliyun.com", "domain:jd.com", "domain:163.com",
	"domain:126.net", "domain:weibo.com", "domain:sina.com.cn",
}

func DefaultSettings() Settings {
	return Settings{
		AutoStart:        true,
		AutoCheckUpdate:  true,
		MaxLogLines:      2000,
		Theme:            "system",
		UpdateChannel:    "stable",
		UpdateRepository: "litai686/trojan-go",
		DirectSites:      append([]string(nil), defaultDirectSites...),
		LogRetentionDays: 7,
	}
}

func NormalizeSettings(s Settings) Settings {
	if s.DirectSites == nil {
		s.DirectSites = append([]string(nil), defaultDirectSites...)
	}
	if s.MaxLogLines < 100 || s.MaxLogLines > 20000 {
		s.MaxLogLines = 2000
	}
	if s.Theme != "light" && s.Theme != "dark" {
		s.Theme = "system"
	}
	if s.UpdateChannel != "prerelease" {
		s.UpdateChannel = "stable"
	}
	if s.UpdateRepository == "" {
		s.UpdateRepository = "litai686/trojan-go"
	}
	if s.LogRetentionDays <= 0 {
		s.LogRetentionDays = 7
	}
	return s
}

func LoadServerConfig(db *sql.DB) (ServerConfig, error) {
	var raw string
	if err := db.QueryRow("SELECT json FROM server_config WHERE id=1").Scan(&raw); err != nil {
		return ServerConfig{}, err
	}
	cfg := DefaultServerConfig()
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return cfg, err
	}
	if cfg.LogRetentionDays <= 0 {
		cfg.LogRetentionDays = 7
	}
	if len(cfg.ALPN) == 0 {
		cfg.ALPN = []string{"http/1.1"}
	}
	return cfg, nil
}

func SaveServerConfig(db *sql.DB, cfg ServerConfig) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO server_config(id,json,updated_at) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET json=excluded.json,updated_at=excluded.updated_at", string(data), time.Now().UnixMilli())
	return err
}

func LoadSettings(db *sql.DB) (Settings, error) {
	var raw string
	if err := db.QueryRow("SELECT json FROM client_config WHERE id=1").Scan(&raw); err != nil {
		return Settings{}, err
	}
	var s Settings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return NormalizeSettings(DefaultSettings()), err
	}
	return NormalizeSettings(s), nil
}

func SaveSettings(db *sql.DB, s Settings) (Settings, error) {
	s = NormalizeSettings(s)
	data, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	_, err = db.Exec("INSERT INTO client_config(id,json,updated_at) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET json=excluded.json,updated_at=excluded.updated_at", string(data), time.Now().UnixMilli())
	return s, err
}

func NormalizeHost(addr string) string {
	return strings.TrimSpace(addr)
}
