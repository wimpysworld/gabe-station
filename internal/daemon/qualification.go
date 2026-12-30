package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/wimpysworld/gabe-station/internal/station"
)

type vmIdentity struct {
	Board    string `json:"board"`
	Firmware string `json:"firmware"`
	Driver   string `json:"driver"`
	Test     string `json:"test"`
}

type profileRecord struct {
	station.Qualification
	Version  int        `json:"version"`
	Identity vmIdentity `json:"identity"`
	Consent  bool       `json:"consent"`
	Launch   string     `json:"launch,omitempty"`
	BootID   string     `json:"bootId,omitempty"`
}

// Journal binds a VM operation to the current boot. Writers hold the hardware lock.
type Journal struct {
	path, launch, boot string
	owner              int
	identity           vmIdentity
	coolingFault       bool
}

// NewJournal reads fresh evidence for one operation. Revisions come from the image.
func NewJournal(driver, test string) Journal {
	c := ReadCooling()
	return Journal{
		path:   selectedProfile,
		launch: readLine("/sys/firmware/qemu_fw_cfg/by_name/opt/gabe-run/raw"),
		boot:   readLine("/proc/sys/kernel/random/boot_id"),
		identity: vmIdentity{
			Board:    readLine("/sys/class/dmi/id/product_uuid"),
			Firmware: c.Firmware,
			Driver:   driver,
			Test:     test,
		},
		coolingFault: c.Reason != "",
	}
}

var (
	uuid     = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	revision = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
)

func validID(id string) bool {
	return uuid.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}

func (id vmIdentity) valid() bool {
	return validID(id.Board) && id.Firmware == "P3.00" && revision.MatchString(id.Driver) && revision.MatchString(id.Test)
}

func (r profileRecord) valid() bool {
	if r.Version != 1 || r.LastPass != safeProfile && r.LastPass != "balanced" || r.Attempts < 0 || r.Attempts > 1 {
		return false
	}
	if r.Busy() {
		if !validID(r.Launch) || !validID(r.BootID) {
			return false
		}
	} else if r.Launch != "" || r.BootID != "" {
		return false
	}
	if !r.Consent {
		if r.Candidate != safeProfile {
			return false
		}
		switch r.Reason {
		case "":
			return r.Phase == "idle" && r.Attempts == 0
		case "safe boot", "restart failed", "cooling fault", "profile failed", "load failed",
			"interrupted", "incompatible hardware or image", "invalid record":
			return r.Phase == "failed"
		}
		return false
	}
	if !r.Identity.valid() || r.Candidate != "balanced" || r.Reason != "" {
		return false
	}
	switch r.Phase {
	case "pending", "selected":
		return r.Attempts == 0
	case "running":
		return r.Attempts == 1
	case "passed":
		return r.Attempts == 1 && r.LastPass == r.Candidate
	case "applying":
		return r.Attempts == 0 || r.LastPass == r.Candidate
	}
	return false
}

