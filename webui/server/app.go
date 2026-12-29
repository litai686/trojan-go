package server

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	service "github.com/p4gefau1t/trojan-go/api/service"
	"github.com/p4gefau1t/trojan-go/log"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
	"google.golang.org/grpc"
)

type App struct {
	dataDir string
	db      *sql.DB
	store   *Store
	auth    *shared.Auth
	logs    *shared.LogStore
	hub     *shared.Hub
	core    *Core

	quitOnce sync.Once
	quit     chan struct{}
}

type Core struct {
	app      *App
	mu       sync.Mutex
	cmd      *exec.Cmd
	starting bool
	done     chan struct{}
	conn     *grpc.ClientConn
	client   service.TrojanServerServiceClient
	state    shared.RuntimeState
}

func runServer(dataDir, listen string, showToken, resetToken bool, token string, noWeb, open bool) error {
	serverDir := filepath.Join(dataDir, "server")
	if err := os.MkdirAll(serverDir, 0o700); err != nil {
		return err
	}
	db, err := shared.OpenDB(filepath.Join(serverDir, "trojan-go.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	init, err := shared.InitServerDB(db)
	if err != nil {
		return err
	}
	auth := shared.NewAuth(db, "server")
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
		fmt.Printf("Trojan-Go server token: %s\n", init.Token)
	}
	if init.BootstrapGenerated {
		fmt.Printf("Trojan-Go bootstrap client: default / %s\n", init.BootstrapPassword)
	}
	logs, err := shared.NewLogStore(filepath.Join(serverDir, "logs"))
	if err != nil {
		return err
	}
	defer logs.Close()
	app := &App{dataDir: dataDir, db: db, store: &Store{db: db}, auth: auth, logs: logs, hub: shared.NewHub(), quit: make(chan struct{})}
	app.core = &Core{app: app, state: shared.RuntimeState{Status: "stopped"}}
	cfg, err := app.store.Config()
	if err != nil {
		return err
	}
	app.logs.StartRetention(cfg.LogRetentionDays)
	if noWeb {
		if _, err := app.core.Start(); err != nil {
			log.Error(err)
		}
		a := app
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		select {
		case <-sig:
		case <-app.quit:
		}
		a.core.Stop()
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
		app.core.Stop()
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
	fmt.Printf("Trojan-Go server management: http://%s/\n", listen)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error(err)
		}
	}()
	go func() {
		_, _ = app.core.Start()
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
	case <-app.quit:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
	app.core.Stop()
	return nil
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/login", a.auth.Login)
	mux.HandleFunc("/api/v1/auth/logout", a.auth.Logout)
	mux.HandleFunc("/api/v1/session", a.auth.Session)
	mux.HandleFunc("/api/v1/events", a.handleEvents)
	mux.HandleFunc("/api/v1/overview", a.protected(a.handleOverview))
	mux.HandleFunc("/api/v1/runtime", a.protected(a.handleRuntime))
	mux.HandleFunc("/api/v1/runtime/", a.protected(a.handleRuntimeAction))
	mux.HandleFunc("/api/v1/clients", a.protected(a.handleClients))
	mux.HandleFunc("/api/v1/clients/", a.protected(a.handleClientAction))
	mux.HandleFunc("/api/v1/certs", a.protected(a.handleCerts))
	mux.HandleFunc("/api/v1/certs/", a.protected(a.handleCertAction))
	mux.HandleFunc("/api/v1/settings", a.protected(a.handleSettings))
	mux.HandleFunc("/api/v1/settings/", a.protected(a.handleSettingsAction))
	mux.HandleFunc("/api/v1/logs", a.protected(a.handleLogs))
	mux.HandleFunc("/api/v1/logs/", a.protected(a.handleLogsAction))
	mux.HandleFunc("/api/v1/token/rotate", a.protected(a.handleTokenRotate))
	mux.HandleFunc("/api/v1/shutdown", a.protected(a.handleShutdown))
	mux.HandleFunc("/", a.handleStatic)
	return mux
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
	shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"status": "shutting down", "pid": os.Getpid()})
	a.RequestShutdown()
}

func (a *App) protected(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.auth.Authenticate(r) {
			shared.WriteError(w, http.StatusUnauthorized, "未登录")
			return
		}
		if err := a.auth.CSRF(r); err != nil {
			shared.WriteError(w, http.StatusForbidden, err.Error())
			return
		}
		fn(w, r)
	}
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

func (c *Core) State() shared.RuntimeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Core) setState(status, errMsg string) {
	c.mu.Lock()
	c.state.Status = status
	if errMsg != "" {
		c.state.LastError = errMsg
	}
	if status != "running" {
		c.state.Pid = 0
	}
	state := c.state
	c.mu.Unlock()
	c.app.hub.Broadcast("runtime:state", state)
}

