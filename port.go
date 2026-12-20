package system

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const (
	// MinUserPort defines start of unprivileged range.
	MinUserPort = 1024
	// MinValidPort defines lowest valid TCP port.
	MinValidPort = 1
	// MaxValidPort defines highest valid TCP port.
	MaxValidPort      = 65535
	maxImageColLen    = 22
	truncatedImageLen = 19
	dockerFieldsCount = 4
)

// PortEntry stores metadata for a listening socket.
type PortEntry struct {
	Port    string
	Command string
	PID     string
	Addr    string
}

// KillPlan groups process and container targets.
type KillPlan struct {
	DockerNames []string
	PIDs        []string
	Report      []string
	Risky       []string
	NotFound    []string
}

var knownSystemPorts = map[string]bool{
	"22": true, "53": true, "80": true, "123": true, "443": true, "631": true,
	"3306": true, "5432": true, "6379": true, "27017": true, "11211": true,
}

var wellKnownServices = map[string]string{
	"22": "ssh", "53": "dns", "80": "http", "123": "ntp", "443": "https",
	"631": "cups", "3306": "mysql", "5432": "postgres", "6379": "redis",
	"27017": "mongodb", "11211": "memcached",
}

func printPortHelp(w io.Writer) {
	fmt.Fprintln(w, "reta port — list or kill listening ports")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage: reta port <command> [args]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  list              List all listening ports (grouped)")
	fmt.Fprintln(w, "  list <PORT>       Show only the process on PORT")
	fmt.Fprintln(w, "  kill              Interactive selector (pick from a menu)")
	fmt.Fprintln(w, "  kill <PORT>       Kill whatever listens on PORT")
	fmt.Fprintln(w, "  docker            List all active/running Docker containers")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Port classes:")
	fmt.Fprintln(w, "  [SYSTEM]  Privileged (<1024) or known service ports (22, 53, 443, ...)")
	fmt.Fprintln(w, "  [DOCKER]  Handled by a docker container")
	fmt.Fprintln(w, "  [USER]    Regular user processes")
}

var (
	etcServicesOnce sync.Once
	etcServicesMap  map[string]string
)

func loadEtcServices() map[string]string {
	etcServicesOnce.Do(func() {
		etcServicesMap = make(map[string]string)
		if runtime.GOOS == "windows" {
			return
		}
		f, err := os.Open("/etc/services")
		if err != nil {
			return
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			proto := fields[1]
			if strings.HasSuffix(proto, "/tcp") || strings.HasSuffix(proto, "/udp") {
				p := proto[:len(proto)-4]
				if _, exists := etcServicesMap[p]; !exists {
					etcServicesMap[p] = fields[0]
				}
			}
		}
	})
	return etcServicesMap
}

// ServiceNameFor resolves port names.
func ServiceNameFor(port string) string {
	if s, ok := wellKnownServices[port]; ok {
		return s
	}
	return loadEtcServices()[port]
}

// PortClass categorizes ports.
func PortClass(port, pid string) string {
	if pid == "docker" {
		return "docker"
	}
	if knownSystemPorts[port] {
		return "system"
	}
	if p, err := strconv.Atoi(port); err == nil && p < MinUserPort {
		return "system"
	}
	return "user"
}

// HasDockerBinary checks docker executable.
func HasDockerBinary() bool {
	_, err := exec.LookPath("docker")
	return err == nil
}

// ParseDockerPortMappings extracts host ports from docker output.
func ParseDockerPortMappings(raw string) map[string]string {
	outMap := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		name, portStr, ok := strings.Cut(line, "|")
		if !ok || strings.TrimSpace(portStr) == "" {
			continue
		}
		for _, mapping := range strings.Split(portStr, ",") {
			m := strings.TrimSpace(mapping)
			if strings.HasSuffix(strings.ToLower(m), "/udp") {
				continue
			}
			arrowIdx := strings.Index(m, "->")
			if arrowIdx <= 0 {
				continue
			}
			left := m[:arrowIdx]
			colonIdx := strings.LastIndex(left, ":")
			if colonIdx >= 0 && colonIdx+1 < len(left) {
				p := left[colonIdx+1:]
				if _, err := strconv.Atoi(p); err == nil {
					outMap[p] = name
				}
			}
		}
	}
	return outMap
}

