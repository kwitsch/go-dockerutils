//go:build !linux

package dockerutils

import (
	"fmt"
	"runtime"
)

func init() {
	fmt.Println("No process reaper initialization under", runtime.GOOS)
	fmt.Println("---------------------")
}