func (c *Core) Start() (shared.RuntimeState, error) {
	c.mu.Lock()
	if c.cmd != nil || c.starting {
		state := c.state
		c.mu.Unlock()
		return state, nil
	}
	c.starting = true
	c.mu.Unlock()
	started := false
	defer func() {
		if !started {
			c.mu.Lock()
			c.starting = false
			c.mu.Unlock()
		}
	}()
	cfg, err := c.app.store.Config()
	if err != nil {
		c.setState("error", err.Error())
		return c.State(), err
	}
	cert, ok, err := c.app.store.ActiveCertificate()
	if err != nil {
		c.setState("error", err.Error())
		return c.State(), err
	}
	if !ok {
		c.setState("waiting_cert", "")
		return c.State(), nil
	}
	port, err := freePort()
	if err != nil {
		c.setState("error", err.Error())
		return c.State(), err
	}
	payload := map[string]interface{}{
		"run_type": cfg.LocalAddr, "local_addr": cfg.LocalAddr, "local_port": cfg.LocalPort,
		"remote_addr": cfg.RemoteAddr, "remote_port": cfg.RemotePort,
		"disable_http_check": cfg.DisableHTTPCheck, "log_level": cfg.LogLevel,
		"password": []string{}, "router": cfg.Router, "log_file": "",
		"ssl":    map[string]interface{}{"cert_pem": cert.CertPEM, "key_pem": cert.KeyPEM, "sni": cfg.SNI, "alpn": cfg.ALPN, "cert_check_rate": 0},
		"sqlite": map[string]interface{}{"enabled": true, "database": filepath.Join(c.app.dataDir, "server", "trojan-go.db"), "check_rate": 30},
		"api":    map[string]interface{}{"enabled": true, "api_addr": "127.0.0.1", "api_port": port, "ssl": map[string]bool{"enabled": false}},
	}
	payload["run_type"] = "server"
	data, _ := json.Marshal(payload)
	exe, err := os.Executable()
	if err != nil {
		c.setState("error", err.Error())
		return c.State(), err
	}
	cmd := exec.Command(exe, "-stdin-format", "json", "-stdin-suppress-hint")
	cmd.Dir = filepath.Join(c.app.dataDir, "server")
	shared.ConfigureCommand(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return c.State(), err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return c.State(), err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return c.State(), err
	}
	c.setState("starting", "")
	if err := cmd.Start(); err != nil {
		c.setState("error", err.Error())
		return c.State(), err
	}
	_, _ = stdin.Write(data)
	_ = stdin.Close()
	c.mu.Lock()
	c.cmd = cmd
	c.starting = false
	c.done = make(chan struct{})
	c.state = shared.RuntimeState{Status: "running", Pid: cmd.Process.Pid, StartedAt: time.Now().UnixMilli(), LocalAddr: fmt.Sprintf("%s:%d", cfg.LocalAddr, cfg.LocalPort)}
	done := c.done
	c.mu.Unlock()
	started = true
	c.app.hub.Broadcast("runtime:state", c.State())
	c.app.logs.Add("INFO", "system", "core", "core started")
	go c.connect(port)
	go c.readPipe(stdout, "stdout")
	go c.readPipe(stderr, "stderr")
	go func() {
		err := cmd.Wait()
		c.mu.Lock()
		c.cmd = nil
		if c.conn != nil {
			_ = c.conn.Close()
			c.conn = nil
			c.client = nil
		}
		if err != nil {
			if c.state.Status == "stopping" {
				c.state.Status = "stopped"
				c.state.LastError = ""
			} else {
				c.state.Status = "error"
				c.state.LastError = err.Error()
			}
		} else {
			c.state.Status = "stopped"
		}
		c.state.Pid = 0
		state := c.state
		c.mu.Unlock()
		c.app.hub.Broadcast("runtime:state", state)
		close(done)
	}()
	return c.State(), nil
}

func (c *Core) Stop() {
	c.mu.Lock()
	cmd := c.cmd
	done := c.done
	c.mu.Unlock()
	if cmd == nil {
		if done != nil {
			<-done
		}
		return
	}
	c.setState("stopping", "")
	_ = shared.TerminateProcess(cmd)
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = shared.ForceKillProcess(cmd)
			<-done
		}
	}
}

func (c *Core) Restart() (shared.RuntimeState, error) {
	c.Stop()
	return c.Start()
}

func (c *Core) readPipe(pipe io.ReadCloser, stream string) {
	defer pipe.Close()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		level, text := shared.ParseLogLine(scanner.Text())
		c.app.logs.Add(level, stream, "core", text)
		c.app.hub.Broadcast("runtime:log", map[string]interface{}{"lines": []shared.LogEntry{{TS: time.Now().UnixMilli(), Level: level, Stream: stream, Source: "core", Text: text}}})
	}
	if err := scanner.Err(); err != nil {
		entry := shared.LogEntry{TS: time.Now().UnixMilli(), Level: "ERROR", Stream: stream, Source: "core", Text: "读取核心日志失败: " + err.Error()}
		c.app.logs.Add(entry.Level, entry.Stream, entry.Source, entry.Text)
		c.app.hub.Broadcast("runtime:log", map[string]interface{}{"lines": []shared.LogEntry{entry}})
	}
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}
