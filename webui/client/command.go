package client

import (
	"flag"

	"github.com/p4gefau1t/trojan-go/option"
	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

type command struct{}

func (command) Name() string { return "client" }

func (command) Run(args []string) error {
	fs := flag.NewFlagSet("client", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "data directory")
	listen := fs.String("web-listen", "127.0.0.1:8091", "management listen address")
	token := fs.String("token", "", "set management token")
	showToken := fs.Bool("show-token", false, "print management token and exit")
	resetToken := fs.Bool("reset-token", false, "reset management token and session key")
	noWeb := fs.Bool("no-web", false, "run core only")
	open := fs.Bool("open", false, "open the management page")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir, err := shared.ResolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	return runClient(dir, *listen, *showToken, *resetToken, *token, *noWeb, *open)
}

func init() {
	option.RegisterCommand(command{})
}
