package client

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/p4gefau1t/trojan-go/log"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

type App struct {
	dataDir string
	db      *sql.DB
	auth    *shared.Auth
	logs    *shared.LogStore
	hub     *shared.Hub
	store   *Store
	runtime *Runtime

	quitOnce sync.Once
	quit     chan struct{}
}

func runClient(dataDir, listen string, showToken, resetToken bool, token string, noWeb, open bool) error {
	clientDir := filepath.Join(dataDir, "client")
	if err := os.MkdirAll(clientDir, 0o700); err != nil {
		return err
	}
	db, err := shared.OpenDB(filepath.Join(clientDir, "trojan-go.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	init, err := shared.InitClientDB(db)
	if err != nil {
		return err
	}
	auth := shared.NewAuth(db, "client")
	if showToken {
		t, err := auth.Token()
		if err != nil {
			return err
		}
		fmt.Println(t)
		return nil
	}
	if resetToken {
		t, err := auth.Rotate()
		if err != nil {
			return err
		}
		fmt.Println(t)
		return nil
	}
	if token != "" {
		if err := auth.SetToken(token); err != nil {
			return err
		}
	}
	if init.TokenGenerated {
		fmt.Printf("Trojan-Go client token: %s\n", init.Token)
	}
	settings, err := shared.LoadSettings(db)
	if err != nil {
		return err
	}
	logs, err := shared.NewLogStore(filepath.Join(clientDir, "logs"))
	if err != nil {
		return err
	}
	defer logs.Close()
	app := &App{dataDir: dataDir, db: db, auth: auth, logs: logs, hub: shared.NewHub(), store: &Store{db: db}, quit: make(chan struct{})}
	app.runtime = &Runtime{app: app, state: shared.RuntimeState{Status: "stopped"}}
	logs.StartRetention(settings.LogRetentionDays)
	profiles, err := app.store.Profiles()
	if err != nil {
		return err
	}
	autoStartID := startupProfileID(settings, profiles)
	if noWeb {
		if autoStartID != "" {
			if _, err := app.runtime.Activate(autoStartID); err != nil {
				log.Error(err)
			}
		}
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		select {
		case <-sig:
		case <-app.quit:
		}
		app.runtime.Shutdown()
		return nil
	}
	mux := app.routes()
	srv := &http.Server{
		Addr:              listen,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	if open {
		go func() {
			_ = shared.OpenBrowser(ln.Addr().String())
		}()
	}
	if !strings.HasPrefix(listen, "127.0.0.1") && !strings.HasPrefix(listen, "localhost") && !strings.HasPrefix(listen, "[::1]") {
		log.Warn("management listen address is not loopback; token is the only protection")
	}
	fmt.Printf("Trojan-Go client management: http://%s/\n", listen)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Error(err)
		}
	}()
	if autoStartID != "" {
		go func() {
			if _, err := app.runtime.Activate(autoStartID); err != nil {
				log.Error(err)
			}
		}()
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
	case <-app.quit:
	}
	app.runtime.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
	return nil
}

func startupProfileID(settings shared.Settings, profiles []shared.Profile) string {
	if !settings.AutoStart || len(profiles) == 0 {
		return ""
	}
	for _, profile := range profiles {
		if profile.ID == settings.LastProfileID {
			return profile.ID
		}
	}
	return profiles[0].ID
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/login", a.auth.Login)
	mux.HandleFunc("/api/v1/auth/logout", a.auth.Logout)
	mux.HandleFunc("/api/v1/session", a.auth.Session)
	mux.HandleFunc("/api/v1/events", a.handleEvents)
	mux.HandleFunc("/api/v1/rpc", a.handleRPC)
	mux.HandleFunc("/api/v1/shutdown", a.handleShutdown)
	mux.HandleFunc("/", a.handleStatic)
	return mux
}

func (a *App) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		shared.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	if r.URL.Path == "/login" || r.URL.Path == "/login.html" {
		shared.ServeEmbedded(w, r, assetsFS, "assets", "login.html")
		return
	}
	if !a.auth.Authenticate(r) {
		shared.ServeEmbedded(w, r, assetsFS, "assets", "login.html")
		return
	}
	shared.ServeEmbedded(w, r, assetsFS, "assets", "index.html")
}

func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !a.auth.Authenticate(r) {
		shared.WriteError(w, http.StatusUnauthorized, "未登录")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		shared.WriteError(w, http.StatusInternalServerError, "stream unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	events, cancel := a.hub.Subscribe()
	defer cancel()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case e := <-events:
			data, _ := json.Marshal(e.Data)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Name, data)
			flusher.Flush()
		case <-ping.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// RequestShutdown asks the main goroutine to stop the core and the HTTP
// server. It is safe to call more than once.
func (a *App) RequestShutdown() {
	if a.quit == nil {
		return
	}
	a.quitOnce.Do(func() { close(a.quit) })
}

func (a *App) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !a.auth.Authenticate(r) {
		shared.WriteError(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := a.auth.CSRF(r); err != nil {
		shared.WriteError(w, http.StatusForbidden, err.Error())
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"status": "shutting down", "pid": os.Getpid()})
	a.RequestShutdown()
}

func (a *App) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !a.auth.Authenticate(r) {
		shared.WriteError(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := a.auth.CSRF(r); err != nil {
		shared.WriteError(w, http.StatusForbidden, err.Error())
		return
	}
	var req struct {
		Method string            `json:"method"`
		Args   []json.RawMessage `json:"args"`
	}
	if err := shared.ReadJSON(r, &req, 1<<20); err != nil {
		shared.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := a.dispatch(req.Method, req.Args)
	if err != nil {
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"error": err.Error()})
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"result": result})
}
