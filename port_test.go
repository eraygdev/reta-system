package system

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"testing"
)

func TestPortClassAndValidation(t *testing.T) {
	silenceStdio(t)

	classCases := []struct {
		port string
		pid  string
		want string
	}{
		{"80", "123", "system"},
		{"1023", "123", "system"},
		{"1024", "123", "user"},
		{"443", "456", "system"},
		{"5432", "789", "system"},
		{"6379", "999", "system"},
		{"8080", "docker", "docker"},
		{"8000", "1234", "user"},
		{"3000", "-", "user"},
	}
	for _, tc := range classCases {
		t.Run("PortClass/"+tc.port+"_"+tc.pid, func(t *testing.T) {
			if got := PortClass(tc.port, tc.pid); got != tc.want {
				t.Fatalf("PortClass(%q, %q) = %q, want %q", tc.port, tc.pid, got, tc.want)
			}
		})
	}

	validateCases := []struct {
		port string
		want bool
	}{
		{"1", true},
		{"8080", true},
		{"65535", true},
		{"0", false},
		{"65536", false},
		{"-1", false},
		{"abc", false},
	}
	for _, tc := range validateCases {
		t.Run("ValidatePort/"+tc.port, func(t *testing.T) {
			if got := ValidatePort(tc.port) == nil; got != tc.want {
				t.Fatalf("ValidatePort(%q) valid = %v, want %v", tc.port, got, tc.want)
			}
		})
	}
}

func TestServiceNameForWellKnownPorts(t *testing.T) {
	cases := []struct {
		port string
		want string
	}{
		{"5432", "postgres"},
		{"6379", "redis"},
	}
	for _, tc := range cases {
		t.Run(tc.port, func(t *testing.T) {
			if got := ServiceNameFor(tc.port); got != tc.want {
				t.Fatalf("ServiceNameFor(%s) = %q, want %q", tc.port, got, tc.want)
			}
		})
	}
}

func TestParseDockerPortMappingsIgnoresUDP(t *testing.T) {
	raw := "web|0.0.0.0:8080->80/tcp, [::]:8443->443/tcp, 9000/tcp\nmdns|0.0.0.0:5353->5353/udp\n"
	got := ParseDockerPortMappings(raw)
	if got["8080"] != "web" || got["8443"] != "web" {
		t.Fatalf("unexpected TCP docker mappings: %v", got)
	}
	if _, exists := got["9000"]; exists {
		t.Fatalf("exposed-only port without host mapping must not be mapped: %v", got)
	}
	if _, exists := got["5353"]; exists {
		t.Fatalf("UDP mapping must not mask TCP port 5353: %v", got)
	}
}

func TestRunHelpAndUnknownSubcommand(t *testing.T) {
	silenceStdio(t)

	cases := []struct {
		name string
		args []string
		code int
	}{
		{"nil_args", nil, 0},
		{"help_cmd", []string{"help"}, 0},
		{"help_long", []string{"--help"}, 0},
		{"help_short", []string{"-h"}, 0},
		{"invalid_subcmd", []string{"invalid-subcmd"}, 1},
		{"list_out_of_range", []string{"list", "99999"}, 1},
		{"list_non_numeric", []string{"list", "abc"}, 1},
		{"kill_zero", []string{"kill", "0"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertExitCode(t, RunPort(tc.args), tc.code)
		})
	}
}

func TestBuildKillPlan(t *testing.T) {
	ordered := []PortEntry{
		{Port: "5432", Command: "postgres", PID: "110", Addr: "127.0.0.1:5432"},
		{Port: "8080", Command: "web-api", PID: "docker", Addr: "0.0.0.0:8080"},
		{Port: "3000", Command: "node", PID: "4120", Addr: "127.0.0.1:3000"},
		{Port: "9090", Command: "-", PID: "-", Addr: "127.0.0.1:9090"},
	}

	cases := []struct {
		name   string
		choice string
		want   KillPlan
	}{
		{
			name:   "index_port_dedup_and_unknown",
			choice: "1, 3000 5432 999",
			want: KillPlan{
				PIDs:     []string{"110", "4120"},
				Risky:    []string{"5432"},
				NotFound: []string{"999"},
				Report: []string{
					"port 5432 -> PID 110 (postgres)",
					"port 3000 -> PID 4120 (node)",
				},
			},
		},
		{
			name:   "docker_and_hidden_pid",
			choice: "2 9090",
			want: KillPlan{
				DockerNames: []string{"web-api"},
				Report: []string{
					"port 8080 -> docker container web-api",
					"port 9090 -> no PID visible (elevated privileges may be needed)",
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildKillPlan(tc.choice, ordered)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("BuildKillPlan(%q) = %+v, want %+v", tc.choice, got, tc.want)
			}
		})
	}
}

