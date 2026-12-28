package daemon

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"os"
	"sync"
	"time"

	"github.com/wimpysworld/gabe-station/internal/station"
)

var errBusy = errors.New("another operation is running")

// operation is a request that a systemd unit carries out.
type operation struct {
	name, argument, unit string
	// restart is for a unit that stays active after it has finished.
	restart bool
}

type unitState struct {
	busy, succeeded bool
	progress        int
}

// units starts and observes systemd units. systemd owns each writer, so a writer survives a
// restart of this service.
type units interface {
	start(unit string, restart bool) error
	state(unit string) (unitState, error)
}

// jobs runs one operation at a time.
type jobs struct {
	units      units
	operations []operation
	record     string
	result     func(operation, bool) string
	changed    func()
	interval   time.Duration

	mutex   sync.Mutex
	current *station.Job
}

// recover continues with the job that ran, or had finished, when the service stopped.
func (j *jobs) recover() error {
	j.mutex.Lock()
	defer j.mutex.Unlock()

	var last station.Job
	if data, err := os.ReadFile(j.record); err == nil {
		if err := json.Unmarshal(data, &last); err != nil {
			log.Printf("ignored the job record: %v", err)
		} else {
			j.current = &last
		}
	}
	if err := j.adopt(); err != nil && !errors.Is(err, errBusy) {
		return err
	}
	if j.running() {
		if op, ok := j.find(j.current.Operation, j.current.Argument); ok {
			go j.watch(op, j.current.ID)
		} else {
			j.current.State = station.Failed
		}
	}
	return nil
}

func (j *jobs) find(name, argument string) (operation, bool) {
	for _, op := range j.operations {
		if op.name == name && op.argument == argument {
			return op, true
		}
	}
	return operation{}, false
}

// adopt makes a busy unit the current job, also when something else started it.
func (j *jobs) adopt() error {
	if j.running() {
		if op, ok := j.find(j.current.Operation, j.current.Argument); ok {
			if state, err := j.units.state(op.unit); err != nil || state.busy {
				return err
			}
		}
	}
	for _, op := range j.operations {
		state, err := j.units.state(op.unit)
		if err != nil {
			return err
		}
		if !state.busy {
			continue
		}
		// The console applies a profile when it starts. Its unit does not tell which one.
		if op.restart {
			return errBusy
		}
		j.set(newJob(op))
		return nil
	}
	return nil
}

func newJob(op operation) *station.Job {
	return &station.Job{ID: rand.Text(), Operation: op.name, Argument: op.argument, State: station.Running, Progress: -1}
}

func (j *jobs) running() bool { return j.current != nil && j.current.State == station.Running }

// request starts an operation, or returns the job that already does the same. prepare runs only
// when a new job starts.
func (j *jobs) request(name, argument string, prepare func() error) (string, error) {
	op, ok := j.find(name, argument)
	if !ok {
		return "", errors.New("this console has no such operation")
	}

	j.mutex.Lock()
	defer j.mutex.Unlock()
	if !j.running() {
		if err := j.adopt(); err != nil {
			return "", err
		}
		if j.running() {
			adopted, _ := j.find(j.current.Operation, j.current.Argument)
			go j.watch(adopted, j.current.ID)
		}
	}
	if j.running() {
		if j.current.Operation == name && j.current.Argument == argument {
			return j.current.ID, nil
		}
		return "", errBusy
	}

	if err := prepare(); err != nil {
		return "", err
	}
	job := newJob(op)
	j.set(job)
	if err := j.units.start(op.unit, op.restart); err != nil {
		failed := *job
		failed.State = station.Failed
		j.set(&failed)
		return "", err
	}
	go j.watch(op, job.ID)
	return job.ID, nil
}

// exclusive runs a short action that must not overlap with a job.
func (j *jobs) exclusive(action func() error) error {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if err := j.adopt(); err != nil {
		return err
	}
	if j.running() {
		return errBusy
	}
	return action()
}

func (j *jobs) snapshot() *station.Job {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if j.current == nil {
		return nil
	}
	job := *j.current
	return &job
}

// set replaces the current job. The caller holds the mutex.
func (j *jobs) set(job *station.Job) {
	j.current = job
	data, err := json.Marshal(job)
	if err == nil {
		err = writeFile(j.record, data)
	}
	if err != nil {
		log.Printf("could not record the job: %v", err)
	}
	j.changed()
}

func (j *jobs) watch(op operation, id string) {
	for {
		time.Sleep(j.interval)
		state, err := j.units.state(op.unit)
		if err != nil {
			log.Printf("could not read %s: %v", op.unit, err)
			continue
		}

		j.mutex.Lock()
		if j.current.ID != id {
			j.mutex.Unlock()
			return
		}
		job := *j.current
		job.Progress = state.progress
		if !state.busy {
			job.Progress = -1
			job.State = station.Failed
			if state.succeeded {
				job.State = station.Done
			}
			job.Result = j.result(op, state.succeeded)
		}
		if job != *j.current {
			j.set(&job)
		}
		j.mutex.Unlock()
		if !state.busy {
			return
		}
	}
}

// writeFile replaces a file in one step, so that a power cut cannot leave half of it.
func writeFile(path string, data []byte) error {
	file, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	err = errors.Join(err, file.Sync(), file.Close())
	if err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
