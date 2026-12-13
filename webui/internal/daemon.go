package internal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	DaemonClient = "client"
	DaemonServer = "server"
)

const (
	DefaultClientListen = "127.0.0.1:8091"
	DefaultServerListen = "127.0.0.1:8090"
)

// DaemonInfo is persisted next to the SQLite database so that a later
// "stop"/"status" invocation can find the detached process.
type DaemonInfo struct {
	PID       int    `json:"pid"`
	Kind      string `json:"kind"`
	DataDir   string `json:"dataDir"`
	Exe       string `json:"exe"`
	Listen    string `json:"listen,omitempty"`
	NoWeb     bool   `json:"noWeb,omitempty"`
	StartedAt int64  `json:"startedAt"`
}

type DaemonOptions struct {
	Kind          string
	DefaultListen string
	DataDir       string
	Listen        string
	Token         string
	NoWeb         bool
	Open          bool
	Force         bool
	Timeout       time.Duration
}

// DaemonState is the subset of runtime state shown by "status".
type DaemonState struct {
	Status      string
	ProfileName string
	CorePID     int
	Detail      string
}

func DaemonFilePath(dataDir, kind string) string {
	return filepath.Join(dataDir, kind, "daemon.json")
}

func DaemonLogPath(dataDir, kind string) string {
	return filepath.Join(dataDir, kind, "daemon.log")
}

func WriteDaemonInfo(path string, info DaemonInfo) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func ReadDaemonInfo(path string) (DaemonInfo, error) {
	var info DaemonInfo
	data, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return info, err
	}
	if info.PID <= 0 {
		return info, errors.New("daemon pid 无效")
	}
	return info, nil
}

func RemoveDaemonInfo(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// StartDetached launches the current executable with args in a new session
// without a console window, so closing the launching terminal leaves it
// running. stdout/stderr are appended to logPath.
func StartDetached(exe string, args []string, dir, logPath string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = DetachSysProcAttr()
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	_ = logFile.Close()
	return pid, nil
}

// NormalizeDialAddr turns a listen address into one that can be dialed
// locally, mapping wildcard binds to loopback.
func NormalizeDialAddr(listen string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return "", err
	}
	if port == "" {
		return "", fmt.Errorf("管理地址缺少端口: %s", listen)
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return net.JoinHostPort(host, port), nil
}

func ProbeTCP(listen string, timeout time.Duration) error {
	addr, err := NormalizeDialAddr(listen)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return err
	}
	return conn.Close()
}

func WaitTCP(listen string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var last error
	for {
		if err := ProbeTCP(listen, 500*time.Millisecond); err == nil {
			return nil
		} else {
			last = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待管理地址 %s 超时: %w", listen, last)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// RequestShutdown asks a running management endpoint to stop gracefully. The
// bearer token bypasses the CSRF check and is the same token the web UI uses.
// It returns the PID reported by the endpoint so callers never have to trust a
// possibly stale pid file when force-killing.
func RequestShutdown(listen, token string, timeout time.Duration) (int, error) {
	addr, err := NormalizeDialAddr(listen)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/v1/shutdown", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("管理端返回 %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var out struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, nil
	}
	return out.PID, nil
}

func ReadDBToken(dbPath, mode string) (string, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return "", err
	}
	db, err := OpenDBReadOnly(dbPath)
	if err != nil {
		return "", err
	}
	defer db.Close()
	return NewAuth(db, mode).Token()
}

// PrepareToken initializes the database and stores the management token before
// the detached process starts, so the token never has to appear in argv.
func PrepareToken(dataDir, kind, token string) error {
	dbPath := filepath.Join(dataDir, kind, "trojan-go.db")
	db, err := OpenDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	var res *InitResult
	switch kind {
	case DaemonServer:
		res, err = InitServerDB(db)
	case DaemonClient:
		res, err = InitClientDB(db)
	default:
		return fmt.Errorf("未知实例类型: %s", kind)
	}
	if err != nil {
		return err
	}
	if kind == DaemonServer && res.BootstrapGenerated {
		message := fmt.Sprintf("Trojan-Go bootstrap client: default / %s\n", res.BootstrapPassword)
		fmt.Print(message)
		logPath := DaemonLogPath(dataDir, kind)
		if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err == nil {
			if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
				_, _ = f.WriteString(message)
				_ = f.Close()
			}
		}
	}
	return NewAuth(db, kind).SetToken(token)
}

