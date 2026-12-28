package daemon

import "strings"

// releases describes the boot entries on the disk.
type releases struct {
	next, previous string
	trial          bool
}

// parseReleases reads the sorted file names of the boot entries, oldest first. The boot loader
// counts the attempts of a new release in its name, as in gabe-station_2+3-0.efi, and does not
// choose a release that has none left. A rollback marks a release with +0-0.
func parseReleases(names, running string) releases {
	var result releases
	for _, name := range strings.Fields(names) {
		_, name, _ = strings.Cut(strings.TrimSuffix(name, ".efi"), "_")
		version, count, counted := strings.Cut(name, "+")
		if version == running && counted && count != "0-0" {
			result.trial = true
		}
		if counted && (count == "0" || strings.HasPrefix(count, "0-")) {
			continue
		}
		result.previous, result.next = result.next, version
	}
	return result
}
