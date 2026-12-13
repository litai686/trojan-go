package client

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

type Store struct {
	db *sql.DB
}

func (s *Store) Profiles() ([]shared.Profile, error) {
	rows, err := s.db.Query("SELECT id,name,config_json,created_at,updated_at FROM profiles ORDER BY updated_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []shared.Profile{}
	for rows.Next() {
		var p shared.Profile
		var raw string
		var created, updated int64
		if err := rows.Scan(&p.ID, &p.Name, &raw, &created, &updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &p.Config); err != nil {
			return nil, err
		}
		p.CreatedAt = time.UnixMilli(created)
		p.UpdatedAt = time.UnixMilli(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Profile(id string) (shared.Profile, error) {
	all, err := s.Profiles()
	if err != nil {
		return shared.Profile{}, err
	}
	for _, p := range all {
		if p.ID == id {
			return p, nil
		}
	}
	return shared.Profile{}, errors.New("配置不存在: " + id)
}

func (s *Store) SaveProfile(p shared.Profile) (shared.Profile, error) {
	all, err := s.Profiles()
	if err != nil {
		return p, err
	}
	if p.ID == "" {
		p.ID, err = shared.RandomToken(9)
		if err != nil {
			return p, err
		}
	}
	if err := shared.ValidateProfile(&p, all); err != nil {
		return p, err
	}
	now := time.Now()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	raw, err := json.Marshal(p.Config)
	if err != nil {
		return p, err
	}
	_, err = s.db.Exec("INSERT INTO profiles(id,name,config_json,created_at,updated_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,config_json=excluded.config_json,updated_at=excluded.updated_at",
		p.ID, p.Name, string(raw), p.CreatedAt.UnixMilli(), p.UpdatedAt.UnixMilli())
	return p, err
}

func (s *Store) DeleteProfile(id string) error {
	_, err := s.db.Exec("DELETE FROM profiles WHERE id=?", id)
	return err
}

func (s *Store) DuplicateProfile(id string) (shared.Profile, error) {
	p, err := s.Profile(id)
	if err != nil {
		return p, err
	}
	p.ID = ""
	p.Name = p.Name + " copy"
	p.CreatedAt = time.Time{}
	p.UpdatedAt = time.Time{}
	return s.SaveProfile(p)
}

func (s *Store) Settings() (shared.Settings, error) {
	return shared.LoadSettings(s.db)
}

func (s *Store) SaveSettings(v shared.Settings) (shared.Settings, error) {
	return shared.SaveSettings(s.db, v)
}
