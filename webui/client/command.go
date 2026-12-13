package client

import (
	"flag"
	"fmt"
	"strings"

	"github.com/p4gefau1t/trojan-go/option"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

type command struct{}

func (command) Name() string { return "client" }

func (command) Run(args []string) error {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "start":
			return runDaemonStart(args[1:])
		case "stop":
			return runDaemonStop(args[1:])
		case "status":
			return runDaemonStatus(args[1:])
		case "help":
			printClientUsage()
			return nil
		default:
			return fmt.Errorf("未知子命令 %q，可用: start、stop、status", args[0])
		}
	}
	return runClientCommand(args)
}

func runClientCommand(args []string) error {
	fs := flag.NewFlagSet("client", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "data directory")
	listen := fs.String("web-listen", shared.DefaultClientListen, "management listen address")
	token := fs.String("token", "", "set management token")
	showToken := fs.Bool("show-token", false, "print management token and exit")
	resetToken := fs.Bool("reset-token", false, "reset management token and session key")
	noWeb := fs.Bool("no-web", false, "run core only")
	open := fs.Bool("open", false, "open the management page")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("未知参数: %v（子命令 start/stop/status 必须放在最前面）", fs.Args())
	}
	dir, err := shared.ResolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	return runClient(dir, *listen, *showToken, *resetToken, *token, *noWeb, *open)
}

func printClientUsage() {
	fmt.Println(`Usage:
  trojan-go client [flags]          前台运行客户端
  trojan-go client start [flags]    后台启动客户端，关闭终端不影响
  trojan-go client stop [flags]     停止后台客户端
  trojan-go client status [flags]   查看后台客户端状态

start 支持 client 的 -data-dir / -web-listen / -token / -no-web / -open；
stop 默认通过管理端优雅停止，-no-web 或管理端不可达时需加 -force 强制结束；
stop 和 status 需要与 start 使用相同的 -data-dir。`)
}

func init() {
	option.RegisterCommand(command{})
}
