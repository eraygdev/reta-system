package system

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	defaultCompleteTimeout = 250 * time.Millisecond
	defaultDiagnoseTimeout = 2 * time.Second
)

// ExecuteRequest carries subsystem CLI invocation.
type ExecuteRequest struct {
	Subcommand string
	Args       []string
}

// CompletionDirective guides shell completion fallback.
type CompletionDirective int

const (
	// CompletionDirectiveDefault returns explicit candidates only.
	CompletionDirectiveDefault CompletionDirective = iota
	// CompletionDirectiveFallbackFiles appends file completion.
	CompletionDirectiveFallbackFiles
	// CompletionDirectiveFallbackDirs appends directory completion.
	CompletionDirectiveFallbackDirs
	// CompletionDirectiveNoMatches suppresses completion candidates.
	CompletionDirectiveNoMatches
)

// CompletionResult holds shell completion output.
type CompletionResult struct {
	Candidates []string
	Directive  CompletionDirective
}

// DiagnosticStatus classifies doctor check result.
type DiagnosticStatus string

const (
	// DiagnosticOK marks passing health check.
	DiagnosticOK DiagnosticStatus = "ok"
	// DiagnosticWarn marks non-fatal warning.
	DiagnosticWarn DiagnosticStatus = "warn"
	// DiagnosticError marks failing health check.
	DiagnosticError DiagnosticStatus = "error"
	// DiagnosticDim marks informational note.
	DiagnosticDim DiagnosticStatus = "dim"
)

// DiagnosticSection groups doctor output lines.
type DiagnosticSection string

const (
	// SectionIntegrations targets integration diagnostics.
	SectionIntegrations DiagnosticSection = "integrations"
	// SectionEnvironment targets environment diagnostics.
	SectionEnvironment DiagnosticSection = "environment"
)

// DoctorContext provides diagnostic invocation context.
type DoctorContext struct {
	Subcommand string
	Root       string
	HomeDir    func() (string, error)
	Timeout    time.Duration
}

// Diagnostic represents one subsystem check item.
type Diagnostic struct {
	Name    string
	Section DiagnosticSection
	Status  DiagnosticStatus
	Message string
}

// Execute runs the requested system subcommand with injected dependencies.
func Execute(req ExecuteRequest, deps Deps) error {
	sub := strings.ToLower(strings.TrimSpace(req.Subcommand))
	args := req.Args
	if sub == "" && len(args) > 0 {
		cand := strings.ToLower(strings.TrimSpace(args[0]))
		if cand == "port" || cand == "clean" {
			sub = cand
			args = args[1:]
		}
	}
	switch sub {
	case "port":
		return RunPortWithDeps(args, deps)
	case "clean":
		return RunCleanWithDeps(args, deps)
	default:
		return exitErr(2, "unknown system subcommand: %s", req.Subcommand)
	}
}

// Run executes a system subcommand with default dependencies.
func Run(subcommand string, args []string) error {
	return Execute(ExecuteRequest{Subcommand: subcommand, Args: args}, Deps{})
}

func collectActivePortStrings(ctx context.Context) []string {
	type portResult struct {
		entries []PortEntry
		err     error
	}
	ch := make(chan portResult, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- portResult{err: fmt.Errorf("panic: %v", r)}
			}
		}()
		entries, err := CollectPorts()
		ch <- portResult{entries: entries, err: err}
	}()

	var ports []string
	select {
	case res := <-ch:
		if res.err == nil {
			seen := make(map[string]bool, len(res.entries))
			for _, e := range res.entries {
				if e.Port != "" && !seen[e.Port] {
					seen[e.Port] = true
					ports = append(ports, e.Port)
				}
			}
			sort.Strings(ports)
		}
	case <-ctx.Done():
	}
	return append(ports, "-h", "--help")
}

