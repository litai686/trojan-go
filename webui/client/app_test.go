package client

import (
	"testing"

	shared "github.com/p4gefau1t/trojan-go/webui/internal"
)

func TestStartupProfileID(t *testing.T) {
	profiles := []shared.Profile{{ID: "newest"}, {ID: "older"}}
	tests := []struct {
		name     string
		settings shared.Settings
		profiles []shared.Profile
		want     string
	}{
		{name: "disabled", settings: shared.Settings{AutoStart: false, LastProfileID: "older"}, profiles: profiles, want: ""},
		{name: "last profile", settings: shared.Settings{AutoStart: true, LastProfileID: "older"}, profiles: profiles, want: "older"},
		{name: "fallback to newest", settings: shared.Settings{AutoStart: true}, profiles: profiles, want: "newest"},
		{name: "stale last profile", settings: shared.Settings{AutoStart: true, LastProfileID: "missing"}, profiles: profiles, want: "newest"},
		{name: "no profiles", settings: shared.Settings{AutoStart: true, LastProfileID: "older"}, profiles: nil, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := startupProfileID(tt.settings, tt.profiles); got != tt.want {
				t.Fatalf("startupProfileID() = %q, want %q", got, tt.want)
			}
		})
	}
}
