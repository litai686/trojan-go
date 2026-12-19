package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	_ "github.com/p4gefau1t/trojan-go/component"
	"github.com/p4gefau1t/trojan-go/log"
	"github.com/p4gefau1t/trojan-go/option"
	"github.com/p4gefau1t/trojan-go/version"
)

func printUsage() {
	out := flag.CommandLine.Output()
	fmt.Fprintf(out, `Trojan-Go %s

Usage:
  trojan-go server [flags]   前台启动服务端：代理服务 + Web 管理端
  trojan-go server start     后台启动服务端，关闭终端不影响
  trojan-go server stop      停止后台服务端
  trojan-go server status    查看后台服务端状态
  trojan-go client [flags]   前台启动客户端：本地代理 + Web 管理端
  trojan-go client start     后台启动客户端，关闭终端不影响
  trojan-go client stop      停止后台客户端
  trojan-go client status    查看后台客户端状态

Legacy modes (no Web management):
  trojan-go -server [flags]  简易服务端模式
  trojan-go -client [flags]  简易客户端模式
  trojan-go -url <url>       URL 客户端模式
  trojan-go -version         显示版本信息

Other flags:
  -h, -help                  显示此帮助
  -help-all                  显示全部兼容参数

Run "trojan-go server -h" or "trojan-go client -h" for command flags.
`, version.Version)
}

// flushOnSignal writes out the lines still queued in the asynchronous logger
// before the process is terminated by a signal
func flushOnSignal() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		log.Flush()
		os.Exit(0)
	}()
}

func main() {
	flag.Usage = printUsage
	helpAll := flag.Bool("help-all", false, "显示全部兼容参数")

	if len(os.Args) == 1 {
		flag.Usage()
		return
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if os.Args[1] == "help" {
			flag.Usage()
			return
		}
		if cmd, ok := option.LookupCommand(os.Args[1]); ok {
			if err := cmd.Run(os.Args[2:]); err != nil {
				if errors.Is(err, flag.ErrHelp) {
					return
				}
				log.Fatal(err)
			}
			log.Flush()
			return
		}
		if os.Args[1] == "server" || os.Args[1] == "client" {
			log.Fatal("当前构建未包含 Web 管理端，请使用 -tags full 重新构建")
		}
		log.Fatalf("未知命令 %q，可用命令: server、client（查看帮助: trojan-go -h）", os.Args[1])
	}
	flag.Parse()
	if *helpAll {
		fmt.Fprintln(flag.CommandLine.Output(), "All flags:")
		flag.PrintDefaults()
		return
	}
	flushOnSignal()
	for {
		h, err := option.PopOptionHandler()
		if err != nil {
			log.Fatal("invalid options")
		}
		err = h.Handle()
		if err == nil {
			break
		}
	}
	log.Flush()
}