// Complete resolves shell completion candidates for system subcommands.
func Complete(ctx context.Context, subcommand string, words []string, cursorIdx int) CompletionResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCompleteTimeout)
		defer cancel()
	}
	if ctx.Err() != nil {
		return CompletionResult{Directive: CompletionDirectiveNoMatches}
	}

	switch strings.ToLower(strings.TrimSpace(subcommand)) {
	case "clean":
		if cursorIdx > 0 {
			return CompletionResult{Directive: CompletionDirectiveNoMatches}
		}
		return CompletionResult{
			Candidates: []string{"-h", "--help"},
			Directive:  CompletionDirectiveDefault,
		}
	case "port":
		if cursorIdx <= 0 || len(words) == 0 {
			return CompletionResult{
				Candidates: []string{"list", "ls", "kill", "docker", "ps", "help", "-h", "--help"},
				Directive:  CompletionDirectiveDefault,
			}
		}
		sub := strings.ToLower(strings.TrimSpace(words[0]))
		if cursorIdx == 1 && (sub == "list" || sub == "ls" || sub == "kill") {
			return CompletionResult{
				Candidates: collectActivePortStrings(ctx),
				Directive:  CompletionDirectiveDefault,
			}
		}
		return CompletionResult{
			Candidates: []string{"-h", "--help"},
			Directive:  CompletionDirectiveDefault,
		}
	default:
		return CompletionResult{Directive: CompletionDirectiveNoMatches}
	}
}

func runDiagnosticSafely(ctx context.Context, name string, section DiagnosticSection, fn func() Diagnostic) (diag Diagnostic) {
	if ctx.Err() != nil {
		return Diagnostic{
			Name:    name,
			Section: section,
			Status:  DiagnosticDim,
			Message: "check skipped: context cancelled or timed out",
		}
	}
	defer func() {
		if r := recover(); r != nil {
			diag = Diagnostic{
				Name:    name,
				Section: section,
				Status:  DiagnosticError,
				Message: fmt.Sprintf("check %s panicked: %v", name, r),
			}
		}
	}()
	return fn()
}

func diagnosePortBackend() Diagnostic {
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("ss"); err == nil {
			return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticOK, Message: "ss available (reta port)"}
		}
		if _, err := exec.LookPath("lsof"); err == nil {
			return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticOK, Message: "lsof available (reta port)"}
		}
		return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticError, Message: "neither ss nor lsof found (reta port won't work)"}
	case "darwin":
		if _, err := exec.LookPath("lsof"); err == nil {
			return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticOK, Message: "lsof available (reta port)"}
		}
		return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticError, Message: "lsof not found (reta port won't work)"}
	case "windows":
		if _, err := exec.LookPath("netstat"); err == nil {
			return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticOK, Message: "netstat available (reta port)"}
		}
		return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticError, Message: "netstat not found (reta port won't work)"}
	default:
		return Diagnostic{Name: "port_backend", Section: SectionEnvironment, Status: DiagnosticWarn, Message: "port inspection support unknown on " + runtime.GOOS}
	}
}

func diagnoseCleanHome(docCtx DoctorContext, deps Deps) Diagnostic {
	homeFn := docCtx.HomeDir
	if homeFn == nil {
		homeFn = deps.withDefaults().HomeDir
	}
	home, err := homeFn()
	if err != nil || strings.TrimSpace(home) == "" {
		return Diagnostic{
			Name:    "clean_home",
			Section: SectionEnvironment,
			Status:  DiagnosticWarn,
			Message: "home directory unavailable for reta clean",
		}
	}
	return Diagnostic{
		Name:    "clean_home",
		Section: SectionEnvironment,
		Status:  DiagnosticOK,
		Message: "home directory ready for reta clean",
	}
}

// Diagnose runs timeout-guarded health checks for system subcommands.
func Diagnose(ctx context.Context, docCtx DoctorContext, deps Deps) []Diagnostic {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := docCtx.Timeout
	if timeout <= 0 {
		timeout = defaultDiagnoseTimeout
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	sub := strings.ToLower(strings.TrimSpace(docCtx.Subcommand))
	var diags []Diagnostic
	if sub == "" || sub == "port" {
		diags = append(diags, runDiagnosticSafely(ctx, "port_backend", SectionEnvironment, diagnosePortBackend))
	}
	if sub == "" || sub == "clean" {
		diags = append(diags, runDiagnosticSafely(ctx, "clean_home", SectionEnvironment, func() Diagnostic {
			return diagnoseCleanHome(docCtx, deps)
		}))
	}
	return diags
}