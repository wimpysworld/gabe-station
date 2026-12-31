// Package station holds the D-Bus interface that gabe-stationd offers to its clients.
package station

import (
	"encoding/json"
	"fmt"

	"github.com/godbus/dbus/v5"
)

// The number at the end is the version. An incompatible change needs a new name.
const (
	Name = "world.wimpys.GabeStation1"
	Path = dbus.ObjectPath("/world/wimpys/GabeStation1")

	ErrNotAuthorised = Name + ".Error.NotAuthorised"
	ErrBusy          = Name + ".Error.Busy"
	ErrRefused       = Name + ".Error.Refused"
	ErrFailed        = Name + ".Error.Failed"
)

// States of a job.
const (
	Running = "running"
	Done    = "done"
	Failed  = "failed"
)

// Job is the newest operation. It outlives the client that requested it, and the service.
type Job struct {
	ID        string `json:"id"`
	Operation string `json:"operation"`
	Argument  string `json:"argument,omitempty"`
	State     string `json:"state"`
	// Progress is in per cent. It is -1 when the operation does not report any.
	Progress int    `json:"progress"`
	Result   string `json:"result,omitempty"`
}

// Cooling reports simulated board evidence and readings. A nil reading is unavailable.
type Cooling struct {
	Board        string `json:"board"`
	Firmware     string `json:"firmware"`
	Modified     *bool  `json:"modified"`
	FrequencyFix string `json:"frequencyFix"`
	IdleFix      string `json:"idleFix"`
	Governor     string `json:"governor"`
	FanOwner     string `json:"fanOwner"`
	FanRPM       *int   `json:"fanRPM"`
	CPUC         *int   `json:"cpuC"`
	GPUC         *int   `json:"gpuC"`
	CPUMHz       *int   `json:"cpuMHz"`
	GPUMHz       *int   `json:"gpuMHz"`
	Utilisation  *int   `json:"utilisation"`
	PowerW       *int   `json:"powerW"`
	Throttled    *bool  `json:"throttled"`
	MemoryMiB    int    `json:"memoryMiB"`
	Locked       bool   `json:"locked"`
	Reason       string `json:"reason"`
}

// CPU distinguishes the physical cores present in the VM from a current pass.
type CPU struct {
	Active           int  `json:"active"`
	Qualified        bool `json:"qualified"`
	PowerOffRequired bool `json:"powerOffRequired"`
}

// Graphics reports simulated compute unit counts, not physical board settings.
type Graphics struct {
	Active      int             `json:"active"`
	Qualified   int             `json:"qualified"`
	Recommended int             `json:"recommended"`
	Maximum     int             `json:"maximum"`
	Safe        GraphicsProfile `json:"safe"`
	Balanced    GraphicsProfile `json:"balanced"`
	Performance GraphicsProfile `json:"performance"`
	Excluded    []PairExclusion `json:"excluded"`
}

// GraphicsProfile uses two compute units per mask bit. FrameUS is the sustained frame time in microseconds.
type GraphicsProfile struct {
	Mask    [4]int `json:"mask"`
	CUs     int    `json:"cus"`
	FrameUS int    `json:"frameUs"`
	Reason  string `json:"reason,omitempty"`
}

// PairExclusion identifies a failed isolated test by zero-based group and bit.
type PairExclusion struct {
	Group  int    `json:"group"`
	Bit    int    `json:"bit"`
	Reason string `json:"reason"`
}

// Qualification reports the VM trial without the identifiers in its journal.
type Qualification struct {
	Phase     string `json:"phase"`
	Candidate string `json:"candidate"`
	LastPass  string `json:"lastPass"`
	Attempts  int    `json:"attempts"`
	Reason    string `json:"reason"`
}

// Busy reports whether a change or a planned restart excludes other operations.
func (q Qualification) Busy() bool {
	return q.Phase == "pending" || q.Phase == "running" || q.Phase == "applying"
}

// Profile reports the selection, not the result of the last qualification.
func (q Qualification) Profile() string {
	switch q.Phase {
	case "selected", "passed", "running":
		return q.Candidate
	default:
		return "safe"
	}
}

