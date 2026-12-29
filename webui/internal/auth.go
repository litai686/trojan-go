package internal

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const sessionCookieMaxAge = 10 * 365 * 24 * 60 * 60

type Auth struct {
	DB     *sql.DB
	Mode   string
	Cookie string

	mu       sync.Mutex
	failures map[string]*loginFailure
}

type loginFailure struct {
	count int
	until time.Time
	first time.Time
}

func NewAuth(db *sql.DB, mode string) *Auth {
	return &Auth{
		DB:       db,
		Mode:     mode,
		Cookie:   "tg_" + mode + "_session",
		failures: make(map[string]*loginFailure),
	}
}

func (a *Auth) Token() (string, error) {
	return GetMeta(a.DB, MetaToken)
}

func (a *Auth) SetToken(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("token 不能为空")
	}
	current, err := a.Token()
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := SetMeta(a.DB, MetaToken, value); err != nil {
		return err
	}
	if current == value {
		return nil
	}
	return a.clearSessions()
}

func (a *Auth) Rotate() (string, error) {
	token, err := RandomToken(32)
	if err != nil {
		return "", err
	}
	session, err := RandomToken(32)
	if err != nil {
		return "", err
	}
	tx, err := a.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO web_meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", MetaToken, token); err != nil {
		return "", err
	}
	if _, err := tx.Exec("INSERT INTO web_meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", MetaSession, session); err != nil {
		return "", err
	}
	if _, err := tx.Exec("DELETE FROM web_sessions"); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

func (a *Auth) clearSessions() error {
	_, err := a.DB.Exec("DELETE FROM web_sessions")
	return err
}

func (a *Auth) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ip := RemoteIP(r)
	if a.blocked(ip) {
		WriteError(w, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := ReadJSON(r, &req, 4096); err != nil {
		WriteError(w, http.StatusBadRequest, "无效请求")
		return
	}
	expected, err := a.Token()
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "读取 token 失败")
		return
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Token)), []byte(expected)) != 1 {
		a.recordFailure(ip)
		WriteError(w, http.StatusUnauthorized, "token 不正确")
		return
	}
	a.clearFailure(ip)
	if err := a.createSession(w, r); err != nil {
		WriteError(w, http.StatusInternalServerError, "创建会话失败")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(a.Cookie); err == nil && c.Value != "" {
		_, _ = a.DB.Exec("DELETE FROM web_sessions WHERE token_hash=?", hashSession(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     a.Cookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   requestIsSecure(r),
	})
	WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) Session(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]bool{"authenticated": a.Authenticate(r)})
}

func (a *Auth) Authenticate(r *http.Request) bool {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		expected, err := a.Token()
		if err == nil && subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
			return true
		}
	}
	c, err := r.Cookie(a.Cookie)
	if err != nil || c.Value == "" {
		return false
	}
	var exists int
	if err := a.DB.QueryRow("SELECT 1 FROM web_sessions WHERE token_hash=?", hashSession(c.Value)).Scan(&exists); err != nil {
		return false
	}
	return true
}

func (a *Auth) CSRF(r *http.Request) error {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return nil
	}
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return nil
	}
	if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		return errors.New("missing X-Requested-With")
	}
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "multipart/form-data") {
		return errors.New("unsupported content type")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !originAllowed(u.Host, r) {
			return errors.New("origin mismatch")
		}
	}
	return nil
}

func originAllowed(originHost string, r *http.Request) bool {
	candidates := []string{r.Host}
	if isLoopback(r.RemoteAddr) {
		if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
			if i := strings.IndexByte(forwarded, ','); i >= 0 {
				forwarded = forwarded[:i]
			}
			if host := strings.TrimSpace(forwarded); host != "" {
				candidates = append(candidates, host)
			}
		}
	}
	for _, host := range candidates {
		if hostEquivalent(originHost, host) {
			return true
		}
	}
	return false
}

func hostEquivalent(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	aHost, aPort := splitHostPortLoose(a)
	bHost, bPort := splitHostPortLoose(b)
	if !strings.EqualFold(aHost, bHost) {
		return false
	}
	if aPort == "" || bPort == "" {
		return true
	}
	return aPort == bPort
}

func splitHostPortLoose(host string) (string, string) {
	if h, p, err := net.SplitHostPort(host); err == nil {
		return strings.Trim(h, "[]"), p
	}
	return strings.Trim(host, "[]"), ""
}

func (a *Auth) createSession(w http.ResponseWriter, r *http.Request) error {
	id, err := RandomToken(32)
	if err != nil {
		return err
	}
	if _, err := a.DB.Exec("INSERT INTO web_sessions(token_hash,created_at) VALUES(?,?)", hashSession(id), time.Now().UnixMilli()); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     a.Cookie,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   requestIsSecure(r),
		MaxAge:   sessionCookieMaxAge,
	})
	return nil
}

func hashSession(id string) string {
	sum := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func requestIsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if r.Header.Get("X-Forwarded-Proto") == "https" && isLoopback(r.RemoteAddr) {
		return true
	}
	return false
}

func isLoopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func RemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *Auth) blocked(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.failures[ip]
	if !ok {
		return false
	}
	if time.Now().After(f.until) {
		delete(a.failures, ip)
		return false
	}
	return f.count >= 10
}

func (a *Auth) recordFailure(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	f := a.failures[ip]
	if f == nil || now.Sub(f.first) > 10*time.Minute {
		f = &loginFailure{first: now, until: now.Add(10 * time.Minute)}
		a.failures[ip] = f
	}
	f.count++
	f.until = now.Add(10 * time.Minute)
}

func (a *Auth) clearFailure(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.failures, ip)
}

func SecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

func DecodeLoginRequest(r *http.Request) (string, error) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096)).Decode(&req); err != nil {
		return "", err
	}
	return req.Token, nil
}
