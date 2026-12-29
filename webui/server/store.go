package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/p4gefau1t/trojan-go/common"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

type Store struct {
	db *sql.DB
}

func (s *Store) Config() (shared.ServerConfig, error) {
	return shared.LoadServerConfig(s.db)
}

func (s *Store) SaveConfig(cfg shared.ServerConfig) error {
	return shared.SaveServerConfig(s.db, cfg)
}

func (s *Store) Clients() ([]shared.Client, error) {
	rows, err := s.db.Query(`SELECT w.hash,w.username,w.quota,w.ip_limit,w.speed_limit_up,w.speed_limit_down,w.note,u.download,u.upload
		FROM web_clients w JOIN users u ON u.password=w.hash ORDER BY w.username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []shared.Client
	for rows.Next() {
		var c shared.Client
		if err := rows.Scan(&c.Hash, &c.Username, &c.Quota, &c.IPLimit, &c.SpeedLimitUp, &c.SpeedLimitDown, &c.Note, &c.Download, &c.Upload); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CreateClient(in shared.ClientInput) (shared.Client, string, error) {
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || len(in.Username) > 64 {
		return shared.Client{}, "", errors.New("用户名长度必须为 1-64 个字符")
	}
	password := strings.TrimSpace(in.Password)
	if password == "" {
		var err error
		password, err = shared.RandomPassword(24)
		if err != nil {
			return shared.Client{}, "", err
		}
	}
	hash := common.SHA224String(password)
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return shared.Client{}, "", err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM users WHERE LOWER(username)=LOWER(?)", in.Username).Scan(&n); err != nil {
		return shared.Client{}, "", err
	}
	if n > 0 {
		return shared.Client{}, "", errors.New("用户名已存在")
	}
	if err := tx.QueryRow("SELECT COUNT(*) FROM users WHERE password=?", hash).Scan(&n); err != nil {
		return shared.Client{}, "", err
	}
	if n > 0 {
		return shared.Client{}, "", errors.New("密码已被其他客户端使用")
	}
	if _, err := tx.Exec("INSERT INTO users(username,password,quota,download,upload) VALUES(?,?,?,0,0)", in.Username, hash, in.Quota); err != nil {
		return shared.Client{}, "", err
	}
	if _, err := tx.Exec(`INSERT INTO web_clients(hash,username,quota,ip_limit,speed_limit_up,speed_limit_down,note,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, hash, in.Username, in.Quota, in.IPLimit, in.SpeedLimitUp, in.SpeedLimitDown, in.Note, now, now); err != nil {
		return shared.Client{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return shared.Client{}, "", err
	}
	return shared.Client{Hash: hash, Username: in.Username, Quota: in.Quota, IPLimit: in.IPLimit, SpeedLimitUp: in.SpeedLimitUp, SpeedLimitDown: in.SpeedLimitDown, Note: in.Note}, password, nil
}

func (s *Store) UpdateClient(hash string, in shared.ClientInput) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	name := strings.TrimSpace(in.Username)
	if name == "" {
		return "", errors.New("用户名不能为空")
	}
	newHash := hash
	if password := strings.TrimSpace(in.Password); password != "" {
		if h := common.SHA224String(password); h != hash {
			var n int
			if err := tx.QueryRow("SELECT COUNT(*) FROM users WHERE password=?", h).Scan(&n); err != nil {
				return "", err
			}
			if n > 0 {
				return "", errors.New("密码已被其他客户端使用")
			}
			newHash = h
		}
	}
	if newHash != hash {
		if _, err := tx.Exec("UPDATE users SET username=?,quota=?,password=? WHERE password=?", name, in.Quota, newHash, hash); err != nil {
			return "", err
		}
		if _, err := tx.Exec(`UPDATE web_clients SET hash=?,username=?,quota=?,ip_limit=?,speed_limit_up=?,speed_limit_down=?,note=?,updated_at=? WHERE hash=?`,
			newHash, name, in.Quota, in.IPLimit, in.SpeedLimitUp, in.SpeedLimitDown, in.Note, time.Now().UnixMilli(), hash); err != nil {
			return "", err
		}
	} else {
		if _, err := tx.Exec("UPDATE users SET username=?,quota=? WHERE password=?", name, in.Quota, hash); err != nil {
			return "", err
		}
		if _, err := tx.Exec(`UPDATE web_clients SET username=?,quota=?,ip_limit=?,speed_limit_up=?,speed_limit_down=?,note=?,updated_at=? WHERE hash=?`,
			name, in.Quota, in.IPLimit, in.SpeedLimitUp, in.SpeedLimitDown, in.Note, time.Now().UnixMilli(), hash); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return newHash, nil
}

func (s *Store) DeleteClient(hash string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _ = tx.Exec("DELETE FROM users WHERE password=?", hash)
	if _, err := tx.Exec("DELETE FROM web_clients WHERE hash=?", hash); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ResetClient(hash string) error {
	_, err := s.db.Exec("UPDATE users SET download=0,upload=0 WHERE password=?", hash)
	return err
}

func (s *Store) Certificates() ([]shared.Certificate, string, error) {
	active, _ := shared.GetMeta(s.db, shared.MetaActiveCert)
	rows, err := s.db.Query("SELECT id,name,cert_pem,key_pem,not_after,sans_json,created_at FROM certificates ORDER BY created_at DESC")
	if err != nil {
		return nil, active, err
	}
	defer rows.Close()
	var out []shared.Certificate
	for rows.Next() {
		var c shared.Certificate
		var sans string
		if err := rows.Scan(&c.ID, &c.Name, &c.CertPEM, &c.KeyPEM, &c.NotAfter, &sans, &c.CreatedAt); err != nil {
			return nil, active, err
		}
		_ = json.Unmarshal([]byte(sans), &c.SANs)
		out = append(out, c)
	}
	return out, active, rows.Err()
}

func (s *Store) ActiveCertificate() (shared.Certificate, bool, error) {
	active, err := shared.GetMeta(s.db, shared.MetaActiveCert)
	if err != nil || active == "" {
		return shared.Certificate{}, false, nil
	}
	var c shared.Certificate
	var sans string
	err = s.db.QueryRow("SELECT id,name,cert_pem,key_pem,not_after,sans_json,created_at FROM certificates WHERE id=?", active).
		Scan(&c.ID, &c.Name, &c.CertPEM, &c.KeyPEM, &c.NotAfter, &sans, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return shared.Certificate{}, false, nil
	}
	if err != nil {
		return shared.Certificate{}, false, err
	}
	_ = json.Unmarshal([]byte(sans), &c.SANs)
	return c, true, nil
}

func (s *Store) AddCertificate(name, certPEM, keyPEM string, notAfter int64, sans []string) (shared.Certificate, error) {
	id, err := shared.RandomToken(9)
	if err != nil {
		return shared.Certificate{}, err
	}
	sansJSON, _ := json.Marshal(sans)
	now := time.Now().UnixMilli()
	_, err = s.db.Exec("INSERT INTO certificates(id,name,cert_pem,key_pem,not_after,sans_json,created_at) VALUES(?,?,?,?,?,?,?)",
		id, name, certPEM, keyPEM, notAfter, string(sansJSON), now)
	if err != nil {
		return shared.Certificate{}, err
	}
	return shared.Certificate{ID: id, Name: name, CertPEM: certPEM, KeyPEM: keyPEM, NotAfter: notAfter, SANs: sans, CreatedAt: now}, nil
}

func (s *Store) ApplyCertificate(id string) error {
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM certificates WHERE id=?", id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return errors.New("证书不存在")
	}
	return shared.SetMeta(s.db, shared.MetaActiveCert, id)
}

func (s *Store) DeleteCertificate(id string) error {
	active, _ := shared.GetMeta(s.db, shared.MetaActiveCert)
	if active == id {
		return errors.New("不能删除当前激活证书")
	}
	_, err := s.db.Exec("DELETE FROM certificates WHERE id=?", id)
	return err
}
