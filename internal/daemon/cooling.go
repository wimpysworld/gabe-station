package daemon

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/wimpysworld/gabe-station/internal/station"
)

type topology struct {
	CoreMask      int `json:"coreMask"`
	PhysicalCores int `json:"physicalCores"`
	SMUBytes      int `json:"smuBytes"`
}

type vmSensors struct {
	station.Cooling
	topology
	AfterUnlock       topology       `json:"afterUnlock"`
	EightCoreFirmware bool           `json:"eightCoreFirmware"`
	Core3Answer       int64          `json:"core3Answer"`
	Core7Answer       int64          `json:"core7Answer"`
	CombinedAnswer    int64          `json:"combinedAnswer"`
	Graphics          graphicsReplay `json:"graphics"`
	unlocked          bool
}

func (t topology) active() int {
	if t.CoreMask == 0x77 && t.PhysicalCores == 6 || t.CoreMask == 0xff && t.PhysicalCores == 8 {
		return t.PhysicalCores
	}
	return 0
}

// ReadCooling is the VM preflight for both the service and the systemd units.
func ReadCooling() station.Cooling {
	return readSensors(readLine(launchID)).Cooling
}

func readSensors(launch string) vmSensors {
	marker, err := readPrivate(filepath.Join(filepath.Dir(selectedProfile), eightCoreLaunch), 0)
	if err != nil || marker != nil && !validID(string(marker)) {
		return vmSensors{Cooling: station.Cooling{Reason: "invalid CPU state"}}
	}
	unlocked := marker != nil && string(marker) == launch
	data, err := os.ReadFile("/run/simulated-sensors.json")
	if err != nil {
		return vmSensors{Cooling: station.Cooling{Reason: "sensors missing"}, unlocked: unlocked}
	}
	return assessCooling(data, unlocked)
}

func assessCooling(data []byte, unlocked bool) vmSensors {
	var c vmSensors
	if json.Unmarshal(data, &c) != nil {
		return vmSensors{Cooling: station.Cooling{Reason: "invalid sensor data"}, unlocked: unlocked}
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
	c.assess(unlocked)
	return c
}

func (s *vmSensors) assess(unlocked bool) {
	s.unlocked = unlocked
	if unlocked {
		s.topology = s.AfterUnlock
	}
	// An incompatible SMU table can put plausible numbers at the wrong offsets.
	switch n := s.active(); {
	case n == 0 || s.unlocked && n != 8:
		s.Reason = "unexpected CPU topology"
	case n == 8 && !s.EightCoreFirmware:
		s.Reason = "incompatible eight-core firmware"
	case n == 6 && s.SMUBytes != 116 || n == 8 && s.SMUBytes != 136:
		s.Reason = "incompatible SMU layout"
	case s.Board != "BC-250":
		s.Reason = "unknown board"
	case s.Firmware != "P3.00":
		s.Reason = "unknown firmware"
	case s.Modified == nil:
		s.Reason = "firmware modifications unknown"
	case *s.Modified:
		s.Reason = "modified firmware"
	default:
		s.Reason = coolingFault(s.Cooling)
		return
	}
	s.CPUC, s.GPUC = nil, nil
}

// These limits reject impossible or unsafe VM fixtures. They are not board settings.
func coolingFault(c station.Cooling) string {
	switch {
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
	case unsafeTemperature(*c.CPUC) || unsafeTemperature(*c.GPUC):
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

func cooling(c station.Cooling, profile string, locked error) *station.Cooling {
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
	if j := s.config.Journal(); j != nil && !factory {
		if j.cpu(j.Status()).PowerOffRequired {
			return powerOff
		}
		if j.sensors.Reason != "" {
			return refusal(j.sensors.Reason)
		}
	}
	return nil
}