// StartDaemon starts the client/server command as a detached background
// process and waits until its management endpoint accepts connections.
func StartDaemon(opts DaemonOptions) error {
	if opts.DataDir == "" {
		return errors.New("缺少数据目录")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	listen := strings.TrimSpace(opts.Listen)
	if listen == "" {
		listen = opts.DefaultListen
	}
	if !opts.NoWeb && listen == "" {
		return errors.New("缺少 -web-listen")
	}

	infoPath := DaemonFilePath(opts.DataDir, opts.Kind)
	if info, err := ReadDaemonInfo(infoPath); err == nil {
		if daemonInfoAlive(info) {
			fmt.Printf("%s 已在后台运行 (pid %d)\n", opts.Kind, info.PID)
			return nil
		}
		_ = RemoveDaemonInfo(infoPath)
	}
	if !opts.NoWeb {
		if err := ProbeTCP(listen, 500*time.Millisecond); err == nil {
			return fmt.Errorf("管理地址 %s 已被占用，可能已有实例在运行", listen)
		}
	}
	if token := strings.TrimSpace(opts.Token); token != "" {
		if err := PrepareToken(opts.DataDir, opts.Kind, token); err != nil {
			return fmt.Errorf("设置管理 token 失败: %w", err)
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	childDir := filepath.Join(opts.DataDir, opts.Kind)
	if err := os.MkdirAll(childDir, 0o700); err != nil {
		return err
	}
	logPath := DaemonLogPath(opts.DataDir, opts.Kind)

	args := []string{opts.Kind, "-data-dir", opts.DataDir}
	if !opts.NoWeb {
		args = append(args, "-web-listen", listen)
	}
	if opts.NoWeb {
		args = append(args, "-no-web")
	}
	if opts.Open {
		args = append(args, "-open")
	}
	pid, err := StartDetached(exe, args, childDir, logPath)
	if err != nil {
		return fmt.Errorf("启动后台进程失败: %w", err)
	}
	info := DaemonInfo{
		PID:       pid,
		Kind:      opts.Kind,
		DataDir:   opts.DataDir,
		Exe:       exe,
		Listen:    listen,
		NoWeb:     opts.NoWeb,
		StartedAt: time.Now().UnixMilli(),
	}
	if err := WriteDaemonInfo(infoPath, info); err != nil {
		_ = TerminatePID(pid)
		return fmt.Errorf("写入 %s 失败: %w", infoPath, err)
	}
	if err := waitDaemonReady(pid, listen, opts.NoWeb, opts.Timeout); err != nil {
		if !ProcessAlive(pid) {
			_ = RemoveDaemonInfo(infoPath)
			return fmt.Errorf("%w，请查看日志 %s", err, logPath)
		}
		return fmt.Errorf("%w，进程仍在运行 (pid %d)，请查看日志 %s", err, pid, logPath)
	}

	fmt.Printf("%s 已在后台启动 (pid %d)\n", opts.Kind, pid)
	if !opts.NoWeb {
		fmt.Printf("管理地址: http://%s/\n", displayAddr(listen))
		fmt.Printf("查看 token: trojan-go %s -show-token -data-dir %q\n", opts.Kind, opts.DataDir)
	}
	fmt.Printf("日志: %s\n", logPath)
	fmt.Printf("停止: trojan-go %s stop -data-dir %q\n", opts.Kind, opts.DataDir)
	return nil
}

func waitDaemonReady(pid int, listen string, noWeb bool, timeout time.Duration) error {
	if noWeb {
		time.Sleep(500 * time.Millisecond)
		if ProcessAlive(pid) {
			return nil
		}
		return errors.New("后台进程已退出")
	}
	deadline := time.Now().Add(timeout)
	for {
		if !ProcessAlive(pid) {
			return errors.New("后台进程已退出")
		}
		if err := ProbeTCP(listen, 500*time.Millisecond); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待管理端 %s 启动超时", displayAddr(listen))
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// StopDaemon stops the detached process. It prefers the authenticated
// /api/v1/shutdown endpoint; that response carries the real PID, so a stale
// pid file can never redirect a force-kill. Without a confirmed identity the
// command refuses to kill and asks for the explicit -force flag.
func StopDaemon(opts DaemonOptions) error {
	if opts.DataDir == "" {
		return errors.New("缺少数据目录")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 20 * time.Second
	}
	infoPath := DaemonFilePath(opts.DataDir, opts.Kind)
	info, infoErr := ReadDaemonInfo(infoPath)
	haveInfo := infoErr == nil
	if haveInfo && !daemonInfoAlive(info) {
		_ = RemoveDaemonInfo(infoPath)
		haveInfo = false
	}

	listen := firstNonEmpty(opts.Listen, opts.DefaultListen)
	if haveInfo {
		listen = firstNonEmpty(opts.Listen, info.Listen, opts.DefaultListen)
	}

	var targetPID int
	var shutdownErr error
	if haveInfo && info.NoWeb {
		shutdownErr = errors.New("后台进程以 -no-web 启动，没有管理端")
	} else if listen != "" {
		token, tokenErr := daemonToken(opts)
		if tokenErr != nil {
			shutdownErr = fmt.Errorf("读取管理 token 失败: %w", tokenErr)
		} else if pid, err := RequestShutdown(listen, token, 5*time.Second); err != nil {
			shutdownErr = fmt.Errorf("请求管理端停止失败: %w", err)
		} else {
			targetPID = pid
		}
	}

	if targetPID > 0 {
		if err := waitProcessExit(targetPID, opts.Timeout); err == nil {
			_ = RemoveDaemonInfo(infoPath)
			fmt.Printf("%s 已停止\n", opts.Kind)
			return nil
		}
		if !opts.Force {
			return fmt.Errorf("管理端已接受停止请求，但进程 %d 未在 %s 内退出；确认后可使用 -force 强制结束", targetPID, opts.Timeout)
		}
	} else {
		// No authenticated endpoint confirmed the PID. The daemon may still be
		// exiting because the request was delivered but its response was lost,
		// so give it a short grace period. Never kill an unverified PID unless
		// the user explicitly asks for it.
		if haveInfo && waitProcessExit(info.PID, 2*time.Second) == nil {
			_ = RemoveDaemonInfo(infoPath)
			fmt.Printf("%s 已停止\n", opts.Kind)
			return nil
		}
		if shutdownErr != nil {
			fmt.Fprintf(os.Stderr, "无法通过管理端停止: %v\n", shutdownErr)
		}
		if !opts.Force {
			if haveInfo {
				return fmt.Errorf("未能通过管理端停止进程 %d；确认后可使用 -force", info.PID)
			}
			fmt.Printf("%s 未在运行\n", opts.Kind)
			return nil
		}
		if !haveInfo {
			fmt.Printf("%s 未在运行\n", opts.Kind)
			return nil
		}
		targetPID = info.PID
	}

	fmt.Fprintf(os.Stderr, "强制结束进程 %d\n", targetPID)
	if err := TerminatePID(targetPID); err != nil && ProcessAlive(targetPID) {
		return fmt.Errorf("强制结束进程失败: %w", err)
	}
	if err := waitProcessExit(targetPID, 5*time.Second); err != nil {
		return fmt.Errorf("进程仍未退出: %w", err)
	}
	_ = RemoveDaemonInfo(infoPath)
	fmt.Printf("%s 已停止\n", opts.Kind)
	return nil
}

func DaemonStatus(opts DaemonOptions, fetch func(listen, token string) (DaemonState, error)) error {
	if opts.DataDir == "" {
		return errors.New("缺少数据目录")
	}
	infoPath := DaemonFilePath(opts.DataDir, opts.Kind)
	info, err := ReadDaemonInfo(infoPath)
	if err != nil {
		fmt.Printf("%s 未在后台运行\n", opts.Kind)
		return nil
	}
	if !daemonInfoAlive(info) {
		_ = RemoveDaemonInfo(infoPath)
		fmt.Printf("%s 未在后台运行\n", opts.Kind)
		return nil
	}

	fmt.Printf("%s 正在运行\n", opts.Kind)
	fmt.Printf("  pid: %d\n", info.PID)
	if info.StartedAt > 0 {
		fmt.Printf("  启动时间: %s\n", time.UnixMilli(info.StartedAt).Format("2006-01-02 15:04:05"))
	}
	fmt.Printf("  数据目录: %s\n", info.DataDir)
	fmt.Printf("  日志: %s\n", DaemonLogPath(info.DataDir, opts.Kind))
	if info.NoWeb || info.Listen == "" {
		fmt.Println("  管理端: 已禁用 (-no-web)")
		return nil
	}
	listen := firstNonEmpty(opts.Listen, info.Listen, opts.DefaultListen)
	fmt.Printf("  管理地址: http://%s/\n", displayAddr(listen))
	token, err := daemonToken(opts)
	if err != nil || token == "" {
		fmt.Printf("  核心状态: 无法读取管理 token (%v)\n", err)
		return nil
	}
	state, err := fetch(listen, token)
	if err != nil {
		fmt.Printf("  核心状态: 无法获取 (%v)\n", err)
		return nil
	}
	if state.Status == "" {
		state.Status = "未知"
	}
	fmt.Printf("  核心状态: %s\n", state.Status)
	if state.ProfileName != "" {
		fmt.Printf("  当前配置: %s\n", state.ProfileName)
	}
	if state.CorePID > 0 {
		fmt.Printf("  核心 pid: %d\n", state.CorePID)
	}
	if state.Detail != "" {
		fmt.Printf("  信息: %s\n", state.Detail)
	}
	return nil
}

func daemonToken(opts DaemonOptions) (string, error) {
	if token := strings.TrimSpace(opts.Token); token != "" {
		return token, nil
	}
	return ReadDBToken(filepath.Join(opts.DataDir, opts.Kind, "trojan-go.db"), opts.Kind)
}

func daemonInfoAlive(info DaemonInfo) bool {
	if info.PID <= 0 || !ProcessAlive(info.PID) {
		return false
	}
	if info.Exe != "" && !ProcessMatches(info.PID, info.Exe) {
		return false
	}
	return true
}

func waitProcessExit(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if !ProcessAlive(pid) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待进程 %d 退出超时", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func displayAddr(listen string) string {
	addr, err := NormalizeDialAddr(listen)
	if err != nil {
		return listen
	}
	return addr
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
