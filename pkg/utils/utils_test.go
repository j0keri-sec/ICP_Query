package utils

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIsValidURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://user:pass@example.com:8080", true},
		{"", false},
		{"ftp://example.com", false},
		{"http://", false},
		{"  http://example.com  ", true},
	}
	for _, tc := range cases {
		if got := IsValidURL(tc.raw); got != tc.want {
			t.Errorf("IsValidURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestIsPublicIPv6(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"2001:db8::1", true},
		{"2001:DB8::1", true},
		{"fe80::1", false},
		{"FE80::1", false},
		{"fc00::1", false},
		{"FC00::1", false},
		{"fd00::1", false},
		{"FD00::1", false},
	}
	for _, tc := range cases {
		if got := IsPublicIPv6(tc.ip); got != tc.want {
			t.Errorf("IsPublicIPv6(%q) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestFindProjectRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	root := FindProjectRoot()
	if _, err := os.Stat(filepath.Join(root, "templates")); err != nil {
		t.Fatalf("FindProjectRoot() = %q, templates not found: %v", root, err)
	}
}

func TestRunCmdCapture(t *testing.T) {
	if got := RunCmdCapture(""); got != "" {
		t.Errorf("RunCmdCapture() = %q, want empty", got)
	}
	if got := strings.TrimSpace(RunCmdCapture("go", "env", "GOOS")); got != runtime.GOOS {
		t.Errorf("RunCmdCapture(go env GOOS) = %q, want %q", got, runtime.GOOS)
	}
	if got := RunCmdCapture("definitely-not-a-real-command-xyz"); got != "" {
		t.Errorf("RunCmdCapture(missing) = %q, want empty", got)
	}
}
