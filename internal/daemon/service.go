// Package daemon runs the operations of the console for authorised clients.
package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"github.com/wimpysworld/gabe-station/internal/station"
)

const (
	runtimeDirectory = "/run/gabe-station"
	selectedProfile  = "/storage/system/profiles/selected"
	liveTrial        = "/run/simulated-qualification"
	// The boot loader sets this variable when it counts the start, so the release is on trial.
	countedStart = "/sys/firmware/efi/efivars/LoaderBootCountPath-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f"
	safeProfile  = "safe"
	safeBoot     = refusal("the console runs in safe mode")
	policyAction = "world.wimpys.gabestation."
)

// Config is what the image offers. Nix writes it, so a client can only name what is in it.
type Config struct {
	Release      string            `json:"release"`
	ReleaseNotes string            `json:"releaseNotes"`
	Updates      bool              `json:"updates"`
	Simulated    bool              `json:"simulated"`
	Driver       string            `json:"driver"`
	Test         string            `json:"test"`
	Profiles     map[string]string `json:"profiles"`
	Tests        map[string]string `json:"tests"`
}

// Journal opens a fresh view of the VM trial if the image contains both operations.
func (c Config) Journal() *Journal {
	_, balanced := c.Profiles["balanced"]
	_, load := c.Tests["load"]
	if !c.Simulated || !balanced || !load {
		return nil
	}
	j := NewJournal(c.Driver, c.Test)
	return &j
}

// Busy keeps a live trial exclusive even if the journal or firmware becomes unreadable.
func (j Journal) Busy() bool {
	_, err := os.Stat(liveTrial)
	return !errors.Is(err, os.ErrNotExist) || j.Status().Busy()
}

type service struct {
	conn   *dbus.Conn
	config Config
	jobs   *jobs
}

// refusal explains why the console does not do what an authorised client asks.
type refusal string

func (r refusal) Error() string { return string(r) }

// Run offers the service on the system bus until the bus closes.
func Run(config Config) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()

	s := &service{conn: conn, config: config}
	s.jobs = &jobs{
		units:      systemd{conn},
		operations: operations(config),
		record:     filepath.Join(runtimeDirectory, "job.json"),
		result:     s.result,
		changed: func() {
			if err := conn.Emit(station.Path, station.Name+".Changed"); err != nil {
				log.Printf("could not signal a change: %v", err)
			}
		},
		interval: 250 * time.Millisecond,
	}
	if err := s.jobs.recover(); err != nil {
		return err
	}

	if err := conn.Export(s, station.Path, station.Name); err != nil {
		return err
	}
	node := &introspect.Node{Interfaces: []introspect.Interface{
		introspect.IntrospectData,
		{Name: station.Name, Methods: introspect.Methods(s), Signals: []introspect.Signal{{Name: "Changed"}}},
	}}
	if err := conn.Export(introspect.NewIntrospectable(node), station.Path, "org.freedesktop.DBus.Introspectable"); err != nil {
		return err
	}
	reply, err := conn.RequestName(station.Name, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return errors.New("another process owns " + station.Name)
	}
	<-conn.Context().Done()
	return errors.New("the system bus closed")
}

func operations(config Config) []operation {
	var all []operation
	if config.Updates {
		all = append(all,
			operation{name: "check", unit: "gabe-station-update@check.service"},
			operation{name: "stage", unit: "gabe-station-update@stage.service"},
			operation{name: "rollback", unit: "gabe-station-rollback.service"})
	}
	for name := range config.Profiles {
		all = append(all, operation{name: "profile", argument: name, unit: "gabe-station-profile.service", restart: true})
	}
	for name := range config.Tests {
		all = append(all, operation{name: "test", argument: name, unit: "gabe-station-test-" + name + ".service"})
	}
	return all
}

func (s *service) result(op operation, succeeded bool) string {
	switch op.name {
	case "profile":
		return op.argument
	case "test":
		if succeeded {
			return "passed"
		}
		return "failed"
	case "rollback":
		if !succeeded {
			return "failed"
		}
	}
	return readLine(filepath.Join(runtimeDirectory, "state"))
}