func TestParsePositivePID(t *testing.T) {
	cases := []struct {
		raw  string
		want int
		ok   bool
	}{
		{"123", 123, true},
		{"0", 0, false},
		{"-1", 0, false},
		{"-42", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParsePositivePID(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("ParsePositivePID(%q) = (%d, %v), want (%d, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestGroupPortsFormatEntryAndKillPlanDuplicates(t *testing.T) {
	entries := []PortEntry{
		{Port: "80", Command: "nginx", PID: "10", Addr: "0.0.0.0:80"},
		{Port: "8080", Command: "web", PID: "docker", Addr: "0.0.0.0:8080"},
		{Port: "8443", Command: "web", PID: "docker", Addr: "0.0.0.0:8443"},
		{Port: "3000", Command: "node", PID: "42", Addr: "127.0.0.1:3000"},
	}

	sys, dkr, usr := GroupPortsByClass(entries)
	if len(sys) != 1 || len(dkr) != 2 || len(usr) != 1 {
		t.Fatalf("unexpected group counts: sys=%d dkr=%d usr=%d", len(sys), len(dkr), len(usr))
	}
	if formatted := FormatEntry(entries[3]); formatted != "3000     node                 42       127.0.0.1:3000" {
		t.Fatalf("FormatEntry() = %q", formatted)
	}

	plan := BuildKillPlan("2 3 4 3000 bad", entries)
	if len(plan.DockerNames) != 1 || plan.DockerNames[0] != "web" {
		t.Fatalf("expected deduplicated docker container, got %v", plan.DockerNames)
	}
	if len(plan.PIDs) != 1 || plan.PIDs[0] != "42" {
		t.Fatalf("expected deduplicated PID 42, got %v", plan.PIDs)
	}
	if len(plan.NotFound) != 1 || plan.NotFound[0] != "bad" {
		t.Fatalf("expected notFound [bad], got %v", plan.NotFound)
	}

	multiEntries := []PortEntry{
		{Port: "8000", Command: "py", PID: "101", Addr: "0.0.0.0:8000"},
		{Port: "8000", Command: "py", PID: "202", Addr: "[::]:8000"},
	}
	multiPlan := BuildKillPlan("8000", multiEntries)
	if !reflect.DeepEqual(multiPlan.PIDs, []string{"101", "202"}) {
		t.Fatalf("expected multi-PID selection on port 8000, got %v", multiPlan.PIDs)
	}
}

func TestUnusedPortListAndKillNoOp(t *testing.T) {
	silenceStdio(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unusedPort := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	if _, err := CollectPorts(); err != nil {
		t.Skipf("port inspection tool unavailable: %v", err)
	}

	out := captureStdout(t, func() {
		if listErr := cmdList([]string{unusedPort}, Deps{}); listErr != nil {
			t.Fatalf("cmdList(%s) failed: %v", unusedPort, listErr)
		}
		if killErr := cmdKillByPort(unusedPort, Deps{}); killErr != nil {
			t.Fatalf("cmdKillByPort(%s) failed: %v", unusedPort, killErr)
		}
	})
	assertContains(t, out, "No process listening on port "+unusedPort)
}

func TestDockerSubcommandAndContainerKill(t *testing.T) {
	silenceStdio(t)

	origPath := os.Getenv("PATH")
	t.Setenv("PATH", "")
	assertExitCode(t, RunPort([]string{"docker"}), 1)

	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake docker script skipped on Windows")
	}

	binDir := t.TempDir()
	dockerLog := filepath.Join(t.TempDir(), "docker.log")
	mockScript := `#!/bin/sh
if [ "$1" = "ps" ]; then
  if [ "$FAKE_DOCKER_EMPTY" = "1" ]; then
    exit 0
  fi
  printf '%s\n' \
    'api|ghcr.io/org/very-long-service-image:v1|Up 2 hours (healthy)|0.0.0.0:8080->80/tcp, [::]:8080->80/tcp' \
    'worker|alpine:latest|Up 5 minutes|'
  exit 0
fi
if [ "$1" = "stop" ]; then
  printf 'stop:%s\n' "$2" >> "` + dockerLog + `"
  exit 0
fi
exit 1
`
	dockerPath := writeTestFile(t, filepath.Join(binDir, "docker"), mockScript)
	if err := os.Chmod(dockerPath, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+origPath)

	t.Setenv("FAKE_DOCKER_EMPTY", "1")
	err, emptyOut := captureStdoutErr(t, func() error { return RunPort([]string{"docker"}) })
	assertExitCode(t, err, 0)
	assertContains(t, emptyOut, "No running Docker containers found.")

	t.Setenv("FAKE_DOCKER_EMPTY", "")
	err, psOut := captureStdoutErr(t, func() error { return RunPort([]string{"ps"}) })
	assertExitCode(t, err, 0)
	assertContains(t, psOut, "ghcr.io/org/very-lo...")
	assertContains(t, psOut, "Up 2 h")
	assertContains(t, psOut, "Up 5 m")
	assertContains(t, psOut, "8080->80/tcp")

	feedStdin(t, "n\n")
	assertExitCode(t, cmdKillByPort("8080", Deps{}), 0)
	assertFileNotExists(t, dockerLog)

	feedStdin(t, "y\n")
	err, killOut := captureStdoutErr(t, func() error { return cmdKillByPort("8080", Deps{}) })
	assertExitCode(t, err, 0)
	assertContains(t, killOut, "stopped container api")
	assertContains(t, readTestFile(t, dockerLog), "stop:api")
}
