// Command gabe-stationd owns the updates and the hardware operations of the console.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/wimpysworld/gabe-station/internal/daemon"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 && (len(os.Args) != 4 || os.Args[2] != "--journal") {
		log.Fatal("usage: gabe-stationd <configuration file> [--journal <operation>] | --check-cooling")
	}
	if len(os.Args) == 2 && os.Args[1] == "--check-cooling" {
		if c := daemon.ReadCooling(); c.Reason != "" {
			log.Fatal(c.Reason)
		}
		return
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	var config daemon.Config
	if err := json.Unmarshal(data, &config); err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 4 {
		if err := journal(config, os.Args[3]); err != nil {
			log.Fatal(err)
		}
		return
	}
	log.Fatal(daemon.Run(config))
}

func journal(config daemon.Config, operation string) error {
	j := config.Journal()
	if j == nil {
		return errors.New("qualification is not available")
	}
	switch operation {
	case "boot":
		name, err := j.Boot()
		if err != nil {
			log.Print(err)
			name = "safe"
		}
		fmt.Println(name)
	case "safe-boot":
		safe, counted := daemon.BootMode()
		if safe {
			return j.Reset("safe boot")
		}
		if counted && j.Status().Busy() {
			return j.Reset("interrupted")
		}
	case "safe", "balanced":
		return j.Select(operation)
	case "applied":
		return j.Applied()
	case "cores":
		return j.CheckCores()
	case "passed":
		return j.Passed()
	case "reset":
		return j.Reset("cooling fault")
	case "fail":
		return j.Reset("profile failed")
	case "load-failed":
		return j.Reset("load failed")
	case "phase":
		fmt.Println(j.Status().Phase)
	case "free":
		if j.Busy() {
			return errors.New("another operation is running")
		}
	default:
		return errors.New("unknown journal operation")
	}
	return nil
}
