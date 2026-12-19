package system

import (
	"reflect"
	"testing"
)

func TestWindowsNetstatAndTasklistSimulation(t *testing.T) {
	tasklistCSV := `"System Idle Process","0","Services","0","8 K"` + "\r\n" +
		`"node.exe","4120","Console","1","45,120 K"` + "\r\n" +
		`"POSTGRES.EXE","2210","Services","0","22,400 K"` + "\r\n"

	taskMap := ParseWindowsTasklistCSV(tasklistCSV)
	if taskMap["4120"] != "node" || taskMap["2210"] != "POSTGRES" {
		t.Fatalf("unexpected taskMap: %v", taskMap)
	}

	netstatOut := `
Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    0.0.0.0:135            0.0.0.0:0              LISTENING       888
  TCP    127.0.0.1:3000         0.0.0.0:0              LISTENING       4120
  TCP    [::1]:5432             [::]:0                 LISTENING       2210
  TCP    127.0.0.1:8080         0.0.0.0:0              LISTENING       9001
  TCP    127.0.0.1:3000         127.0.0.1:51234        ESTABLISHED     4120
  UDP    0.0.0.0:5353           *:*                                    1200
`
	want135Cmd := ServiceNameFor("135")
	if want135Cmd == "" {
		want135Cmd = "-"
	}
	dkrMap := map[string]string{"8080": "api-container"}
	entries := ParseWindowsNetstat(netstatOut, taskMap, dkrMap)
	want := []PortEntry{
		{Port: "135", Command: want135Cmd, PID: "888", Addr: "0.0.0.0:135"},
		{Port: "3000", Command: "node", PID: "4120", Addr: "127.0.0.1:3000"},
		{Port: "5432", Command: "POSTGRES", PID: "2210", Addr: "[::1]:5432"},
		{Port: "8080", Command: "api-container", PID: "docker", Addr: "127.0.0.1:8080"},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("got entries = %+v, want %+v", entries, want)
	}
}

func TestMacOSLsofSimulation(t *testing.T) {
	lsofOut := `COMMAND     PID USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
ControlCe   456 eray    9u  IPv4 0x123456789abcdef0      0t0  TCP *:7000 (LISTEN)
node      12345 eray   22u  IPv6 0x123456789abcdef1      0t0  TCP [::1]:3000 (LISTEN)
python3   22222 eray    5u  IPv4 0x123456789abcdef2      0t0  TCP 127.0.0.1:8000 (LISTEN)
curl      33333 eray    6u  IPv4 0x123456789abcdef3      0t0  TCP 127.0.0.1:51000->127.0.0.1:8000 (ESTABLISHED)
`
	entries := ParseLsofListen(lsofOut, map[string]string{"8000": "web"})
	want := []PortEntry{
		{Port: "7000", Command: "ControlCe", PID: "456", Addr: "*:7000"},
		{Port: "3000", Command: "node", PID: "12345", Addr: "[::1]:3000"},
		{Port: "8000", Command: "web", PID: "docker", Addr: "127.0.0.1:8000"},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("got %+v, want %+v", entries, want)
	}
}

func TestLinuxSSSimulation(t *testing.T) {
	want9090Cmd := ServiceNameFor("9090")
	if want9090Cmd == "" {
		want9090Cmd = "-"
	}
	cases := []struct {
		name   string
		ssOut  string
		dkrMap map[string]string
		want   []PortEntry
	}{
		{
			name: "listen_and_ignore_unconn",
			ssOut: `Netid State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process
tcp   LISTEN 0      128    127.0.0.1:5432     0.0.0.0:*
tcp   LISTEN 0      128    0.0.0.0:8000       0.0.0.0:*         users:(("uvicorn",pid=991,fd=3))
udp   UNCONN 0      0      0.0.0.0:5353       0.0.0.0:*         users:(("LISTEN-daemon",pid=777,fd=4))
`,
			dkrMap: map[string]string{},
			want: []PortEntry{
				{Port: "5432", Command: "postgres", PID: "-", Addr: "127.0.0.1:5432"},
				{Port: "8000", Command: "uvicorn", PID: "991", Addr: "0.0.0.0:8000"},
			},
		},
		{
			name: "unknown_fallback_and_docker_override",
			ssOut: `Netid State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process
tcp   LISTEN 0      128    [::]:9090          [::]:*
tcp   LISTEN 0      128    0.0.0.0:8080       0.0.0.0:*         users:(("docker-proxy",pid=42,fd=3))
`,
			dkrMap: map[string]string{"8080": "web-api"},
			want: []PortEntry{
				{Port: "9090", Command: want9090Cmd, PID: "-", Addr: "[::]:9090"},
				{Port: "8080", Command: "web-api", PID: "docker", Addr: "0.0.0.0:8080"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseSSListen(tc.ssOut, tc.dkrMap); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestMultiPIDPortPreservation(t *testing.T) {
	winOut := "  TCP    0.0.0.0:8000    0.0.0.0:0    LISTENING    101\n  TCP    [::]:8000       [::]:0       LISTENING    202\n"
	winGot := ParseWindowsNetstat(winOut, map[string]string{"101": "py", "202": "py"}, map[string]string{})
	if len(winGot) != 2 || winGot[0].PID != "101" || winGot[1].PID != "202" {
		t.Fatalf("expected both PIDs on Windows port 8000, got %+v", winGot)
	}

	lsofOut := "COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME\nworker 101 u 5u IPv4 0x1 0t0 TCP *:8000 (LISTEN)\nworker 202 u 6u IPv6 0x2 0t0 TCP *:8000 (LISTEN)\n"
	lsofGot := ParseLsofListen(lsofOut, map[string]string{})
	if len(lsofGot) != 2 {
		t.Fatalf("expected both PIDs from lsof, got %+v", lsofGot)
	}

	ssOut := "Netid State Recv-Q Send-Q Local:Port Peer:Port Process\ntcp LISTEN 0 128 0.0.0.0:8000 0.0.0.0:* users:((\"w\",pid=101,fd=3))\ntcp LISTEN 0 128 [::]:8000 [::]:* users:((\"w\",pid=202,fd=4))\n"
	ssGot := ParseSSListen(ssOut, map[string]string{})
	if len(ssGot) != 2 {
		t.Fatalf("expected both PIDs from ss, got %+v", ssGot)
	}
}

func TestParserMalformedInputs(t *testing.T) {
	if got := ParseWindowsTasklistCSV("\"onlyonecol\"\n\"app.exe\",\"\"\n\"app.exe\",\"42\"\n"); len(got) != 1 || got["42"] != "app" {
		t.Fatalf("unexpected ParseWindowsTasklistCSV: %v", got)
	}
	if got := ParseWindowsNetstat("TCP 127.0.0.1:bad 0.0.0.0:0 LISTENING 10\nTCP nocolon 0.0.0.0:0 LISTENING 10\n", nil, nil); len(got) != 0 {
		t.Fatalf("expected malformed netstat rows ignored, got %+v", got)
	}
	if got := ParseLsofListen("HEADER\napp 10 u 5u IPv4 0x1 0t0 TCP noport (LISTEN)\n", nil); len(got) != 0 {
		t.Fatalf("expected lsof row without numeric port ignored, got %+v", got)
	}
	if got := ParseSSListen("HEADER\ntcp LISTEN 0 128 nocolon 0.0.0.0:*\n", nil); len(got) != 0 {
		t.Fatalf("expected ss row without port ignored, got %+v", got)
	}
}
