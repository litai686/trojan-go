package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

func (a *App) handleOverview(w http.ResponseWriter, r *http.Request) {
	cfg, _ := a.store.Config()
	clients, _ := a.store.Clients()
	var traffic int64
	online := 0
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if statuses, err := a.core.ListStatuses(ctx); err == nil {
		for _, c := range clients {
			if st := statuses[c.Hash]; st != nil && st.IpCurrent > 0 {
				online++
			}
		}
	}
	cancel()
	for _, c := range clients {
		traffic += c.Download + c.Upload
	}
	health := []string{}
	if _, ok, _ := a.store.ActiveCertificate(); !ok {
		health = append(health, "尚未导入证书，核心处于 waiting_cert")
	}
	if len(clients) == 0 {
		health = append(health, "没有任何客户端用户")
	}
	shared.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"local_addr": cfg.LocalAddr,
		"local_port": cfg.LocalPort,
		"users":      len(clients),
		"online":     online,
		"traffic":    traffic,
		"health":     health,
	})
}

func (a *App) handleRuntime(w http.ResponseWriter, r *http.Request) {
	shared.WriteJSON(w, http.StatusOK, a.core.State())
}

func (a *App) handleRuntimeAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var err error
	switch strings.TrimPrefix(r.URL.Path, "/api/v1/runtime/") {
	case "start":
		_, err = a.core.Start()
	case "stop":
		a.core.Stop()
	case "restart":
		_, err = a.core.Restart()
	default:
		shared.WriteError(w, http.StatusNotFound, "unknown runtime action")
		return
	}
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	shared.WriteJSON(w, http.StatusOK, a.core.State())
}