// DockerPortMap queries host ports mapped to containers.
func DockerPortMap() map[string]string {
	if !HasDockerBinary() {
		return make(map[string]string)
	}
	out, err := exec.Command("docker", "ps", "--format", "{{.Names}}|{{.Ports}}").Output()
	if err != nil {
		return make(map[string]string)
	}
	return ParseDockerPortMappings(string(out))
}

// FormatEntry formats a single port line.
func FormatEntry(e PortEntry) string {
	return fmt.Sprintf("%-8s %-20s %-8s %s", e.Port, e.Command, e.PID, e.Addr)
}

// ParsePositivePID parses positive PID integers.
func ParsePositivePID(raw string) (int, bool) {
	pid, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

// ValidatePort validates port range 1-65535.
func ValidatePort(port string) error {
	p, err := strconv.Atoi(port)
	if err != nil || p < MinValidPort || p > MaxValidPort {
		return fmt.Errorf("invalid port '%s' (must be %d-%d)", port, MinValidPort, MaxValidPort)
	}
	return nil
}

// GroupPortsByClass partitions port entries into system, docker, and user slices.
func GroupPortsByClass(entries []PortEntry) (sysEntries, dkrEntries, usrEntries []PortEntry) {
	for _, e := range entries {
		switch PortClass(e.Port, e.PID) {
		case "system":
			sysEntries = append(sysEntries, e)
		case "docker":
			dkrEntries = append(dkrEntries, e)
		default:
			usrEntries = append(usrEntries, e)
		}
	}
	return sysEntries, dkrEntries, usrEntries
}

func printGroup(w io.Writer, label string, entries []PortEntry, c Palette) {
	if len(entries) == 0 {
		return
	}
	fmt.Fprintf(w, "\n  %s%s%s\n", c.Bold, label, c.Reset)
	for _, e := range entries {
		fmt.Fprintf(w, "  %s\n", FormatEntry(e))
	}
}

func cmdDocker(deps Deps) error {
	deps = deps.withDefaults()
	palette := deps.Colors()
	if !HasDockerBinary() {
		return exitErr(1, "Docker is not available or not running.")
	}
	out, err := exec.Command("docker", "ps", "--format", "{{.Names}}|{{.Image}}|{{.Status}}|{{.Ports}}").Output()
	if err != nil {
		return exitErr(1, "Docker is not available or not running.")
	}
	if strings.TrimSpace(string(out)) == "" {
		deps.NotifyDim(deps.Stdout, "No running Docker containers found.")
		return nil
	}

	fmt.Fprintf(deps.Stdout, "\n  %s%-20s %-22s %-12s %s%s\n", palette.Bold, "NAME", "IMAGE", "STATUS", "PORTS", palette.Reset)
	fmt.Fprintln(deps.Stdout, "  ────────────────────────────────────────────────────────────────────────────────")

	for _, raw := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if raw == "" {
			continue
		}
		parts := strings.SplitN(raw, "|", dockerFieldsCount)
		if len(parts) < dockerFieldsCount {
			continue
		}
		name, image, status, ports := parts[0], parts[1], parts[2], parts[3]

		for _, rep := range [][2]string{
			{"minutes", "m"}, {"minute", "m"},
			{"hours", "h"}, {"hour", "h"},
			{"days", "d"}, {"day", "d"},
			{"seconds", "s"}, {"second", "s"},
			{"About an ", "~ "}, {"Up an ", "Up 1 "},
		} {
			status = strings.ReplaceAll(status, rep[0], rep[1])
		}

		if strings.TrimSpace(ports) == "" {
			ports = "-"
		} else {
			ports = strings.ReplaceAll(ports, "[::]:", "")
			ports = strings.ReplaceAll(ports, "0.0.0.0:", "")
			seen := make(map[string]bool)
			var uniq []string
			for _, p := range strings.Split(ports, ",") {
				trimmed := strings.TrimSpace(p)
				if trimmed != "" && !seen[trimmed] {
					seen[trimmed] = true
					uniq = append(uniq, trimmed)
				}
			}
			ports = strings.Join(uniq, ", ")
		}

		if len(image) > maxImageColLen {
			image = image[:truncatedImageLen] + "..."
		}
		fmt.Fprintf(deps.Stdout, "  %s%-20s%s %-22s %-12s %s\n", palette.Cyan, name, palette.Reset, image, status, ports)
	}
	fmt.Fprintln(deps.Stdout, "")
	return nil
}

