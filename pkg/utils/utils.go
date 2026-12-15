// Package utils covers NIC, IPv6, and URL helpers used by more than one package.
//
// Rust source: src/rust/src/utils.rs.
// Pool policy and HTTP calls do not live here.
package utils

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// IsValidURL reports whether raw is an http(s) URL accepted by net/url.
func IsValidURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Host != ""
}

// FindProjectRoot locates the directory containing templates or config.yml.
func FindProjectRoot() string {
	candidates := []string{".", "../..", "../../.."}
	for _, p := range candidates {
		if pathExists(filepath.Join(p, "templates")) || pathExists(filepath.Join(p, "config.yml")) {
			return p
		}
	}
	return "../.."
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// IsPublicIPv6 checks that ipv6 is not a link-local or unique-local address.
func IsPublicIPv6(ipv6 string) bool {
	lower := strings.ToLower(ipv6)
	return !(strings.HasPrefix(lower, "fe80") ||
		strings.HasPrefix(lower, "fc00") ||
		strings.HasPrefix(lower, "fd00"))
}

// RunCmdCapture runs a system command and returns its decoded stdout.
// Spawn failures or empty stdout yield an empty string.
func RunCmdCapture(name string, args ...string) string {
	if name == "" {
		return ""
	}
	cmd := exec.Command(name, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return ""
		}
	}
	out := stdout.Bytes()
	if len(out) == 0 {
		return ""
	}
	if !utf8.Valid(out) {
		return strings.ToValidUTF8(string(out), "\uFFFD")
	}
	return string(out)
}

// LocalIPv6Addresses lists public IPv6 addresses configured on this host.
func LocalIPv6Addresses() []string {
	var addresses []string
	if runtime.GOOS == "windows" {
		output := RunCmdCapture("netsh", "interface", "ipv6", "show", "addresses")
		for _, line := range strings.Split(output, "\n") {
			lineStrip := strings.TrimSpace(line)
			if (strings.Contains(lineStrip, "公用") ||
				strings.Contains(lineStrip, "手动") ||
				strings.Contains(lineStrip, "Public") ||
				strings.Contains(lineStrip, "Manual")) &&
				strings.Contains(lineStrip, ":") {
				parts := strings.Fields(lineStrip)
				if len(parts) == 0 {
					continue
				}
				last := parts[len(parts)-1]
				candidate := strings.SplitN(last, "/", 2)[0]
				if strings.Contains(candidate, ":") && isPublicIPv6Candidate(candidate) {
					addresses = append(addresses, candidate)
				}
			}
		}
	} else {
		output := RunCmdCapture("ip", "-6", "addr", "show")
		for _, line := range strings.Split(output, "\n") {
			lineStrip := strings.TrimSpace(line)
			if strings.Contains(lineStrip, "inet6") && strings.Contains(lineStrip, "scope global") {
				parts := strings.Fields(lineStrip)
				if len(parts) < 2 {
					continue
				}
				candidate := strings.SplitN(parts[1], "/", 2)[0]
				if IsPublicIPv6(candidate) {
					addresses = append(addresses, candidate)
				}
			}
		}
	}

	seen := make(map[string]bool, len(addresses))
	result := make([]string, 0, len(addresses))
	for _, a := range addresses {
		if !seen[a] {
			seen[a] = true
			result = append(result, a)
		}
	}
	return result
}

func isPublicIPv6Candidate(candidate string) bool {
	return strings.Contains(candidate, ":") && IsPublicIPv6(candidate)
}

// NetworkInterfaces returns the host's non-loopback network interfaces.
func NetworkInterfaces() []map[string]any {
	interfaces := make([]map[string]any, 0)
	if runtime.GOOS == "windows" {
		output := RunCmdCapture("netsh", "interface", "show", "interface")
		lines := strings.Split(output, "\n")
		if len(lines) > 3 {
			lines = lines[3:]
		} else {
			lines = nil
		}
		for _, line := range lines {
			parts := strings.Fields(line)
			if len(parts) >= 4 {
				name := strings.Join(parts[3:], " ")
				if name != "" && name != "Loopback" && name != "环回" {
					interfaces = append(interfaces, map[string]any{
						"name":    name,
						"display": name,
					})
				}
			}
		}
	} else {
		output := RunCmdCapture("ip", "link", "show")
		for _, line := range strings.Split(output, "\n") {
			if strings.Contains(line, ":") && !strings.HasPrefix(line, " ") {
				parts := strings.Split(line, ":")
				if len(parts) >= 2 {
					name := strings.TrimSpace(parts[1])
					if name != "" && name != "lo" {
						interfaces = append(interfaces, map[string]any{
							"name":    name,
							"display": name,
						})
					}
				}
			}
		}
	}
	return interfaces
}

// ConfigureIPv6Addresses adds count random addresses under prefix to adapter.
func ConfigureIPv6Addresses(prefix string, count int, adapter string) error {
	for i := 0; i < count; i++ {
		guid, err := randomHex32()
		if err != nil {
			return err
		}
		newTempIPv6 := prefix + ":" +
			guid[0:4] + ":" +
			guid[4:8] + ":" +
			guid[8:12] + ":" +
			guid[12:16]
		if runtime.GOOS == "windows" {
			cmd := exec.Command(
				"netsh",
				"interface", "ipv6", "add", "address",
				adapter, newTempIPv6, "store=active", "skipassource=true",
			)
			_ = cmd.Run()
		} else {
			cmd := exec.Command("ip", "-6", "addr", "add", newTempIPv6, "dev", adapter)
			_ = cmd.Run()
		}
	}
	return nil
}

func randomHex32() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // UUID version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return hex.EncodeToString(b[:]), nil
}
