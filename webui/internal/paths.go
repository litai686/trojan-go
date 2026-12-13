package internal

import (
	"os"
	"path/filepath"
)

const DataDirEnv = "TROJAN_GO_DATA_DIR"

// ResolveDataDir returns the absolute data directory, creating it if needed.
func ResolveDataDir(flagValue string) (string, error) {
	candidates := []string{flagValue, os.Getenv(DataDirEnv)}
	for _, c := range candidates {
		if c != "" {
			return prepareDir(c)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return prepareDir(filepath.Join(home, ".trojan-go"))
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return prepareDir(filepath.Join(cfg, "trojan-go"))
	}
	return prepareDir(".trojan-go")
}

func prepareDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(abs, 0o700)
	return abs, nil
}

func EnsureModeDir(dir string) (string, error) {
	return prepareDir(dir)
}
