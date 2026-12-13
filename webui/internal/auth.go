package internal

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	cookieVersion = "v1"
	cookieTTL     = 12 * time.Hour
)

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
	return SetMeta(a.DB, MetaToken, value)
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
	if err := SetMeta(a.DB, MetaToken, token); err != nil {
		return "", err
	}
	if err := SetMeta(a.DB, MetaSession, session); err != nil {
		return "", err
	}
	return token, nil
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
	if err := a.setCookie(w, r); err != nil {
		WriteError(w, http.StatusInternalServerError, "创建会话失败")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:   a.Cookie,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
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
	if _, ok := a.parseCookie(c.Value); !ok {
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
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return errors.New("origin mismatch")
		}
	}
	return nil
}

func (a *Auth) setCookie(w http.ResponseWriter, r *http.Request) error {
	key, err := GetMeta(a.DB, MetaSession)
	if err != nil || key == "" {
		return errors.New("session key missing")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	exp := time.Now().Add(cookieTTL).Unix()
	nonceText := base64.RawURLEncoding.EncodeToString(nonce)
	payload := strings.Join([]string{cookieVersion, strconv.FormatInt(exp, 10), nonceText}, ".")
	sig := sign(key, payload)
	http.SetCookie(w, &http.Cookie{
		Name:     a.Cookie,
		Value:    payload + "." + sig,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   requestIsSecure(r),
		MaxAge:   int(cookieTTL.Seconds()),
	})
	return nil
}

func (a *Auth) parseCookie(value string) (int64, bool) {
	parts := strings.Split(value, ".")
	if len(parts) != 4 || parts[0] != cookieVersion {
		return 0, false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return 0, false
	}
	key, err := GetMeta(a.DB, MetaSession)
	if err != nil || key == "" {
		return 0, false
	}
	expected := sign(key, strings.Join(parts[:3], "."))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(parts[3])) != 1 {
		return 0, false
	}
	return exp, true
}

func sign(key, payload string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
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
