package main

import (
	"errors"
	"fmt"
	"os"

	libsystem "github.com/eraygdev/reta-system"
)

const version = "0.1.0"

func printMainHelp() {
	fmt.Println("reta-system — cross-platform ports and cleanup toolkit")
	fmt.Println("")
	fmt.Println("Usage: reta-system <command> [args...]")
	fmt.Println("       reta-system --version")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  port     List listening ports or terminate processes/containers")
	fmt.Println("  clean    Safe OS, pip, trash, and developer cache cleanup")
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		printMainHelp()
		os.Exit(0)
	}

	cmdName := args[0]
	rest := args[1:]

	switch cmdName {
	case "help", "--help", "-h":
		printMainHelp()
		os.Exit(0)
	case "--version", "-v":
		fmt.Println(version)
		os.Exit(0)
	case "port", "clean":
		handleExit(libsystem.Execute(libsystem.ExecuteRequest{Subcommand: cmdName, Args: rest}, libsystem.Deps{}))
	default:
		fmt.Fprintf(os.Stderr, "Error: unknown command '%s'\n", cmdName)
		fmt.Fprintln(os.Stderr, "Try: reta-system help")
		os.Exit(1)
	}
}

func handleExit(err error) {
	if err == nil {
		os.Exit(0)
	}
	var exitCoder libsystem.ExitCoder
	if errors.As(err, &exitCoder) {
		if exitCoder.Error() != "" {
			fmt.Fprintf(os.Stderr, "Error: %s\n", exitCoder.Error())
		}
		os.Exit(exitCoder.ExitCode())
	}
	fmt.Fprintf(os.Stderr, "Error: %s\n", err.Error())
	os.Exit(1)
}
