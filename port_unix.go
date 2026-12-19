//go:build linux || darwin

package system

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func collectLsofPorts(dkrMap map[string]string) ([]PortEntry, error) {
	out, err := exec.Command("lsof", "-i", "-P", "-n").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(out) == 0 && len(exitErr.Stderr) == 0 {
			return nil, nil
		}
		return nil, fmt.Errorf("running lsof: %w", err)
	}
	return ParseLsofListen(string(out), dkrMap), nil
}

func collectLsofPIDsForPort(port string) []string {
	var pids []string
	seen := make(map[string]bool)
	for _, useSudo := range []bool{false, true} {
		var cmd *exec.Cmd
		if useSudo {
			cmd = exec.Command("sudo", "-n", "lsof", "-i", ":"+port, "-P", "-n", "-s", "TCP:LISTEN", "-t")
		} else {
			cmd = exec.Command("lsof", "-i", ":"+port, "-P", "-n", "-s", "TCP:LISTEN", "-t")
		}
		if out, err := cmd.Output(); err == nil {
			for _, line := range strings.Fields(string(out)) {
				if !seen[line] {
					seen[line] = true
					pids = append(pids, line)
				}
			}
			if len(pids) > 0 {
				return pids
			}
		}
	}
	return pids
}

func killPIDsWithWriter(pids []string, w io.Writer, notifyWarn func(w io.Writer, msg string)) int {
	killed := 0
	var parsed []int
	for _, s := range pids {
		pid, ok := ParsePositivePID(s)
		if !ok {
			continue
		}
		parsed = append(parsed, pid)
		if err := syscall.Kill(pid, syscall.SIGTERM); err == nil {
			killed++
		}
	}
	const killGraceDelay = 1 * time.Second
	time.Sleep(killGraceDelay)
	for _, pid := range parsed {
		if err := syscall.Kill(pid, 0); err == nil {
			if notifyWarn != nil {
				notifyWarn(w, fmt.Sprintf("PID %d did not exit, sending SIGKILL...", pid))
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	return killed
}
