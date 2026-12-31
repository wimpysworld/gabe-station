package daemon

import (
	"regexp"
	"strconv"

	"github.com/godbus/dbus/v5"
)

const (
	manager     = "org.freedesktop.systemd1"
	managerPath = dbus.ObjectPath("/org/freedesktop/systemd1")
)

var percentage = regexp.MustCompile(`(\d+)(?:\.\d+)?%`)

type systemd struct{ conn *dbus.Conn }

func (s systemd) failedUnits() *uint32 {
	var count uint32
	if err := s.conn.Object(manager, managerPath).StoreProperty(manager+".Manager.NFailedUnits", &count); err != nil {
		return nil
	}
	return &count
}

func (s systemd) start(unit string, restart bool) error {
	method := ".Manager.StartUnit"
	if restart {
		method = ".Manager.RestartUnit"
	}
	return s.conn.Object(manager, managerPath).Call(manager+method, 0, unit, "replace").Err
}

func (s systemd) state(unit string) (unitState, error) {
	state := unitState{progress: -1}
	var path dbus.ObjectPath
	if err := s.conn.Object(manager, managerPath).Call(manager+".Manager.LoadUnit", 0, unit).Store(&path); err != nil {
		return state, err
	}
	var generic, service map[string]dbus.Variant
	object := s.conn.Object(manager, path)
	const getAll = "org.freedesktop.DBus.Properties.GetAll"
	if err := object.Call(getAll, 0, manager+".Unit").Store(&generic); err != nil {
		return state, err
	}
	if err := object.Call(getAll, 0, manager+".Service").Store(&service); err != nil {
		return state, err
	}

	active, _ := generic["ActiveState"].Value().(string)
	job, _ := generic["Job"].Value().([]any)
	pending := false
	if len(job) > 0 {
		id, _ := job[0].(uint32)
		pending = id != 0
	}
	state.busy = pending || (active != "active" && active != "inactive" && active != "failed")
	// systemd forgets the conditions and the result of a unit that has finished well.
	condition, _ := generic["ConditionResult"].Value().(bool)
	evaluated, _ := generic["ConditionTimestamp"].Value().(uint64)
	result, _ := service["Result"].Value().(string)
	state.succeeded = active != "failed" && result == "success" && (condition || evaluated == 0)
	text, _ := service["StatusText"].Value().(string)
	if match := percentage.FindStringSubmatch(text); match != nil {
		state.progress, _ = strconv.Atoi(match[1])
	}
	return state, nil
}
