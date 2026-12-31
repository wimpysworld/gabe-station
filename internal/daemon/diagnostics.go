package daemon

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Text that identifies a person, a console or a network in any log.
var private = []*regexp.Regexp{
	regexp.MustCompile(`[[:alnum:]._%+-]+@[[:alnum:]-]+\.[[:alnum:].-]+`),
	regexp.MustCompile(`(?i)\b(?:[0-9a-f]{2}[:_-]){5}[0-9a-f]{2}\b`),
	regexp.MustCompile(`(?i)\b[0-9a-f]{8}-?(?:[0-9a-f]{4}-?){3}[0-9a-f]{12}\b`),
	regexp.MustCompile(`\b7656119\d{10}\b`),
	regexp.MustCompile(`\[U:1:\d+\]`),
	regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`),
}

// Text that can be an IPv6 address. A time and a PCI address look similar.
var address = regexp.MustCompile(`[0-9A-Fa-f:]*:[0-9A-Fa-f:]*`)

const redacted = "[redacted]"

// redact removes private text. secrets are values that only this console knows.
func redact(text string, secrets []string) string {
	// A long secret can contain a short one.
	secrets = slices.Clone(secrets)
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, secret := range secrets {
		if len(secret) > 2 {
			text = strings.ReplaceAll(text, secret, redacted)
		}
	}
	for _, pattern := range private {
		text = pattern.ReplaceAllString(text, redacted)
	}
	return address.ReplaceAllStringFunc(text, func(word string) string {
		_, err := netip.ParseAddr(word)
		if err != nil {
			_, err = netip.ParseAddr(strings.TrimSuffix(word, ":"))
		}
		if err != nil {
			return word
		}
		return redacted
	})
}

// Files that hold a secret on each line that a pattern matches.
var secretFiles = map[string]*regexp.Regexp{
	"/etc/machine-id":                                       regexp.MustCompile(`(.+)`),
	"/sys/class/dmi/id/*_serial":                            regexp.MustCompile(`(.+)`),
	"/sys/class/dmi/id/product_uuid":                        regexp.MustCompile(`(.+)`),
	"/sys/class/block/*/device/serial":                      regexp.MustCompile(`(.+)`),
	"/etc/NetworkManager/system-connections/*":              regexp.MustCompile(`(?m)^(?:id|ssid|psk|identity|password|username)=(.+)$`),
	"/var/lib/bluetooth/*/*/info":                           regexp.MustCompile(`(?m)^(?:Name|Alias)=(.+)$`),
	"/home/player/.local/share/Steam/config/loginusers.vdf": regexp.MustCompile(`"(?:AccountName|PersonaName)"\s+"([^"]+)"`),
}

func secrets() []string {
	var found []string
	for pattern, expression := range secretFiles {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			for _, match := range expression.FindAllStringSubmatch(string(data), -1) {
				found = append(found, strings.TrimSpace(match[1]))
			}
		}
	}
	return found
}

// diagnostics collects a report without private data.
func diagnostics(status, advice string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var report strings.Builder
	section := func(title, text string) { fmt.Fprintf(&report, "== %s\n%s\n", title, strings.TrimSpace(text)) }
	command := func(title, name string, arguments ...string) {
		output, err := exec.CommandContext(ctx, name, arguments...).CombinedOutput()
		if err != nil {
			output = fmt.Appendf(output, "%s: %v", name, err)
		}
		section(title, string(output))
	}

	section("status", status)
	section("next step", advice)
	for _, name := range []string{"board_vendor", "board_name", "bios_version", "bios_date"} {
		data, _ := os.ReadFile("/sys/class/dmi/id/" + name)
		section(name, string(data))
	}
	command("kernel", "uname", "--kernel-release")
	command("storage", "df", "--human-readable", "/storage")
	command("failed units", "systemctl", "--failed", "--no-legend", "--plain")
	command("updater", "journalctl", "--boot", "--no-pager", "--no-hostname", "--lines=200", "--unit=gabe-station*")
	command("warnings", "journalctl", "--boot", "--no-pager", "--no-hostname", "--lines=1000", "--priority=warning")
	return redact(report.String(), secrets())
}
