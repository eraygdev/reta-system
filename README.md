# reta-system

> Cross-platform listening port inspector, process killer, Docker manager, and system cleanup library for Go.

## Architecture

`reta-system` provides decoupling for system operations (ports, Docker processes, disk/RAM metrics, and OS/developer cache cleanup) matching the `reta-apply` dependency-injection pattern.

## Usage

```go
import libsystem "github.com/eraygdev/reta-system"

// Run with default stdio/prompts:
err := libsystem.RunPort([]string{"list"})

// Or inject host dependencies:
err := libsystem.RunCleanWithDeps([]string{}, libsystem.Deps{...})
```