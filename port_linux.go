//go:build linux

package system

import (
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// CollectPorts gathers all listening TCP sockets on Linux.
func CollectPorts() ([]PortEntry, error) {
	dkrMap := DockerPortMap()

	if _, err := exec.LookPath("ss"); err == nil {
		if out, err := exec.Command("ss", "-tulpn").Output(); err == nil {
			return ParseSSListen(string(out), dkrMap), nil
		}
	}

	if _, err := exec.LookPath("lsof"); err == nil {
		return collectLsofPorts(dkrMap)
	}

	return nil, fmt.Errorf("neither ss nor lsof is available (install iproute2 or lsof)")
}

// CollectPIDsForPort finds PIDs for a specific port on Linux.
func CollectPIDsForPort(port string) []string {
	if _, err := exec.LookPath("lsof"); err == nil {
		if pids := collectLsofPIDsForPort(port); len(pids) > 0 {
			return pids
		}
	}

	var pids []string
	seen := make(map[string]bool)

	if _, err := exec.LookPath("ss"); err == nil {
		for _, useSudo := range []bool{false, true} {
			var cmd *exec.Cmd
			if useSudo {
				cmd = exec.Command("sudo", "-n", "ss", "-tulpn")
			} else {
				cmd = exec.Command("ss", "-tulpn")
			}
			if out, err := cmd.Output(); err == nil {
				suffix := ":" + port
				for _, line := range strings.Split(string(out), "\n") {
					if !strings.Contains(line, "LISTEN") {
						continue
					}
					fields := strings.Fields(line)
					if len(fields) < 5 || !strings.HasSuffix(fields[4], suffix) {
						continue
					}
					for _, m := range ssPidRE.FindAllStringSubmatch(line, -1) {
						if len(m) == 2 && !seen[m[1]] {
							seen[m[1]] = true
							pids = append(pids, m[1])
						}
					}
				}
				if len(pids) > 0 {
					return pids
				}
			}
		}
	}
	return pids
}

// KillPIDs terminates PIDs via SIGTERM then SIGKILL.
func KillPIDs(pids []string, w io.Writer, notifyWarn func(w io.Writer, msg string)) int {
	return killPIDsWithWriter(pids, w, notifyWarn)
}
