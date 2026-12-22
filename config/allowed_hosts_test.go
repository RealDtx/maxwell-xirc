package config

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestAllowedHostsFromEnvironment(t *testing.T) {
	t.Setenv("XIRC_AUTH_ALLOWED_HOSTS", "xirc.example.org, nas.example.org")
	cfg, err := Load(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"xirc.example.org", "nas.example.org"}; !slices.Equal(cfg.Auth.AllowedHosts, want) {
		t.Errorf("allowed_hosts: got %v want %v", cfg.Auth.AllowedHosts, want)
	}
	if !slices.Contains(EnvLockedKeys(), "auth.allowed_hosts") {
		t.Errorf("not env-locked: %v", EnvLockedKeys())
	}
}
