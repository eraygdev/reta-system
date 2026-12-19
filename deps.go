package system

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Palette defines ANSI color formatting.
type Palette struct {
	Bold   string
	Dim    string
	Cyan   string
	Green  string
	Yellow string
	Red    string
	Reset  string
}

// ExitCoder carries an integer exit code.
type ExitCoder interface {
	error
	ExitCode() int
}

// ExitError implements ExitCoder.
type ExitError struct {
	Code    int
	Message string
	Err     error
}

func (e *ExitError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit code %d", e.Code)
}

// ExitCode returns the numeric code.
func (e *ExitError) ExitCode() int {
	return e.Code
}

// Unwrap returns the underlying error.
func (e *ExitError) Unwrap() error {
	return e.Err
}

func exitErr(code int, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &ExitError{Code: code, Message: msg}
}

func wrapErr(code int, err error, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &ExitError{Code: code, Message: msg, Err: err}
}

// Deps abstracts runtime interactions, styling, and prompts.
type Deps struct {
	Stdout     io.Writer
	Stderr     io.Writer
	HomeDir    func() (string, error)
	NotifyOK   func(w io.Writer, msg string)
	NotifyWarn func(w io.Writer, msg string)
	NotifyFail func(w io.Writer, msg string)
	NotifyErr  func(w io.Writer, msg string)
	NotifyDim  func(w io.Writer, msg string)
	ConfirmYes func(w io.Writer, prompt string) bool
	ReadLine   func() (string, error)
	NextSteps  func(w io.Writer, steps []string)
	Colors     func() Palette
}

func (d Deps) withDefaults() Deps {
	if d.Stdout == nil {
		d.Stdout = os.Stdout
	}
	if d.Stderr == nil {
		d.Stderr = os.Stderr
	}
	if d.HomeDir == nil {
		d.HomeDir = os.UserHomeDir
	}
	if d.Colors == nil {
		d.Colors = func() Palette {
			if os.Getenv("NO_COLOR") != "" {
				return Palette{}
			}
			return Palette{
				Bold:   "\033[1m",
				Dim:    "\033[2m",
				Cyan:   "\033[36m",
				Green:  "\033[32m",
				Yellow: "\033[1;33m",
				Red:    "\033[31m",
				Reset:  "\033[0m",
			}
		}
	}
	if d.NotifyOK == nil {
		d.NotifyOK = func(w io.Writer, msg string) {
			c := d.Colors()
			fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Green, "OK", c.Reset, msg)
		}
	}
	if d.NotifyWarn == nil {
		d.NotifyWarn = func(w io.Writer, msg string) {
			c := d.Colors()
			fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Yellow, "WARN", c.Reset, msg)
		}
	}
	if d.NotifyFail == nil {
		d.NotifyFail = func(w io.Writer, msg string) {
			c := d.Colors()
			fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Red, "FAIL", c.Reset, msg)
		}
	}
	if d.NotifyErr == nil {
		d.NotifyErr = func(w io.Writer, msg string) {
			c := d.Colors()
			fmt.Fprintf(w, "  %s%-5s%s %s\n", c.Red, "ERR", c.Reset, msg)
		}
	}
	if d.NotifyDim == nil {
		d.NotifyDim = func(w io.Writer, msg string) {
			c := d.Colors()
			fmt.Fprintf(w, "  %s%s%s\n", c.Dim, msg, c.Reset)
		}
	}
	if d.ConfirmYes == nil {
		d.ConfirmYes = func(w io.Writer, prompt string) bool {
			if prompt != "" {
				fmt.Fprint(w, prompt)
			}
			var line string
			_, err := fmt.Scanln(&line)
			if err != nil {
				return false
			}
			line = strings.ToLower(strings.TrimSpace(line))
			return line == "y" || line == "yes"
		}
	}
	if d.ReadLine == nil {
		d.ReadLine = func() (string, error) {
			var line string
			_, err := fmt.Scanln(&line)
			return line, err
		}
	}
	if d.NextSteps == nil {
		d.NextSteps = func(w io.Writer, steps []string) {
			if len(steps) == 0 {
				return
			}
			c := d.Colors()
			fmt.Fprintf(w, "\n%sNext steps:%s\n", c.Bold, c.Reset)
			for _, step := range steps {
				fmt.Fprintf(w, "  → %s\n", step)
			}
		}
	}
	return d
}
