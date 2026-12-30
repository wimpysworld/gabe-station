package daemon

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"

	"github.com/wimpysworld/gabe-station/internal/station"
)

// ReadCooling is the VM preflight for both the service and the systemd units.
func ReadCooling() station.Cooling {
	data, err := os.ReadFile("/run/simulated-sensors.json")
	if err != nil {
		return station.Cooling{Reason: "sensors missing"}
	}
	return assessCooling(data)
}

func assessCooling(data []byte) station.Cooling {
	var c station.Cooling
	if json.Unmarshal(data, &c) != nil {
		return station.Cooling{Reason: "invalid sensor data"}
	}

	// Only known labels can appear in status, diagnostics or the journal.
	known := func(value string, allowed ...string) string {
		if slices.Contains(allowed, value) {
			return value
		}
		return "unknown"
	}
	c.Board = known(c.Board, "BC-250")
	c.Firmware = known(c.Firmware, "P3.00")
	c.FrequencyFix = known(c.FrequencyFix, "image", "firmware", "none")
	c.IdleFix = known(c.IdleFix, "image", "firmware", "none")
	c.Governor = known(c.Governor, "factory", "cyan")
	c.FanOwner = known(c.FanOwner, "firmware", "controller", "both")
	c.Locked, c.MemoryMiB = false, 0
	c.Reason = coolingFault(c)
	return c
}

// These limits reject impossible or unsafe VM fixtures. They are not board settings.
func coolingFault(c station.Cooling) string {
	switch {
	case c.Board != "BC-250":
		return "unknown board"
	case c.Firmware != "P3.00":
		return "unknown firmware"
	case c.Modified == nil:
		return "firmware modifications unknown"
	case *c.Modified:
		return "modified firmware"
	case c.FrequencyFix != "image":
		return "incompatible frequency fix"
	case c.IdleFix != "image":
		return "incompatible idle fix"
	case c.Governor == "unknown":
		return "unknown governor"
	case c.FanOwner == "both":
		return "conflicting fan owners"
	case c.FanOwner == "unknown":
		return "unknown fan owner"
	case c.FanRPM == nil:
		return "fan speed missing"
	case *c.FanRPM == 0:
		return "fan stopped"
	case *c.FanRPM < 0 || *c.FanRPM > 10000:
		return "invalid fan speed"
	case c.CPUC == nil || c.GPUC == nil:
		return "temperature missing"
	case *c.CPUC < 1 || *c.CPUC >= 95 || *c.GPUC < 1 || *c.GPUC >= 95:
		return "unsafe temperature"
	case c.Throttled != nil && *c.Throttled:
		return "thermal throttling"
	case c.Utilisation != nil && (*c.Utilisation < 0 || *c.Utilisation > 100):
		return "invalid utilisation"
	case c.PowerW != nil && (*c.PowerW < 0 || *c.PowerW > 500):
		return "invalid power"
	case c.CPUMHz != nil && (*c.CPUMHz < 0 || *c.CPUMHz > 6000),
		c.GPUMHz != nil && (*c.GPUMHz < 0 || *c.GPUMHz > 4000):
		return "invalid clock"
	}
	return ""
}

func (s *service) cooling(profile string, locked error) *station.Cooling {
	if !s.config.Simulated {
		return nil
	}
	c := ReadCooling()
	if profile == safeProfile {
		c.Governor = "factory"
	}
	if locked != nil {
		c.Locked = true
		c.Reason = "restart after trial"
		if errors.Is(locked, safeBoot) {
			c.Reason = "safe boot"
		}
	}
	switch split := readLine("/run/simulated-memory"); split {
	case "512", "4096", "6144", "8192":
		c.MemoryMiB, _ = strconv.Atoi(split)
	}
	return &c
}

func (s *service) canTune(factory bool) error {
	if err := s.hardwareIsFree(); err != nil {
		return err
	}
	if s.config.Simulated && !factory {
		if c := ReadCooling(); c.Reason != "" {
			return refusal(c.Reason)
		}
	}
	return nil
}
