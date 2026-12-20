package system

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"
)

func TestExecuteAndRunDispatch(t *testing.T) {
	silenceStdio(t)

	cases := []struct {
		name string
		req  ExecuteRequest
		code int
	}{
		{"port_help", ExecuteRequest{Subcommand: "port", Args: []string{"--help"}}, 0},
		{"clean_help", ExecuteRequest{Subcommand: "clean", Args: []string{"--help"}}, 0},
		{"wrapper_port_help", ExecuteRequest{Args: []string{"port", "--help"}}, 0},
		{"unknown_subcommand", ExecuteRequest{Subcommand: "bogus"}, 2},
		{"empty_request", ExecuteRequest{}, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertExitCode(t, Execute(tc.req, Deps{}), tc.code)
		})
	}

	assertExitCode(t, Run("clean", []string{"-h"}), 0)
	assertExitCode(t, Run("bogus", nil), 2)
}

func TestCompleteHooks(t *testing.T) {
	ctx := context.Background()

	cleanTop := Complete(ctx, "clean", []string{""}, 0)
	if cleanTop.Directive != CompletionDirectiveDefault || len(cleanTop.Candidates) != 2 {
		t.Fatalf("cleanTop = %+v", cleanTop)
	}
	cleanPost := Complete(ctx, "clean", []string{"--help", ""}, 1)
	if cleanPost.Directive != CompletionDirectiveNoMatches {
		t.Fatalf("cleanPost = %+v, want no_matches", cleanPost)
	}

	portTop := Complete(ctx, "port", []string{""}, 0)
	if portTop.Directive != CompletionDirectiveDefault || len(portTop.Candidates) < 5 {
		t.Fatalf("portTop = %+v", portTop)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	portStr := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	portCtx, portCancel := context.WithTimeout(ctx, 5*time.Second)
	defer portCancel()
	portArg := Complete(portCtx, "port", []string{"list", ""}, 1)
	if portArg.Directive != CompletionDirectiveDefault || len(portArg.Candidates) < 2 {
		t.Fatalf("portArg = %+v", portArg)
	}
	if _, collectErr := CollectPorts(); collectErr == nil {
		found := false
		for _, c := range portArg.Candidates {
			if c == portStr {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected active listener %s in port candidates %v", portStr, portArg.Candidates)
		}
	}

	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if got := Complete(cancelledCtx, "port", []string{""}, 0); got.Directive != CompletionDirectiveNoMatches {
		t.Fatalf("cancelled Complete = %+v, want no_matches", got)
	}
}

func TestDiagnoseHooksAndSafety(t *testing.T) {
	diags := Diagnose(context.Background(), DoctorContext{}, Deps{})
	if len(diags) != 2 {
		t.Fatalf("expected 2 diagnostics for empty subcommand, got %+v", diags)
	}

	portDiags := Diagnose(context.Background(), DoctorContext{Subcommand: "port"}, Deps{})
	if len(portDiags) != 1 || portDiags[0].Name != "port_backend" {
		t.Fatalf("unexpected port diagnostics: %+v", portDiags)
	}

	panicDiags := Diagnose(context.Background(), DoctorContext{
		Subcommand: "clean",
		HomeDir:    func() (string, error) { panic("boom") },
	}, Deps{})
	if len(panicDiags) != 1 || panicDiags[0].Status != DiagnosticError {
		t.Fatalf("expected panic to recover as DiagnosticError, got %+v", panicDiags)
	}

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	skipDiags := Diagnose(cancelledCtx, DoctorContext{Subcommand: "port"}, Deps{})
	if len(skipDiags) != 1 || skipDiags[0].Status != DiagnosticDim {
		t.Fatalf("expected DiagnosticDim on cancelled ctx, got %+v", skipDiags)
	}
}