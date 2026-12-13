package client

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

type Runtime struct {
	app      *App
	mu       sync.Mutex
	cmd      *exec.Cmd
	starting bool
	done     chan struct{}
	state    shared.RuntimeState
}

func (m *Runtime) State() shared.RuntimeState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func (m *Runtime) emit(status, errMsg string) {
	m.mu.Lock()
	m.state.Status = status
	if errMsg != "" {
		m.state.LastError = errMsg
	}
	if status != "running" {
		m.state.Pid = 0
	}
	s := m.state
	m.mu.Unlock()
	m.app.hub.Broadcast("runtime:state", s)
}

func (m *Runtime) Activate(profileID string) (shared.RuntimeState, error) {
	profile, err := m.app.store.Profile(profileID)
	if err != nil {
		m.emit("error", err.Error())
		return m.State(), err
	}
	settings, _ := m.app.store.Settings()
	cfg, err := shared.RenderConfig(profile.Config, settings.DirectSites)
	if err != nil {
		m.emit("error", err.Error())
		return m.State(), err
	}
	m.Stop()

	exe, err := os.Executable()
	if err != nil {
		m.emit("error", err.Error())
		return m.State(), err
	}

	m.mu.Lock()
	if m.cmd != nil || m.starting {
		m.mu.Unlock()
		return m.State(), errors.New("已有运行中的配置")
	}
	m.starting = true
	started := false
	defer func() {
		if !started {
			m.mu.Lock()
			m.starting = false
			m.mu.Unlock()
		}
	}()
	cmd := exec.Command(exe, "-stdin-format", "json", "-stdin-suppress-hint")
	cmd.Dir = filepath.Join(m.app.dataDir, "client")
	shared.ConfigureCommand(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Unlock()
		return m.State(), err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.mu.Unlock()
		return m.State(), err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		m.mu.Unlock()
		return m.State(), err
	}
	m.state = shared.RuntimeState{
		Status: "starting", ProfileID: profile.ID, ProfileName: profile.Name,
		LocalAddr:  net.JoinHostPort(profile.Config.LocalAddr, strconv.Itoa(profile.Config.LocalPort)),
		ServerAddr: net.JoinHostPort(profile.Config.ServerAddr, strconv.Itoa(profile.Config.ServerPort)),
		BinaryPath: os.Args[0],
	}
	m.mu.Unlock()
	m.app.hub.Broadcast("runtime:state", m.State())
	if err := cmd.Start(); err != nil {
		m.emit("error", err.Error())
		return m.State(), err
	}
	_, _ = stdin.Write(cfg)
	_ = stdin.Close()
	m.mu.Lock()
	m.cmd = cmd
	m.starting = false
	m.done = make(chan struct{})
	m.state.Status = "running"
	m.state.Pid = cmd.Process.Pid
	m.state.StartedAt = time.Now().UnixMilli()
	done := m.done
	m.mu.Unlock()
	started = true
	m.app.hub.Broadcast("runtime:state", m.State())
	m.app.logs.Add("INFO", "system", "web", "client core started")
	if s, err := m.app.store.Settings(); err == nil {
		s.LastProfileID = profile.ID
		if saved, err := m.app.store.SaveSettings(s); err == nil {
			m.app.hub.Broadcast("settings:changed", saved)
		}
	}
	go m.read(stdout, "stdout")
	go m.read(stderr, "stderr")
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		m.cmd = nil
		status := "stopped"
		msg := ""
		if err != nil {
			status = "error"
			msg = err.Error()
		}
		m.state.Status = status
		m.state.Pid = 0
		m.state.LastError = msg
		s := m.state
		m.mu.Unlock()
		m.app.hub.Broadcast("runtime:state", s)
		close(done)
	}()
	return m.State(), nil
}

func (m *Runtime) read(pipe io.ReadCloser, stream string) {
	defer pipe.Close()
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		level, text := shared.ParseLogLine(scanner.Text())
		m.app.logs.Add(level, stream, "core", text)
		m.app.hub.Broadcast("runtime:log", map[string]interface{}{"lines": []shared.LogEntry{{TS: time.Now().UnixMilli(), Level: level, Stream: stream, Source: "core", Text: text}}})
	}
	if err := scanner.Err(); err != nil {
		entry := shared.LogEntry{TS: time.Now().UnixMilli(), Level: "ERROR", Stream: stream, Source: "core", Text: "读取核心日志失败: " + err.Error()}
		m.app.logs.Add(entry.Level, entry.Stream, entry.Source, entry.Text)
		m.app.hub.Broadcast("runtime:log", map[string]interface{}{"lines": []shared.LogEntry{entry}})
	}
}

func (m *Runtime) Stop() (shared.RuntimeState, error) {
	m.mu.Lock()
	cmd := m.cmd
	done := m.done
	m.mu.Unlock()
	if cmd == nil {
		if done != nil {
			<-done
		}
		return m.State(), nil
	}
	m.emit("stopping", "")
	_ = shared.TerminateProcess(cmd)
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = shared.ForceKillProcess(cmd)
			<-done
		}
	}
	m.emit("stopped", "")
	return m.State(), nil
}

func (m *Runtime) Restart() (shared.RuntimeState, error) {
	m.mu.Lock()
	id := m.state.ProfileID
	m.mu.Unlock()
	if id == "" {
		return m.State(), errors.New("当前没有运行中的配置")
	}
	_, _ = m.Stop()
	return m.Activate(id)
}

func (m *Runtime) Measure(profileID string) (int64, error) {
	p, err := m.app.store.Profile(profileID)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(p.Config.ServerAddr, strconv.Itoa(p.Config.ServerPort)), 5*time.Second)
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	return time.Since(start).Milliseconds(), nil
}

func (m *Runtime) Shutdown() {
	_, _ = m.Stop()
}

func (m *Runtime) renderForDebug(profileID string) ([]byte, error) {
	p, err := m.app.store.Profile(profileID)
	if err != nil {
		return nil, err
	}
	s, _ := m.app.store.Settings()
	return shared.RenderConfig(p.Config, s.DirectSites)
}

func (m *Runtime) String() string {
	return fmt.Sprint(m.State())
}