func cmdList(args []string, deps Deps) error {
	deps = deps.withDefaults()
	filter := ""
	if len(args) > 0 {
		filter = args[0]
		if err := ValidatePort(filter); err != nil {
			return exitErr(1, "%s", err.Error())
		}
	}
	entries, err := CollectPorts()
	if err != nil {
		return wrapErr(1, err, "listing listening ports")
	}
	if len(entries) == 0 {
		deps.NotifyDim(deps.Stdout, "No listening ports found.")
		return nil
	}

	var filtered []PortEntry
	for _, e := range entries {
		if filter == "" || e.Port == filter {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == 0 {
		deps.NotifyDim(deps.Stdout, fmt.Sprintf("No process listening on port %s.", filter))
		return nil
	}

	sysEntries, dkrEntries, usrEntries := GroupPortsByClass(filtered)
	palette := deps.Colors()
	fmt.Fprintf(deps.Stdout, "  %s%-8s %-20s %-8s %s%s\n", palette.Bold, "PORT", "COMMAND", "PID", "ADDRESS", palette.Reset)
	printGroup(deps.Stdout, "SYSTEM", sysEntries, palette)
	printGroup(deps.Stdout, "DOCKER", dkrEntries, palette)
	printGroup(deps.Stdout, "USER", usrEntries, palette)
	return nil
}

func cmdKillByPort(port string, deps Deps) error {
	deps = deps.withDefaults()
	if err := ValidatePort(port); err != nil {
		return exitErr(1, "%s", err.Error())
	}
	dkrMap := DockerPortMap()
	if container, ok := dkrMap[port]; ok {
		fmt.Fprintln(deps.Stdout, "")
		fmt.Fprintf(deps.Stdout, "Port %s is handled by Docker container: %s\n", port, container)
		if !deps.ConfirmYes(deps.Stdout, "Stop this container? [y/N] ") {
			deps.NotifyDim(deps.Stdout, "Cancelled.")
			return nil
		}
		if err := exec.Command("docker", "stop", container).Run(); err != nil {
			return wrapErr(1, err, "stopping container %s", container)
		}
		deps.NotifyOK(deps.Stdout, fmt.Sprintf("stopped container %s (port %s released)", container, port))
		return nil
	}

	pids := CollectPIDsForPort(port)
	if len(pids) == 0 {
		deps.NotifyDim(deps.Stdout, fmt.Sprintf("No process listening on port %s (or you need elevated privileges).", port))
		return nil
	}

	if PortClass(port, "-") == "system" {
		fmt.Fprintln(deps.Stdout, "")
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("Port %s is a system service port.", port))
		fmt.Fprintln(deps.Stdout, "         Stopping it can break networking, printing, or other")
		fmt.Fprintln(deps.Stdout, "         system services.")
		fmt.Fprintln(deps.Stdout, "")
		if !deps.ConfirmYes(deps.Stdout, "Really continue? [y/N] ") {
			deps.NotifyDim(deps.Stdout, "Cancelled.")
			return nil
		}
	}

	fmt.Fprintln(deps.Stdout, "")
	fmt.Fprintf(deps.Stdout, "Target: port %s\n", port)
	fmt.Fprintf(deps.Stdout, "PIDs:   %s\n", strings.Join(pids, " "))
	fmt.Fprintln(deps.Stdout, "")
	if !deps.ConfirmYes(deps.Stdout, "Kill these processes? [y/N] ") {
		deps.NotifyDim(deps.Stdout, "Cancelled.")
		return nil
	}

	killed := KillPIDs(pids, deps.Stdout, deps.NotifyWarn)
	if killed == 0 && len(pids) > 0 {
		deps.NotifyFail(deps.Stdout, fmt.Sprintf("Could not terminate process(es) on port %s (Permission Denied)", port))
		if runtime.GOOS == "windows" {
			fmt.Fprintln(deps.Stdout, "         Fix: Re-run PowerShell or Terminal as Administrator.")
		} else {
			fmt.Fprintf(deps.Stdout, "         Fix: Retry with sudo: sudo reta port kill %s\n", port)
		}
		return exitErr(1, "")
	}
	deps.NotifyOK(deps.Stdout, fmt.Sprintf("Killed %d process(es).", killed))
	return nil
}

// BuildKillPlan translates index/port choices to action items.
func BuildKillPlan(choice string, ordered []PortEntry) KillPlan {
	var plan KillPlan
	seenEntries := make(map[string]bool)
	seenDocker := make(map[string]bool)
	seenPIDs := make(map[string]bool)
	seenRisky := make(map[string]bool)

	for _, tok := range strings.Fields(strings.ReplaceAll(choice, ",", " ")) {
		var matches []PortEntry
		if idx, err := strconv.Atoi(tok); err == nil && idx >= 1 && idx <= len(ordered) {
			matches = append(matches, ordered[idx-1])
		}
		if len(matches) == 0 {
			for i := range ordered {
				if ordered[i].Port == tok {
					matches = append(matches, ordered[i])
				}
			}
		}
		if len(matches) == 0 {
			plan.NotFound = append(plan.NotFound, tok)
			continue
		}

		for _, selected := range matches {
			entryKey := selected.Port + "\x00" + selected.PID
			if seenEntries[entryKey] {
				continue
			}
			seenEntries[entryKey] = true

			switch selected.PID {
			case "docker":
				if !seenDocker[selected.Command] {
					seenDocker[selected.Command] = true
					plan.DockerNames = append(plan.DockerNames, selected.Command)
				}
				plan.Report = append(plan.Report, fmt.Sprintf("port %s -> docker container %s", selected.Port, selected.Command))
			case "", "-":
				plan.Report = append(plan.Report, fmt.Sprintf("port %s -> no PID visible (elevated privileges may be needed)", selected.Port))
			default:
				if !seenPIDs[selected.PID] {
					seenPIDs[selected.PID] = true
					plan.PIDs = append(plan.PIDs, selected.PID)
				}
				plan.Report = append(plan.Report, fmt.Sprintf("port %s -> PID %s (%s)", selected.Port, selected.PID, selected.Command))
			}
			if PortClass(selected.Port, selected.PID) == "system" && !seenRisky[selected.Port] {
				seenRisky[selected.Port] = true
				plan.Risky = append(plan.Risky, selected.Port)
			}
		}
	}
	return plan
}

func executeKillPlan(plan KillPlan, deps Deps) error {
	hasFailure := false
	fmt.Fprintln(deps.Stdout, "")
	if len(plan.DockerNames) > 0 {
		cmdArgs := append([]string{"stop"}, plan.DockerNames...)
		if err := exec.Command("docker", cmdArgs...).Run(); err == nil {
			deps.NotifyOK(deps.Stdout, fmt.Sprintf("stopped container(s): %s", strings.Join(plan.DockerNames, " ")))
		} else {
			deps.NotifyErr(deps.Stderr, fmt.Sprintf("failed to stop container(s): %s", strings.Join(plan.DockerNames, " ")))
			hasFailure = true
		}
	}
	if len(plan.PIDs) > 0 {
		killed := KillPIDs(plan.PIDs, deps.Stdout, deps.NotifyWarn)
		if killed == 0 {
			deps.NotifyFail(deps.Stdout, "Could not terminate process(es) (Permission Denied)")
			if runtime.GOOS == "windows" {
				fmt.Fprintln(deps.Stdout, "         Fix: Re-run PowerShell or Terminal as Administrator.")
			} else {
				fmt.Fprintln(deps.Stdout, "         Fix: Retry with sudo: sudo reta port kill ...")
			}
			hasFailure = true
		} else {
			deps.NotifyOK(deps.Stdout, fmt.Sprintf("killed %d process(es)", killed))
		}
	}
	if hasFailure {
		return exitErr(1, "")
	}
	return nil
}

func cmdKillInteractive(deps Deps) error {
	deps = deps.withDefaults()
	entries, err := CollectPorts()
	if err != nil {
		return wrapErr(1, err, "listing listening ports")
	}
	if len(entries) == 0 {
		deps.NotifyDim(deps.Stdout, "No listening ports found.")
		return nil
	}

	sysList, dkrList, usrList := GroupPortsByClass(entries)
	ordered := append(append(sysList, dkrList...), usrList...)

	fmt.Fprintln(deps.Stdout, "Listening ports:")
	fmt.Fprintln(deps.Stdout, "")
	for i, e := range ordered {
		tag := "[USER]  "
		switch PortClass(e.Port, e.PID) {
		case "system":
			tag = "[SYSTEM]"
		case "docker":
			tag = "[DOCKER]"
		}
		fmt.Fprintf(deps.Stdout, "  %2d) %s %s\n", i+1, tag, FormatEntry(e))
	}
	fmt.Fprintln(deps.Stdout, "")

	fmt.Fprint(deps.Stdout, "Select (index/port, space or comma separated, q to quit): ")
	choice, readErr := deps.ReadLine()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return wrapErr(1, readErr, "reading selection")
	}
	choice = strings.TrimSpace(choice)
	if choice == "" || strings.EqualFold(choice, "q") {
		return nil
	}

	plan := BuildKillPlan(choice, ordered)
	for _, missingTok := range plan.NotFound {
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("Not found: %s", missingTok))
	}
	if len(plan.DockerNames) == 0 && len(plan.PIDs) == 0 {
		deps.NotifyDim(deps.Stdout, "Nothing to kill.")
		return nil
	}

	fmt.Fprintln(deps.Stdout, "")
	fmt.Fprintln(deps.Stdout, "Targets:")
	for _, item := range plan.Report {
		fmt.Fprintf(deps.Stdout, "  - %s\n", item)
	}

	if len(plan.Risky) > 0 {
		fmt.Fprintln(deps.Stdout, "")
		deps.NotifyWarn(deps.Stdout, fmt.Sprintf("You are about to stop system service port(s): %s", strings.Join(plan.Risky, " ")))
		fmt.Fprintln(deps.Stdout, "         This can break networking, printing, databases, or other")
		fmt.Fprintln(deps.Stdout, "         system services. Proceed with extreme caution.")
		fmt.Fprintln(deps.Stdout, "")
		if !deps.ConfirmYes(deps.Stdout, "Really continue? [y/N] ") {
			deps.NotifyDim(deps.Stdout, "Cancelled.")
			return nil
		}
	} else {
		fmt.Fprintln(deps.Stdout, "")
		if !deps.ConfirmYes(deps.Stdout, "Proceed? [y/N] ") {
			deps.NotifyDim(deps.Stdout, "Cancelled.")
			return nil
		}
	}
	return executeKillPlan(plan, deps)
}

// RunPortWithDeps executes the port subcommand with injected dependencies.
func RunPortWithDeps(args []string, deps Deps) error {
	d := deps.withDefaults()
	if len(args) == 0 {
		printPortHelp(d.Stdout)
		return nil
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "list", "ls":
		return cmdList(rest, d)
	case "kill":
		if len(rest) > 0 {
			return cmdKillByPort(rest[0], d)
		}
		return cmdKillInteractive(d)
	case "docker", "ps":
		return cmdDocker(d)
	case "help", "--help", "-h", "":
		printPortHelp(d.Stdout)
		return nil
	default:
		c := d.Colors()
		fmt.Fprintf(d.Stderr, "%sError:%s unknown subcommand '%s'\n", c.Red, c.Reset, sub)
		fmt.Fprintln(d.Stderr, "Run: reta port help")
		return exitErr(1, "")
	}
}

// RunPort executes port commands with standard defaults.
func RunPort(args []string) error {
	return RunPortWithDeps(args, Deps{})
}
