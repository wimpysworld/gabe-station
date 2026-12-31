// Command gabectl controls the console through gabe-stationd.
package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/wimpysworld/gabe-station/internal/station"
)

const usage = `Usage: gabectl <command>

  status [--json]      Show releases, game storage, failed units, profile and job
  check                Look for a newer release
  stage                Install the newest release in the free slot
  restart <release>    Restart into the release that status shows as next
  rollback             Start the previous release at the next restart
  profile <name>       Select a hardware profile
  test <name>          Run a hardware test
  qualify [--confirm]  Explain or start the simulated balanced profile trial
  diagnostics          Print a report without private data

A job continues when gabectl stops. Run the same command again to follow it.
`

// Each command that starts a job, with its method. The bool says whether it takes a name.
var jobs = map[string]struct {
	method string
	named  bool
}{
	"check":    {"Check", false},
	"stage":    {"Stage", false},
	"rollback": {"Rollback", false},
	"profile":  {"SetProfile", true},
	"test":     {"RunTest", true},
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gabectl:", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	command, rest := arguments[0], arguments[1:]
	if command == "help" || command == "--help" || command == "-h" {
		fmt.Print(usage)
		return nil
	}
	if command == "qualify" && len(rest) == 0 {
		return errors.New(`the VM will restart once to test balanced under load.
It tests eight simulated CPU cores, enabling two more if six are active.
It checks simulated graphics, CPU and memory together. Failure restores safe.
If the VM hangs, power off fully (stop QEMU). A restart cannot restore six cores.
Hold Space at the next start and choose (Safe).
Run gabectl qualify --confirm to continue`)
	}

	client, err := station.Connect()
	if err != nil {
		return err
	}
	job, isJob := jobs[command]
	switch {
	case isJob && (len(rest) == 1) == job.named && len(rest) < 2:
		id, err := client.Call(job.method, rest...)
		if err != nil {
			return err
		}
		return follow(client, id)
	case command == "status" && len(rest) == 0:
		status, err := client.Status()
		if err == nil {
			show(status)
		}
		return err
	case command == "status" && len(rest) == 1 && rest[0] == "--json":
		text, err := client.Call("Status")
		if err == nil {
			fmt.Println(text)
		}
		return err
	case command == "restart" && len(rest) == 1:
		_, err := client.Call("Restart", rest[0])
		return err
	case command == "qualify" && len(rest) == 1 && rest[0] == "--confirm":
		_, err := client.Call("Qualify", "confirm")
		return err
	case command == "diagnostics" && len(rest) == 0:
		text, err := client.Call("Diagnostics")
		fmt.Print(text)
		return err
	}
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
	return nil
}

// follow shows the progress of a job until it ends.
func follow(client *station.Client, id string) error {
	progress := -1
	for {
		status, err := client.Status()
		if err != nil {
			return err
		}
		if status.Job == nil || status.Job.ID != id {
			return errors.New("another job has replaced this one")
		}
		switch status.Job.State {
		case station.Done:
			fmt.Println(status.Job.Result)
			return nil
		case station.Failed:
			return errors.New(status.Job.Result)
		}
		if status.Job.Progress > progress {
			progress = status.Job.Progress
			fmt.Printf("%d%%\n", progress)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func show(status station.Status) {
	summary := status.Summary()
	if status.Simulated {
		fmt.Println("VM:        Simulated hardware")
	}
	fmt.Printf("Release:   %s (%s)\n", status.Release, strings.ToLower(summary.Boot))
	fmt.Printf("Next:      %s\n", cmp.Or(status.Next, "Unavailable"))
	if status.Previous != "" {
		fmt.Printf("Previous:  %s\n", status.Previous)
	}
	if status.Update != "" {
		fmt.Printf("Update:    %s\n", status.Update)
	}
	fmt.Printf("Game storage: %s\n", summary.Storage)
	fmt.Printf("Failed units: %s\n", summary.FailedUnits)
	fmt.Printf("%s Run gabectl diagnostics for details.\n", summary.Advice)
	if c := status.Cooling; c != nil && c.Reason != "" {
		fmt.Printf("Cooling:   %s (simulated)\n", c.Reason)
	}
	if cpu := status.CPU; cpu != nil {
		active := "unknown"
		if cpu.Active != 0 {
			active = fmt.Sprint(cpu.Active)
		}
		fmt.Printf("CPU:       active physical cores: %s, qualified for eight: %t (simulated)\n", active, cpu.Qualified)
		if cpu.PowerOffRequired {
			fmt.Println("Recovery:  Power off fully (stop QEMU). A restart cannot restore six cores.")
			fmt.Println("           Hold Space at the next start and choose (Safe).")
		}
	}
	if q := status.Qualification; q != nil {
		fmt.Printf("Qualification: %s (candidate: %s, last pass: %s, attempts: %d)\n", q.Phase, q.Candidate, q.LastPass, q.Attempts)
		if q.Reason != "" {
			fmt.Printf("Reason:    %s\n", q.Reason)
		}
	}
	if g := status.Graphics; g != nil {
		fmt.Println("Graphics:  simulated compute units (CUs)")
		fmt.Printf("           Active: %d, qualified: %d, recommended: %d, maximum: %d\n", g.Active, g.Qualified, g.Recommended, g.Maximum)
		profile := func(name string, p station.GraphicsProfile) {
			fmt.Printf("           %-12s", name+":")
			if p.CUs > 0 {
				fmt.Printf(" %d CUs", p.CUs)
			}
			if p.Reason != "" {
				fmt.Printf(" %s", p.Reason)
			} else if p.FrameUS > 0 {
				fmt.Printf("  %g ms per frame", float64(p.FrameUS)/1000)
			}
			fmt.Println()
		}
		profile("Safe", g.Safe)
		profile("Balanced", g.Balanced)
		profile("Performance", g.Performance)
		for _, pair := range g.Excluded {
			fmt.Printf("           Excluded pair: group %d, bit %d (%s)\n", pair.Group, pair.Bit, pair.Reason)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(status.Profiles)) {
		mark := " "
		if name == status.Profile {
			mark = "*"
		}
		fmt.Printf("Profile: %s %s - %s\n", mark, name, status.Profiles[name])
	}
	for _, name := range slices.Sorted(maps.Keys(status.Tests)) {
		fmt.Printf("Test:      %s - %s\n", name, status.Tests[name])
	}
	if status.Job != nil {
		job := status.Job
		fmt.Println(strings.Join(strings.Fields("Job: "+job.Operation+" "+job.Argument+" "+job.State+" "+job.Result), " "))
	}
}
