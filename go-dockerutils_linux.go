package dockerutils

import (
	"fmt"
	"os"

	"github.com/ramr/go-reaper"
)

func init() {
	fmt.Println("Process reaper initialization")

	// Outside of process 1 the reaper would only print that it is disabled.
	if os.Getpid() == 1 {
		config := reaper.MakeConfig()
		config.Debug = false // no output for each process

		reaper.Start(config)
	}

	fmt.Println("---------------------")
}
