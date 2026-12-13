package option

import "sync"

// Command is a positional subcommand such as "server" or "client".
type Command interface {
	Name() string
	Run(args []string) error
}

var (
	commandMu sync.RWMutex
	commands  = make(map[string]Command)
)

func RegisterCommand(cmd Command) {
	commandMu.Lock()
	defer commandMu.Unlock()
	commands[cmd.Name()] = cmd
}

func LookupCommand(name string) (Command, bool) {
	commandMu.RLock()
	defer commandMu.RUnlock()
	cmd, ok := commands[name]
	return cmd, ok
}
