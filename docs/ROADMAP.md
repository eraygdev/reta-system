# reta-system Roadmap

## Core Engine & System Drivers
- [x] Standalone Go module (`reta-system`) and library contract (`Run(subsystem string, args []string) error`)
- [x] Cross-platform listening port inspector and process killer (`port list`, `port kill`)
  - Linux drivers (`ss`, `lsof`, `fuser`, `/proc` parsing)
  - macOS drivers (`lsof`, `netstat`)
  - Windows drivers (`netstat`, Win32 API, PowerShell fallback)
- [x] Docker container inspector and stopper (`port docker`) via Docker socket/CLI
- [x] Cross-platform system and development cache cleaner (`clean`)
  - Ecosystem caches: Go build/mod, npm, pnpm, yarn, cargo, pip, gradle
  - OS-level temporary directories and system caches
- [x] Before/after metric collectors reporting reclaimed disk space and active RAM delta
- [x] Unit/simulation test suites and GitHub Actions CI workflow across Linux, macOS, and Windows

## Phase 2: Enhanced Process & Container Management
- [ ] Interactive process selector for ambiguous port collisions across multiple PIDs
- [ ] Filter flags for cleanup routines (e.g., `--dry-run`, `--older-than <duration>`, `--target <cache-type>`)
- [ ] Support for non-standard container runtimes (Podman socket/CLI auto-detection alongside Docker)
- [ ] Graceful process termination escalation (`SIGTERM` -> timeout -> `SIGKILL` / `taskkill /F`)

## Host Integration Contract (Hooks for `reta`)
- [x] Unified CLI dispatch handler routing `Execute(req ExecuteRequest, deps Deps)` and `Run(subcommand, args)`
- [x] Dynamic shell completion hook (`Complete(ctx, subcommand, words, cursorIdx)`) for `port` subcommands, active listening ports, and `clean` flags
- [x] Diagnostic hook (`Diagnose(ctx, docCtx, deps)`) verifying OS backend tools (`ss`, `lsof`, `netstat`) and cleanup home readiness