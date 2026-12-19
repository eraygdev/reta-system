//go:build windows

package system

import (
	"encoding/csv"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

func windowsTaskMap() map[string]string {
	out, err := exec.Command("tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return make(map[string]string)
	}
	return ParseWindowsTasklistCSV(string(out))
}

// CollectPorts gathers all listening TCP sockets on Windows.
func CollectPorts() ([]PortEntry, error) {
	out, err := exec.Command("netstat", "-ano").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to run netstat: %w", err)
	}
	return ParseWindowsNetstat(string(out), windowsTaskMap(), DockerPortMap()), nil
}

// CollectPIDsForPort finds PIDs for a specific port on Windows.
func CollectPIDsForPort(port string) []string {
	entries, err := CollectPorts()
	if err != nil {
		return nil
	}
	var pids []string
	seen := make(map[string]bool)
	for _, e := range entries {
		if e.Port == port && e.PID != "" && e.PID != "-" && e.PID != "docker" && !seen[e.PID] {
			seen[e.PID] = true
			pids = append(pids, e.PID)
		}
	}
	return pids
}

func isPIDAliveWindows(pid string) bool {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+pid, "/FO", "CSV", "/NH").Output()
	if err != nil {
		return false
	}
	r := csv.NewReader(strings.NewReader(string(out)))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return false
	}
	for _, row := range rows {
		if len(row) >= 2 && strings.TrimSpace(row[1]) == pid {
			return true
		}
	}
	return false
}

// KillPIDs terminates Windows processes via taskkill.
func KillPIDs(pids []string, w io.Writer, notifyWarn func(w io.Writer, msg string)) int {
	killed := 0
	graceful := make(map[string]bool)
	for _, pid := range pids {
		if err := exec.Command("taskkill", "/PID", pid, "/T").Run(); err == nil {
			graceful[pid] = true
			killed++
		}
	}
	const killGraceDelay = 1 * time.Second
	if len(graceful) > 0 {
		time.Sleep(killGraceDelay)
	}
	for _, pid := range pids {
		if isPIDAliveWindows(pid) {
			if graceful[pid] && notifyWarn != nil {
				notifyWarn(w, fmt.Sprintf("PID %s did not exit, forcing termination...", pid))
			}
			if err := exec.Command("taskkill", "/F", "/PID", pid, "/T").Run(); err == nil && !graceful[pid] {
				killed++
			}
		}
	}
	return killed
}