func readLine(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func (s *service) releases() releases {
	names, _ := os.ReadFile(filepath.Join(runtimeDirectory, "releases"))
	return parseReleases(string(names), s.config.Release)
}

func gameStorage() *station.Storage {
	// /home is a bind mount from /storage. Never report the root file system.
	var root, storage, player syscall.Stat_t
	if syscall.Stat("/", &root) != nil || syscall.Stat("/storage", &storage) != nil ||
		syscall.Stat("/home/player", &player) != nil || storage.Dev == root.Dev || storage.Dev != player.Dev {
		return nil
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/storage", &fs) != nil || fs.Frsize <= 0 || fs.Blocks == 0 {
		return nil
	}
	size := uint64(fs.Frsize)
	return &station.Storage{TotalBytes: fs.Blocks * size, AvailableBytes: fs.Bavail * size}
}

func (s *service) status() station.Status {
	disk := s.releases()
	profile := safeProfile
	var qualification *station.Qualification
	var cpu *station.CPU
	var graphics *station.Graphics
	j := s.config.Journal()
	if j != nil {
		r := j.current()
		qualification = &r.Qualification
		cpu = j.cpu(r.Qualification)
		profile = r.Profile()
		graphics = r.Graphics
	} else if !s.config.Simulated {
		profile = readLine(selectedProfile)
	}
	locked := s.hardwareIsFree()
	if _, ok := s.config.Profiles[profile]; !ok || locked != nil {
		profile = safeProfile
	}
	var readings *station.Cooling
	if j != nil {
		readings = cooling(j.sensors.Cooling, profile, locked)
		if graphics == nil || profile == safeProfile || readings.Reason != "" || cpu.Active != 8 {
			graphics = j.sensors.Graphics.baseline()
		}
	}
	update := readLine(filepath.Join(runtimeDirectory, "state"))
	var notes struct {
		Version      string
		ReleaseNotes string
	}
	data, err := os.ReadFile(filepath.Join(runtimeDirectory, "notes.json"))
	if err != nil || json.Unmarshal(data, &notes) != nil ||
		(update != "available "+notes.Version && update != "staged "+notes.Version) {
		notes.ReleaseNotes = ""
	}
	return station.Status{
		Release:       s.config.Release,
		Next:          disk.next,
		Previous:      disk.previous,
		Trial:         disk.trial,
		Update:        update,
		ReleaseNotes:  s.config.ReleaseNotes,
		UpdateNotes:   notes.ReleaseNotes,
		Profile:       profile,
		Profiles:      s.config.Profiles,
		Tests:         s.config.Tests,
		Cooling:       readings,
		CPU:           cpu,
		Graphics:      graphics,
		Qualification: qualification,
		Job:           s.jobs.snapshot(),
		Simulated:     s.config.Simulated,
		Storage:       gameStorage(),
		FailedUnits:   systemd{s.conn}.failedUnits(),
	}
}

// authorise asks polkit whether the sender can do this. It never opens a password dialogue.
func (s *service) authorise(sender dbus.Sender, action string) error {
	subject := struct {
		Kind    string
		Details map[string]dbus.Variant
	}{"system-bus-name", map[string]dbus.Variant{"name": dbus.MakeVariant(string(sender))}}
	var answer struct {
		Authorised, Challenge bool
		Details               map[string]string
	}
	err := s.conn.Object("org.freedesktop.PolicyKit1", "/org/freedesktop/PolicyKit1/Authority").
		Call("org.freedesktop.PolicyKit1.Authority.CheckAuthorization", 0, subject, policyAction+action, map[string]string{}, uint32(0), "").
		Store(&answer)
	if err != nil {
		return fmt.Errorf("polkit did not answer: %w", err)
	}
	if !answer.Authorised {
		return errNotAuthorised
	}
	return nil
}

var errNotAuthorised = errors.New("you are not authorised to do this")

func reply(err error) *dbus.Error {
	if err == nil {
		return nil
	}
	name := station.ErrFailed
	var refused refusal
	switch {
	case errors.Is(err, errNotAuthorised):
		name = station.ErrNotAuthorised
	case errors.Is(err, errBusy):
		name = station.ErrBusy
	case errors.As(err, &refused):
		name = station.ErrRefused
	}
	return dbus.NewError(name, []any{err.Error()})
}

func (s *service) request(sender dbus.Sender, name, argument string, prepare func() error) (string, *dbus.Error) {
	if err := s.authorise(sender, name); err != nil {
		return "", reply(err)
	}
	id, err := s.jobs.request(name, argument, func() error {
		if j := s.config.Journal(); j != nil && j.Busy() {
			return errBusy
		}
		return prepare()
	})
	if err == nil {
		log.Printf("%s requested %s %s: job %s", sender, name, argument, id)
	}
	return id, reply(err)
}

func ready() error { return nil }

// Status returns a station.Status as JSON. Everyone can read it.
func (s *service) Status() (string, *dbus.Error) {
	data, err := json.Marshal(s.status())
	return string(data), reply(err)
}

// Check looks for a newer release.
func (s *service) Check(sender dbus.Sender) (string, *dbus.Error) {
	return s.request(sender, "check", "", ready)
}

// Stage installs the newest release in the free slot. It never restarts the console.
func (s *service) Stage(sender dbus.Sender) (string, *dbus.Error) {
	return s.request(sender, "stage", "", ready)
}

// Rollback makes the previous release the next one to start.
func (s *service) Rollback(sender dbus.Sender) (string, *dbus.Error) {
	return s.request(sender, "rollback", "", func() error {
		if s.releases().previous == "" {
			return refusal("there is no previous release")
		}
		return nil
	})
}

// SetProfile selects and applies a hardware profile.
func (s *service) SetProfile(name string, sender dbus.Sender) (string, *dbus.Error) {
	return s.request(sender, "profile", name, func() error {
		if err := s.canTune(name == safeProfile); err != nil {
			return err
		}
		return writeFile(filepath.Join(runtimeDirectory, "profile"), []byte(name+"\n"))
	})
}

// RunTest runs a hardware test.
func (s *service) RunTest(name string, sender dbus.Sender) (string, *dbus.Error) {
	return s.request(sender, "test", name, func() error { return s.canTune(false) })
}

// BootMode reads the same restrictions as gabeStation.experiments.
func BootMode() (safe, counted bool) {
	_, err := os.Stat(countedStart)
	return slices.Contains(strings.Fields(readLine("/proc/cmdline")), "gabe.safe"), err == nil
}

func (s *service) hardwareIsFree() error {
	safe, counted := BootMode()
	if counted {
		return refusal("this release started on trial, so restart the console after its confirmation")
	}
	if safe {
		return safeBoot
	}
	return nil
}

// Restart restarts the console. The client names the release that the player has confirmed.
func (s *service) Restart(release string, sender dbus.Sender) *dbus.Error {
	if err := s.authorise(sender, "restart"); err != nil {
		return reply(err)
	}
	return reply(s.jobs.exclusive(func() error {
		if j := s.config.Journal(); j != nil && j.Busy() {
			return errBusy
		}
		if next := s.releases().next; release != next {
			return refusal(fmt.Sprintf("release %q starts next, not %q", next, release))
		}
		return s.reboot()
	}))
}

func (s *service) reboot() error {
	return s.conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").
		Call("org.freedesktop.login1.Manager.Reboot", 0, false).Err
}

// Qualify records consent to restart and test the simulated balanced profile once.
func (s *service) Qualify(confirmation string, sender dbus.Sender) *dbus.Error {
	if err := s.authorise(sender, "qualify"); err != nil {
		return reply(err)
	}
	if confirmation != "confirm" {
		return reply(refusal("qualification requires confirmation"))
	}
	if !s.config.Simulated {
		return reply(refusal("qualification is not available"))
	}
	return reply(s.jobs.exclusive(func() error {
		// Also exclude direct systemd requests and the cooling monitor.
		for _, path := range []string{runtimeDirectory + "/lock", "/run/simulated-hardware.lock"} {
			file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			defer file.Close()
			if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
				if errors.Is(err, syscall.EWOULDBLOCK) {
					return errBusy
				}
				return err
			}
		}
		j := s.config.Journal()
		if j == nil {
			return refusal("qualification is not available")
		}
		if j.Busy() {
			return errBusy
		}
		if err := s.canTune(false); err != nil {
			return err
		}
		if disk := s.releases(); disk.trial || disk.next != s.config.Release {
			return refusal("release change pending")
		}
		if err := os.WriteFile(liveTrial, nil, 0o600); err != nil {
			return err
		}
		if err := j.Start(); err != nil {
			return errors.Join(err, os.Remove(liveTrial))
		}
		if err := s.reboot(); err != nil {
			return errors.Join(err, j.Reset("restart failed"), os.Remove(liveTrial))
		}
		s.jobs.changed()
		return nil
	}))
}

// Diagnostics returns a report without private data.
func (s *service) Diagnostics(sender dbus.Sender) (string, *dbus.Error) {
	if err := s.authorise(sender, "diagnostics"); err != nil {
		return "", reply(err)
	}
	status := s.status()
	data, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return "", reply(err)
	}
	return diagnostics(string(data), status.Summary().Advice), nil
}
