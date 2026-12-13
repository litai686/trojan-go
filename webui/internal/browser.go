package internal

import (
	"net"
	"os/exec"
	"runtime"
)

// OpenBrowser launches the platform browser at the management endpoint.
func OpenBrowser(listen string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", managementURL(listen))
	case "darwin":
		cmd = exec.Command("open", managementURL(listen))
	default:
		cmd = exec.Command("xdg-open", managementURL(listen))
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func managementURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/"
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}