func (j Journal) read() (profileRecord, error) {
	const invalid = refusal("invalid record")
	file, err := os.OpenFile(j.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return profileRecord{Qualification: station.Qualification{Phase: "idle", Candidate: safeProfile, LastPass: safeProfile}}, nil
	}
	if err != nil {
		return profileRecord{}, invalid
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Mode() != 0o600 || int(info.Sys().(*syscall.Stat_t).Uid) != j.owner {
		return profileRecord{}, invalid
	}
	var r profileRecord
	data, err := io.ReadAll(io.LimitReader(file, 1025))
	if err != nil || len(data) > 1024 || json.Unmarshal(data, &r) != nil || !r.valid() {
		return profileRecord{}, invalid
	}
	// Only accept the writer's encoding. This rejects missing, duplicate and unknown fields.
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(canonical, data) {
		return profileRecord{}, invalid
	}
	if r.Identity != j.identity && r.Identity != (vmIdentity{}) {
		return profileRecord{}, refusal("incompatible hardware or image")
	}
	return r, nil
}

func (j Journal) save(q station.Qualification) (err error) {
	r := profileRecord{Qualification: q, Version: 1, Identity: j.identity, Consent: q.Candidate != safeProfile}
	if q.Busy() {
		r.Launch, r.BootID = j.launch, j.boot
	}
	if r.Consent && j.coolingFault {
		return refusal("cooling fault")
	}
	if !j.identity.valid() {
		r.Identity = vmIdentity{}
	}
	if os.Geteuid() != j.owner || !r.valid() {
		return refusal("invalid qualification change")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	// Before rename, a failed boot or reset must revoke the previous permission.
	revoke := !r.Consent || q.Phase == "running" || q.Phase == "applying"
	dir, err := os.Open(filepath.Dir(j.path))
	if err != nil {
		if revoke {
			return errors.Join(err, os.Remove(j.path))
		}
		return err
	}
	defer dir.Close()
	defer func() {
		if err != nil && revoke {
			err = errors.Join(err, os.Remove(j.path), dir.Sync())
		}
	}()
	file, err := os.CreateTemp(dir.Name(), ".selected-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), j.path); err != nil {
		return err
	}
	// After rename, only the new record can grant permission.
	revoke = r.Consent
	return dir.Sync()
}

// Status never returns an untrusted profile or a private identifier.
func (j Journal) Status() station.Qualification {
	r, err := j.read()
	if err != nil {
		return station.Qualification{Phase: "failed", Candidate: safeProfile, LastPass: safeProfile, Reason: err.Error()}
	}
	return r.Qualification
}

// Reset revokes the current intent even when cooling evidence is unavailable.
func (j Journal) Reset(reason string) error {
	q := j.Status()
	q.Phase, q.Candidate, q.Reason = "failed", safeProfile, reason
	if reason == "" {
		q.Phase, q.Attempts = "idle", 0
	}
	return j.save(q)
}

func (j Journal) begin(phase string) error {
	r, err := j.read()
	if err != nil {
		return err
	}
	if r.Busy() {
		return errBusy
	}
	return j.save(station.Qualification{Phase: phase, Candidate: "balanced", LastPass: r.LastPass})
}

// Start records consent for one reboot followed by the VM load test.
func (j Journal) Start() error { return j.begin("pending") }

// Select records a manual choice before its script runs. It never grants a pass.
func (j Journal) Select(name string) error {
	switch name {
	case safeProfile:
		return j.Reset("")
	case "balanced":
		return j.begin("applying")
	}
	return refusal("unknown profile")
}

// Boot consumes the reboot permission before the driver can see the candidate.
func (j Journal) Boot() (string, error) {
	r, err := j.read()
	if err != nil {
		return safeProfile, j.Reset(err.Error())
	}
	switch r.Phase {
	case "idle", "failed":
		return safeProfile, nil
	case "pending":
		if r.Launch != j.launch || r.BootID == j.boot {
			return safeProfile, j.Reset("interrupted")
		}
		r.Phase, r.Attempts = "running", 1
	case "selected", "passed":
		r.Phase = "applying"
	default:
		return safeProfile, j.Reset("interrupted")
	}
	if !validID(j.boot) || !validID(j.launch) {
		return safeProfile, j.Reset("incompatible hardware or image")
	}
	if j.coolingFault {
		return safeProfile, j.Reset("cooling fault")
	}
	if err := j.save(r.Qualification); err != nil {
		return safeProfile, err
	}
	return r.Candidate, nil
}

// Applied commits a manual selection or replay. Trials still need the load test.
func (j Journal) Applied() error { return j.finish(false) }

// Passed promotes a running trial only on the boot that consumed its permission.
func (j Journal) Passed() error { return j.finish(true) }

func (j Journal) finish(passed bool) error {
	r, err := j.read()
	if err != nil {
		return err
	}
	if r.Launch != j.launch || r.BootID != j.boot || j.coolingFault {
		return refusal("qualification conditions changed")
	}
	switch {
	case r.Phase == "running" && !passed:
		return nil
	case r.Phase == "running":
		r.Phase, r.LastPass = "passed", r.Candidate
	case r.Phase == "applying" && !passed:
		r.Phase = "selected"
		if r.Attempts == 1 {
			r.Phase = "passed"
		}
	default:
		return refusal("unexpected qualification phase")
	}
	return j.save(r.Qualification)
}
