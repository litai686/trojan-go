package internal

import (
	"encoding/json"
	"testing"
)

func TestRenderConfigSkipsExpiryWhenVerifying(t *testing.T) {
	data, err := RenderConfig(ProfileConfig{
		ServerAddr: "example.com",
		Password:   "secret",
		VerifyTLS:  true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		SSL struct {
			Verify           bool `json:"verify"`
			VerifySkipExpiry bool `json:"verify_skip_expiry"`
		} `json:"ssl"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !got.SSL.Verify || !got.SSL.VerifySkipExpiry {
		t.Fatalf("expected verify and verify_skip_expiry to be true, got %+v", got.SSL)
	}
}
