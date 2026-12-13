package internal

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDaemonInfoRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := DaemonFilePath(dir, DaemonClient)
	want := DaemonInfo{
		PID:       os.Getpid(),
		Kind:      DaemonClient,
		DataDir:   dir,
		Exe:       "trojan-go.exe",
		Listen:    "127.0.0.1:8091",
		StartedAt: time.Now().UnixMilli(),
	}
	if err := WriteDaemonInfo(path, want); err != nil {
		t.Fatalf("WriteDaemonInfo: %v", err)
	}
	got, err := ReadDaemonInfo(path)
	if err != nil {
		t.Fatalf("ReadDaemonInfo: %v", err)
	}
	if got.PID != want.PID || got.Kind != want.Kind || got.DataDir != want.DataDir || got.Listen != want.Listen || got.Exe != want.Exe {
		t.Fatalf("round trip mismatch: got %+v, want %+v", got, want)
	}
	if err := RemoveDaemonInfo(path); err != nil {
		t.Fatalf("RemoveDaemonInfo: %v", err)
	}
	if _, err := ReadDaemonInfo(path); !os.IsNotExist(err) {
		t.Fatalf("expected not-exist after remove, got %v", err)
	}
}

func TestNormalizeDialAddr(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "127.0.0.1:8091", want: "127.0.0.1:8091"},
		{in: "0.0.0.0:8090", want: "127.0.0.1:8090"},
		{in: ":8091", want: "127.0.0.1:8091"},
		{in: "[::]:8091", want: "[::1]:8091"},
		{in: "[::1]:8091", want: "[::1]:8091"},
		{in: "localhost:8091", want: "localhost:8091"},
		{in: "bad", wantErr: true},
	}
	for _, tt := range tests {
		got, err := NormalizeDialAddr(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("NormalizeDialAddr(%q) expected error", tt.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeDialAddr(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("NormalizeDialAddr(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestProbeTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ProbeTCP(addr, time.Second); err != nil {
		t.Fatalf("ProbeTCP on open listener: %v", err)
	}
	_ = ln.Close()
	if err := ProbeTCP(addr, 100*time.Millisecond); err == nil {
		t.Fatalf("ProbeTCP on closed listener should fail")
	}
}

func TestProcessSelf(t *testing.T) {
	pid := os.Getpid()
	if !ProcessAlive(pid) {
		t.Fatalf("ProcessAlive(%d) = false", pid)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("Executable: %v", err)
	}
	if !ProcessMatches(pid, filepath.Base(exe)) {
		t.Fatalf("ProcessMatches(%d, %q) = false", pid, exe)
	}
}

func TestPrepareToken(t *testing.T) {
	dir := t.TempDir()
	if err := PrepareToken(dir, DaemonClient, "custom-token"); err != nil {
		t.Fatalf("PrepareToken: %v", err)
	}
	got, err := ReadDBToken(filepath.Join(dir, DaemonClient, "trojan-go.db"), DaemonClient)
	if err != nil {
		t.Fatalf("ReadDBToken: %v", err)
	}
	if got != "custom-token" {
		t.Fatalf("token = %q, want custom-token", got)
	}
}

func TestRequestShutdownReturnsPID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "shutting down", "pid": 4242})
	}))
	defer srv.Close()

	pid, err := RequestShutdown(srv.Listener.Addr().String(), "tok", time.Second)
	if err != nil {
		t.Fatalf("RequestShutdown: %v", err)
	}
	if pid != 4242 {
		t.Fatalf("pid = %d, want 4242", pid)
	}
}

func TestRequestShutdownRejectsErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()

	if _, err := RequestShutdown(srv.Listener.Addr().String(), "tok", time.Second); err == nil {
		t.Fatal("expected error for non-2xx response")
	}
}