func (a *App) handleClients(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items, err := a.store.Clients()
		if err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		statuses, _ := a.core.ListStatuses(ctx)
		cancel()
		for i := range items {
			if st := statuses[items[i].Hash]; st != nil {
				items[i].Online = st.IpCurrent > 0
				items[i].IPCurrent = int(st.IpCurrent)
				items[i].IPLimit = int(st.IpLimit)
				items[i].IPList = st.IpList
				if st.SpeedCurrent != nil {
					items[i].SpeedDown = st.SpeedCurrent.DownloadSpeed
					items[i].SpeedUp = st.SpeedCurrent.UploadSpeed
				}
				if st.SpeedLimit != nil {
					items[i].SpeedLimitDown = st.SpeedLimit.DownloadSpeed
					items[i].SpeedLimitUp = st.SpeedLimit.UploadSpeed
				}
			}
		}
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"coreRunning": a.core.State().Status == "running", "items": items})
	case http.MethodPost:
		var in shared.ClientInput
		if err := shared.ReadJSON(r, &in, 1<<20); err != nil {
			shared.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		c, password, err := a.store.CreateClient(in)
		if err != nil {
			shared.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		_ = a.core.AddUser(c)
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"client": c, "password": password})
	default:
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *App) handleClientAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/clients/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		shared.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	hash := parts[0]
	if len(parts) == 2 && parts[1] == "reset" && r.Method == http.MethodPost {
		if err := a.store.ResetClient(hash); err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = a.core.ResetUser(hash)
		shared.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	switch r.Method {
	case http.MethodPut:
		var in shared.ClientInput
		if err := shared.ReadJSON(r, &in, 1<<20); err != nil {
			shared.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		newHash, err := a.store.UpdateClient(hash, in)
		if err != nil {
			shared.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if newHash != hash {
			_ = a.core.ChangeUser(hash, newHash)
		} else {
			_ = a.core.ModifyUser(hash, in.IPLimit, in.SpeedLimitUp, in.SpeedLimitDown)
		}
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "hash": newHash})
	case http.MethodDelete:
		if err := a.store.DeleteClient(hash); err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = a.core.DeleteUser(hash)
		shared.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *App) handleCerts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		certs, active, err := a.store.Certificates()
		if err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		now := time.Now().Unix()
		items := make([]shared.CertificateSummary, 0, len(certs))
		for _, c := range certs {
			items = append(items, shared.CertificateSummary{
				ID: c.ID, Name: c.Name, NotAfter: c.NotAfter, SANs: c.SANs, CreatedAt: c.CreatedAt,
				Active: active == c.ID, Expiring: c.NotAfter > 0 && c.NotAfter-now < 30*24*3600,
			})
		}
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"activeId": active, "items": items})
	case http.MethodPost:
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			shared.WriteError(w, http.StatusBadRequest, "无效上传")
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		certPEM := r.FormValue("cert_pem")
		keyPEM := r.FormValue("key_pem")
		pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
		if err != nil {
			shared.WriteError(w, http.StatusBadRequest, "证书与私钥不匹配")
			return
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			shared.WriteError(w, http.StatusBadRequest, "无法解析证书")
			return
		}
		if time.Now().After(leaf.NotAfter) {
			shared.WriteError(w, http.StatusBadRequest, "证书已过期")
			return
		}
		if name == "" {
			name = leaf.Subject.CommonName
		}
		if name == "" {
			name = "certificate"
		}
		c, err := a.store.AddCertificate(name, certPEM, keyPEM, leaf.NotAfter.Unix(), leaf.DNSNames)
		if err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		shared.WriteJSON(w, http.StatusOK, c)
	default:
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *App) handleCertAction(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/certs/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		shared.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	id := parts[0]
	if len(parts) == 2 && parts[1] == "cert" && r.Method == http.MethodGet {
		active, ok, err := a.store.ActiveCertificate()
		if err != nil || !ok || active.ID != id {
			shared.WriteError(w, http.StatusNotFound, "证书不存在")
			return
		}
		w.Header().Set("Content-Type", "application/x-pem-file")
		_, _ = w.Write([]byte(active.CertPEM))
		return
	}
	if len(parts) == 2 && parts[1] == "apply" && r.Method == http.MethodPost {
		if err := a.store.ApplyCertificate(id); err != nil {
			shared.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		_, _ = a.core.Restart()
		shared.WriteJSON(w, http.StatusOK, a.core.State())
		return
	}
	if r.Method == http.MethodDelete {
		if err := a.store.DeleteCertificate(id); err != nil {
			shared.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		shared.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	shared.WriteError(w, http.StatusNotFound, "not found")
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := a.store.Config()
		if err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"config": cfg})
	case http.MethodPut:
		var cfg shared.ServerConfig
		if err := shared.ReadJSON(r, &cfg, 1<<20); err != nil {
			shared.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if cfg.LocalPort < 1 || cfg.LocalPort > 65535 || cfg.RemotePort < 1 || cfg.RemotePort > 65535 {
			shared.WriteError(w, http.StatusBadRequest, "端口必须在 1-65535 之间")
			return
		}
		if cfg.LogLevel < 0 || cfg.LogLevel > 5 {
			shared.WriteError(w, http.StatusBadRequest, "日志级别必须在 0-5")
			return
		}
		if len(cfg.ALPN) == 0 {
			cfg.ALPN = []string{"http/1.1"}
		}
		if cfg.LogRetentionDays <= 0 {
			cfg.LogRetentionDays = 1
		}
		if err := a.store.SaveConfig(cfg); err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = a.logs.SetRetention(cfg.LogRetentionDays)
		shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "needRestart": true})
	default:
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *App) handleSettingsAction(w http.ResponseWriter, r *http.Request) {
	if strings.TrimPrefix(r.URL.Path, "/api/v1/settings/") != "reset" || r.Method != http.MethodPost {
		shared.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	cfg := shared.DefaultServerConfig()
	if err := a.store.SaveConfig(cfg); err != nil {
		shared.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = a.logs.SetRetention(cfg.LogRetentionDays)
	shared.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *App) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	from, _ := strconv.ParseInt(q.Get("from"), 10, 64)
	to, _ := strconv.ParseInt(q.Get("to"), 10, 64)
	items, next, err := a.logs.Query(since, limit, q.Get("level"), q.Get("q"), from, to)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]interface{}{"items": items, "nextId": next})
}

func (a *App) handleLogsAction(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimPrefix(r.URL.Path, "/api/v1/logs/") {
	case "clear":
		if r.Method != http.MethodPost {
			shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if err := a.logs.Clear(); err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		a.hub.Broadcast("runtime:cleared", nil)
		shared.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "download":
		items, _, err := a.logs.Query(0, 2000, "", "", 0, 0)
		if err != nil {
			shared.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		for _, e := range items {
			_, _ = fmt.Fprintf(w, "%s [%s] %s\n", time.UnixMilli(e.TS).Format(time.RFC3339), e.Level, e.Text)
		}
	default:
		shared.WriteError(w, http.StatusNotFound, "not found")
	}
}

func (a *App) handleTokenRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		shared.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	token, err := a.auth.Rotate()
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]string{"token": token})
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
