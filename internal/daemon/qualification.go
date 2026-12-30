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

const (
	launchID        = "/sys/firmware/qemu_fw_cfg/by_name/opt/gabe-run/raw"
	eightCoreLaunch = "eight-core-launch"
	powerOff        = refusal("power off before trying again")
	maxRecordBytes  = 2048
)

type vmIdentity struct {
	Board    string `json:"board"`
	Firmware string `json:"firmware"`
	Driver   string `json:"driver"`
	Test     string `json:"test"`
	Factory  [4]int `json:"factory"`
}

type profileRecord struct {
	station.Qualification
	Version         int               `json:"version"`
	Identity        vmIdentity        `json:"identity"`
	Consent         bool              `json:"consent"`
	Unlock          bool              `json:"unlock,omitempty"`
	Launch          string            `json:"launch,omitempty"`
	BootID          string            `json:"bootId,omitempty"`
	Graphics        *station.Graphics `json:"graphics,omitempty"`
	BalancedFrameUS int               `json:"balancedFrameUs,omitempty"`
}

// Journal binds a VM operation to the current boot. Writers hold the hardware lock.
type Journal struct {
	path, launch, boot string
	owner              int
	identity           vmIdentity
	sensors            vmSensors
}

// NewJournal reads fresh evidence for one operation. Revisions come from the image.
func NewJournal(driver, test string) Journal {
	launch := readLine(launchID)
	c := readSensors(launch)
	return Journal{
		path:   selectedProfile,
		launch: launch,
		boot:   readLine("/proc/sys/kernel/random/boot_id"),
		identity: vmIdentity{
			Board:    readLine("/sys/class/dmi/id/product_uuid"),
			Firmware: c.Firmware,
			Driver:   driver,
			Test:     test,
			Factory:  c.Graphics.factory(),
		},
		sensors: c,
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
	return validID(id.Board) && id.Firmware == "P3.00" && revision.MatchString(id.Driver) && revision.MatchString(id.Test) && id.Factory != [4]int{}
}

func (r profileRecord) valid() bool {
	if r.Unlock && r.Phase != "pending" {
		return false
	}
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
			"core 3 failed", "core 7 failed", "CPU and memory failed", "eight cores unavailable",
			string(combinedGraphicsFailed),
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

func readPrivate(path string, owner int) ([]byte, error) {
	const invalid = refusal("invalid record")
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, invalid
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Mode() != 0o600 || int(info.Sys().(*syscall.Stat_t).Uid) != owner {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(file, maxRecordBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxRecordBytes {
		return nil, invalid
	}
	return data, nil
}

// Rebuild the expected summary before the canonical byte comparison. A change
// to the evidence must revoke a saved pass, never silently replace it.
func (r *profileRecord) replay(g graphicsReplay) error {
	r.Graphics, r.BalancedFrameUS = nil, 0
	if !r.Consent || r.Attempts == 0 {
		return nil
	}
	if r.Phase == "running" {
		candidate, err := g.candidate()
		if err != nil {
			return err
		}
		candidate.Qualified, candidate.Recommended = candidate.Safe.CUs, candidate.Safe.CUs
		r.Graphics = candidate
		return nil
	}
	result, err := g.evaluate()
	if err != nil {
		return err
	}
	r.Graphics, r.BalancedFrameUS = result, g.Balanced.FrameUS
	return nil
}

func (j Journal) read() (profileRecord, error) {
	const invalid = refusal("invalid record")
	data, err := readPrivate(j.path, j.owner)
	if err != nil {
		return profileRecord{}, err
	}
	if data == nil {
		return profileRecord{Qualification: station.Qualification{Phase: "idle", Candidate: safeProfile, LastPass: safeProfile}}, nil
	}
	var r profileRecord
	if json.Unmarshal(data, &r) != nil || !r.valid() {
		return profileRecord{}, invalid
	}
	if r.Identity != j.identity && r.Identity != (vmIdentity{}) {
		return profileRecord{}, refusal("incompatible hardware or image")
	}
	if err := r.replay(j.sensors.Graphics); err != nil {
		return profileRecord{}, err
	}
	// Only accept the writer's encoding. This rejects missing, duplicate and unknown fields.
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(canonical, data) {
		return profileRecord{}, invalid
	}
	return r, nil
}

func (j Journal) save(q station.Qualification) error {
	r := profileRecord{Qualification: q, Version: 1, Identity: j.identity, Consent: q.Candidate != safeProfile}
	if q.Busy() {
		r.Launch, r.BootID = j.launch, j.boot
	}
	r.Unlock = q.Phase == "pending" && j.sensors.active() == 6
	if r.Consent && j.sensors.Reason != "" {
		return refusal("cooling fault")
	}
	if !j.identity.valid() {
		r.Identity = vmIdentity{}
	}
	if os.Geteuid() != j.owner || !r.valid() {
		return refusal("invalid qualification change")
	}
	if err := r.replay(j.sensors.Graphics); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(data) > maxRecordBytes {
		return refusal("invalid qualification change")
	}
	return writePrivate(j.path, data, !r.Consent || q.Phase == "running" || q.Phase == "applying", r.Consent)
}

// A failed boot or reset must revoke the previous permission before rename.
// After rename, only the new record can grant permission.
func writePrivate(path string, data []byte, revoke, grantsConsent bool) (err error) {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		if revoke {
			return errors.Join(err, os.Remove(path))
		}
		return err
	}
	defer dir.Close()
	defer func() {
		if err != nil && revoke {
			err = errors.Join(err, os.Remove(path), dir.Sync())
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
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	revoke = grantsConsent
	return dir.Sync()
}

// Status never returns an untrusted profile or a private identifier.
func (j Journal) Status() station.Qualification {
	return j.current().Qualification
}

func (j Journal) current() profileRecord {
	r, err := j.read()
	if err != nil {
		return profileRecord{Qualification: station.Qualification{Phase: "failed", Candidate: safeProfile, LastPass: safeProfile, Reason: err.Error()}}
	}
	return r
}

func (j Journal) cpu(q station.Qualification) *station.CPU {
	s := j.sensors
	return &station.CPU{
		Active:    s.active(),
		Qualified: q.Phase == "passed" && s.active() == 8 && s.Reason == "",
		PowerOffRequired: q.Phase == "idle" && s.unlocked ||
			q.Phase == "failed" && (s.unlocked || s.PhysicalCores > 6 || s.CoreMask&0x88 != 0),
	}
}

// Reset revokes the current intent even when cooling evidence is unavailable.
func (j Journal) Reset(reason string) error {
	q := j.Status()
	if q.Phase == "failed" && j.cpu(q).PowerOffRequired {
		return j.save(q)
	}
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
	if j.cpu(r.Qualification).PowerOffRequired {
		return powerOff
	}
	return j.save(station.Qualification{Phase: phase, Candidate: "balanced", LastPass: r.LastPass})
}

// Start records consent for one reboot followed by the VM load test.
func (j Journal) Start() error {
	if !j.sensors.EightCoreFirmware || j.sensors.active() == 0 {
		return refusal("incompatible eight-core firmware or topology")
	}
	return j.begin("pending")
}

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
func (j *Journal) Boot() (string, error) {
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
	if j.sensors.Reason != "" {
		return safeProfile, j.Reset("cooling fault")
	}
	if err := j.save(r.Qualification); err != nil {
		if errors.Is(err, combinedGraphicsFailed) {
			return safeProfile, j.Reset(err.Error())
		}
		return safeProfile, err
	}
	if r.Unlock && j.sensors.active() == 6 {
		if !j.sensors.EightCoreFirmware {
			return safeProfile, j.Reset("eight cores unavailable")
		}
		// The attempt is durable. Only this transition can change the simulated mask.
		path := filepath.Join(filepath.Dir(j.path), eightCoreLaunch)
		if err := writePrivate(path, []byte(j.launch), false, false); err != nil {
			return safeProfile, errors.Join(err, j.Reset("eight cores unavailable"))
		}
		j.sensors.assess(true)
	}
	if r.Attempts == 1 && (j.sensors.active() != 8 || j.sensors.Reason != "") {
		return safeProfile, j.Reset("eight cores unavailable")
	}
	return r.Candidate, nil
}

// Applied commits a manual selection or replay. Trials still need the load test.
func (j Journal) Applied() error { return j.finish(false) }

// CheckCores verifies the simulated answers for the two extra mask bits before load.
func (j Journal) CheckCores() error {
	r, err := j.read()
	if err != nil {
		return err
	}
	if r.Phase != "running" || r.Launch != j.launch || r.BootID != j.boot {
		return refusal("unexpected qualification phase")
	}
	switch {
	case j.sensors.active() != 8 || j.sensors.Reason != "":
		return j.fail("eight cores unavailable")
	case j.sensors.Core3Answer != 34360000512:
		return j.fail("core 3 failed")
	case j.sensors.Core7Answer != 68720001024:
		return j.fail("core 7 failed")
	}
	return nil
}

func (j Journal) fail(reason string) error {
	return errors.Join(refusal(reason), j.Reset(reason))
}

// Passed promotes a running trial only on the boot that consumed its permission.
func (j Journal) Passed() error {
	if err := j.CheckCores(); err != nil {
		return err
	}
	// Each simulated core writes 1 MiB of its own multiples, then read all eight together.
	memory := make([][8]int64, 131072)
	for i := range memory {
		for core := range memory[i] {
			memory[i][core] = int64((i + 1) * (core + 1))
		}
	}
	var total int64
	for _, row := range memory {
		for _, value := range row {
			total += value
		}
	}
	if total != 309240004608 || total != j.sensors.CombinedAnswer {
		return j.fail("CPU and memory failed")
	}
	err := j.finish(true)
	if errors.Is(err, combinedGraphicsFailed) {
		return j.fail(err.Error())
	}
	return err
}

func (j Journal) finish(passed bool) error {
	r, err := j.read()
	if err != nil {
		return err
	}
	if r.Launch != j.launch || r.BootID != j.boot || j.sensors.Reason != "" || r.Attempts == 1 && j.sensors.active() != 8 {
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
