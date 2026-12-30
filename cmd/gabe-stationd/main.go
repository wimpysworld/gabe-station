// Command gabe-stationd owns the updates and the hardware operations of the console.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/wimpysworld/gabe-station/internal/daemon"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: gabe-stationd <configuration file> | --check-cooling")
	}
	if os.Args[1] == "--check-cooling" {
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
	log.Fatal(daemon.Run(config))
}
