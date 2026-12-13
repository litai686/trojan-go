package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"time"

	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

func runDaemonStart(args []string) error {
	fs := flag.NewFlagSet("client start", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "data directory")
	listen := fs.String("web-listen", shared.DefaultClientListen, "management listen address")
	token := fs.String("token", "", "set management token")
	noWeb := fs.Bool("no-web", false, "run core only")
	open := fs.Bool("open", false, "open the management page")
	timeout := fs.Duration("timeout", 15*time.Second, "等待管理端启动的超时时间")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("未知参数: %v", fs.Args())
	}
	dir, err := shared.ResolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	return shared.StartDaemon(shared.DaemonOptions{
		Kind:          shared.DaemonClient,
		DefaultListen: shared.DefaultClientListen,
		DataDir:       dir,
		Listen:        *listen,
		Token:         *token,
		NoWeb:         *noWeb,
		Open:          *open,
		Timeout:       *timeout,
	})
}

func runDaemonStop(args []string) error {
	fs := flag.NewFlagSet("client stop", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "data directory")
	listen := fs.String("web-listen", "", "management listen address override")
	token := fs.String("token", "", "management token override")
	timeout := fs.Duration("timeout", 20*time.Second, "等待进程退出的超时时间")
	force := fs.Bool("force", false, "无法通过管理端停止时强制结束进程")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("未知参数: %v", fs.Args())
	}
	dir, err := shared.ResolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	return shared.StopDaemon(shared.DaemonOptions{
		Kind:          shared.DaemonClient,
		DefaultListen: shared.DefaultClientListen,
		DataDir:       dir,
		Listen:        *listen,
		Token:         *token,
		Timeout:       *timeout,
		Force:         *force,
	})
}

func runDaemonStatus(args []string) error {
	fs := flag.NewFlagSet("client status", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "data directory")
	listen := fs.String("web-listen", "", "management listen address override")
	token := fs.String("token", "", "management token override")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("未知参数: %v", fs.Args())
	}
	dir, err := shared.ResolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	return shared.DaemonStatus(shared.DaemonOptions{
		Kind:          shared.DaemonClient,
		DefaultListen: shared.DefaultClientListen,
		DataDir:       dir,
		Listen:        *listen,
		Token:         *token,
	}, fetchClientRuntime)
}

func fetchClientRuntime(listen, token string) (shared.DaemonState, error) {
	addr, err := shared.NormalizeDialAddr(listen)
	if err != nil {
		return shared.DaemonState{}, err
	}
	payload, err := json.Marshal(map[string]interface{}{"method": "main.RuntimeService.GetState"})
	if err != nil {
		return shared.DaemonState{}, err
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/v1/rpc", bytes.NewReader(payload))
	if err != nil {
		return shared.DaemonState{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return shared.DaemonState{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return shared.DaemonState{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return shared.DaemonState{}, fmt.Errorf("%s: %s", resp.Status, string(body))
	}
	var out struct {
		Result shared.RuntimeState `json:"result"`
		Error  string              `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return shared.DaemonState{}, err
	}
	if out.Error != "" {
		return shared.DaemonState{}, errors.New(out.Error)
	}
	return shared.DaemonState{
		Status:      out.Result.Status,
		ProfileName: out.Result.ProfileName,
		CorePID:     out.Result.Pid,
		Detail:      out.Result.LastError,
	}, nil
}
