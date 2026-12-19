//go:build darwin

package system

import (
	"fmt"
	"io"
	"os/exec"
)

// CollectPorts gathers all listening TCP sockets on macOS.
func CollectPorts() ([]PortEntry, error) {
	if _, err := exec.LookPath("lsof"); err != nil {
		return nil, fmt.Errorf("lsof is not available")
	}
	return collectLsofPorts(DockerPortMap())
}

// CollectPIDsForPort finds PIDs for a specific port on macOS.
func CollectPIDsForPort(port string) []string {
	return collectLsofPIDsForPort(port)
}

// KillPIDs terminates PIDs via SIGTERM then SIGKILL.
func KillPIDs(pids []string, w io.Writer, notifyWarn func(w io.Writer, msg string)) int {
	return killPIDsWithWriter(pids, w, notifyWarn)
}