// Storage describes the file system shared by games and saves.
type Storage struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
}

// Status is what the console knows without a network.
type Status struct {
	// Release runs now, Next starts after a restart, and Previous is the target of a rollback.
	Release  string `json:"release"`
	Next     string `json:"next"`
	Previous string `json:"previous,omitempty"`
	// Trial is true until the health checks confirm the running release.
	Trial bool `json:"trial"`
	// Update is the last result of the updater, such as "staged 2".
	Update        string            `json:"update,omitempty"`
	ReleaseNotes  string            `json:"releaseNotes,omitempty"`
	UpdateNotes   string            `json:"updateNotes,omitempty"`
	Profile       string            `json:"profile"`
	Profiles      map[string]string `json:"profiles"`
	Tests         map[string]string `json:"tests"`
	Cooling       *Cooling          `json:"cooling,omitempty"`
	CPU           *CPU              `json:"cpu,omitempty"`
	Graphics      *Graphics         `json:"graphics,omitempty"`
	Qualification *Qualification    `json:"qualification,omitempty"`
	Job           *Job              `json:"job,omitempty"`
	Simulated     bool              `json:"simulated"`
	Storage       *Storage          `json:"storage"`
	FailedUnits   *uint32           `json:"failedUnits"`
}

// Summary is the offline information that both clients show to the player.
type Summary struct {
	Boot, Storage, FailedUnits, Advice string
}

// Summary keeps missing readings distinct from a full disk or a confirmed release.
func (s Status) Summary() Summary {
	const missing = "Unavailable"
	result := Summary{Boot: missing, Storage: missing, FailedUnits: missing}
	switch {
	case s.Trial:
		result.Boot = "On trial"
	case s.Release != "" && s.Next != "" && (s.Next == s.Release || s.Previous == s.Release):
		result.Boot = "Confirmed"
	case s.Release != "" && s.Update == "rejected "+s.Release:
		result.Boot = "Rejected"
	}
	if disk := s.Storage; disk != nil {
		result.Storage = capacity(disk.AvailableBytes) + " free of " + capacity(disk.TotalBytes)
	}
	if s.FailedUnits != nil {
		result.FailedUnits = fmt.Sprint(*s.FailedUnits)
	}
	switch {
	case s.FailedUnits != nil && *s.FailedUnits > 0:
		result.Advice = "Check the failed units before restarting."
	case s.Storage != nil && s.Storage.AvailableBytes == 0:
		result.Advice = "Free space in Steam under Settings > Storage."
	case s.Trial:
		result.Advice = "Wait for the release checks to finish."
	case result.Boot == missing || s.Storage == nil || s.FailedUnits == nil:
		result.Advice = "Check the missing readings before restarting."
	default:
		result.Advice = "Review the report before sharing it."
	}
	return result
}

func capacity(bytes uint64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	n := float64(bytes) / 1024
	unit := "KiB"
	for _, next := range []string{"MiB", "GiB", "TiB"} {
		if n < 1024 {
			break
		}
		n, unit = n/1024, next
	}
	return fmt.Sprintf("%.1f %s", n, unit)
}

// Client calls the service.
type Client struct{ object dbus.BusObject }

// Connect opens the system bus. The bus starts the service when needed.
func Connect() (*Client, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, err
	}
	return &Client{conn.Object(Name, Path)}, nil
}

// Call runs a method that takes strings and returns at most one string.
func (c *Client) Call(method string, arguments ...string) (string, error) {
	values := make([]any, len(arguments))
	for i, argument := range arguments {
		values[i] = argument
	}
	call := c.object.Call(Name+"."+method, 0, values...)
	if call.Err != nil {
		return "", call.Err
	}
	if len(call.Body) == 0 {
		return "", nil
	}
	answer, ok := call.Body[0].(string)
	if !ok {
		return "", fmt.Errorf("%s returned %T", method, call.Body[0])
	}
	return answer, nil
}

// Status reads the state of the console.
func (c *Client) Status() (Status, error) {
	var status Status
	text, err := c.Call("Status")
	if err == nil {
		err = json.Unmarshal([]byte(text), &status)
	}
	return status, err
}
