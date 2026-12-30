// Package adb wraps the ADB command-line client behind a narrow, injectable
// process boundary.
//
// Design decision (documented in docs/ADAPTERS.md §5): CastUI does not ship
// an embedded ADB protocol/auth implementation in this batch. ADB
// authentication is a multi-message RSA/AES protocol with device-specific
// key material; the workstation key store is owned by the ADB server, not by
// CastUI. Shelling out to the standard `adb` binary is the explicit
// deployment dependency for the Android TV remote adapter. `Runner` is the
// single process boundary seam so tests and future transports can replace
// process execution without touching the adapter.
//
// This package owns no pairing state and never reads or writes CastUI
// credential material. ADB authorization/adb keys stay in the adb server's
// own key store; unauthorized/offline responses are classified so callers
// can report authentication separately from unreachability.
package adb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// DefaultPort is the classic ADB-over-TCP port. Android 11+ wireless
// debugging may advertise a different temporary connection port; callers
// pass the endpoint port.
const DefaultPort = 5555

// Sentinel error classes. Adapters wrap these into remote.KindError kinds.
var (
	ErrUnauthorized = errors.New("adb: dispositivo no autorizado (acepta la clave RSA en la TV)")
	ErrOffline      = errors.New("adb: dispositivo offline")
	ErrNotFound     = errors.New("adb: dispositivo no encontrado en el servidor adb")
	ErrUnavailable  = errors.New("adb: cliente adb no disponible")
	ErrConnect      = errors.New("adb: no se pudo conectar")
)

// Result is one command's captured output.
type Result struct {
	Stdout string
	Stderr string
}

// Output returns stdout+stderr for classification, preserving the raw
// output for error messages that may help the user (never credentials).
func (r Result) Output() string { return r.Stdout + r.Stderr }

// Runner is the narrow injectable process boundary. The default
// implementation uses os/exec; tests use a fake.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (Result, error)
}

// ExecRunner runs the real process with context cancellation (CommandContext
// kills the process on cancel). It is the production Runner.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return res, err
}

// Client is an ADB CLI client for one binary and runner. It is stateless
// about devices except for the adb server's own connection table; session
// lifecycle is enforced by the adapter.
type Client struct {
	Binary string
	Runner Runner
}

// NewClient builds a client. Empty binary defaults to "adb"; nil runner
// defaults to ExecRunner. A nil Client is not supported.
func NewClient(binary string, runner Runner) *Client {
	if strings.TrimSpace(binary) == "" {
		binary = "adb"
	}
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Client{Binary: binary, Runner: runner}
}

func outputOf(res Result) string { return strings.TrimSpace(res.Output()) }

// Classify maps ADB output/error into the sentinel classes above. An
// unrecognised failure returns the original error wrapped with output.
func Classify(res Result, err error) error {
	out := strings.ToLower(res.Output())
	switch {
	case strings.Contains(out, "unauthorized"):
		return fmt.Errorf("%w: %s", ErrUnauthorized, outputOf(res))
	case strings.Contains(out, "offline"):
		return fmt.Errorf("%w: %s", ErrOffline, outputOf(res))
	case strings.Contains(out, "device not found"), strings.Contains(out, "no devices/emulators found"):
		return fmt.Errorf("%w: %s", ErrNotFound, outputOf(res))
	case strings.Contains(out, "cannot connect"), strings.Contains(out, "failed to connect"),
		strings.Contains(out, "unable to connect"), strings.Contains(out, "failed to authenticate"):
		return fmt.Errorf("%w: %s", ErrConnect, outputOf(res))
	}
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err != nil {
		detail := outputOf(res)
		if detail != "" {
			return fmt.Errorf("%w: %v: %s", ErrConnect, err, detail)
		}
		return fmt.Errorf("%w: %v", ErrConnect, err)
	}
	return nil
}

// Connect asks the adb server to connect to addr. Success text varies across
// adb versions ("connected to", "already connected to"); anything else is a
// classified failure so a non-connected session cannot be constructed.
func (c *Client) Connect(ctx context.Context, addr string) error {
	res, err := c.Runner.Run(ctx, c.Binary, "connect", addr)
	if cerr := Classify(res, err); cerr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return cerr
	}
	out := strings.ToLower(res.Output())
	if strings.Contains(out, "connected to") {
		return nil
	}
	return fmt.Errorf("%w: respuesta inesperada de adb connect: %s", ErrConnect, outputOf(res))
}

// Pair runs wireless-debugging pairing (`adb pair addr code`). The pairing
// code is transient material: it is passed only as a process argument and is
// never included in errors, logs, or CastUI credential storage. Success text
// is verified ("Successfully paired") so an unexpected response cannot be
// treated as paired.
func (c *Client) Pair(ctx context.Context, addr, code string) error {
	if strings.TrimSpace(addr) == "" {
		return fmt.Errorf("adb: dirección de emparejamiento vacía")
	}
	if strings.TrimSpace(code) == "" {
		return fmt.Errorf("adb: código de emparejamiento vacío")
	}
	res, err := c.Runner.Run(ctx, c.Binary, "pair", addr, code)
	if err != nil && errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	out := strings.ToLower(res.Output())
	if strings.Contains(out, "successfully paired") {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if strings.Contains(out, "unauthorized") || strings.Contains(out, "failed") ||
		strings.Contains(out, "wrong") || strings.Contains(out, "invalid") || err != nil {
		return fmt.Errorf("%w: emparejamiento rechazado o fallido por adb", ErrUnauthorized)
	}
	return fmt.Errorf("%w: respuesta inesperada de adb pair", ErrConnect)
}

// Disconnect releases the adb server's TCP connection for addr. A missing
// device is not an error for session teardown.
func (c *Client) Disconnect(ctx context.Context, addr string) error {
	res, err := c.Runner.Run(ctx, c.Binary, "disconnect", addr)
	if cerr := Classify(res, err); cerr != nil {
		if errors.Is(cerr, ErrNotFound) {
			return nil
		}
		return cerr
	}
	return nil
}

// ShellRaw runs one device-shell command string with `adb -s addr shell
// <command>`. Callers that interpolate values must quote them (see Quote
// and the adapter's text encoder). ADB failures are classified.
func (c *Client) ShellRaw(ctx context.Context, addr, command string) (string, error) {
	res, err := c.Runner.Run(ctx, c.Binary, "-s", addr, "shell", command)
	if cerr := Classify(res, err); cerr != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", cerr
	}
	return strings.TrimRight(res.Stdout, "\r\n"), nil
}

// Keyevent sends one numeric Android keycode via `input keyevent <code>`.
func (c *Client) Keyevent(ctx context.Context, addr string, code int) error {
	if code <= 0 {
		return fmt.Errorf("adb: código de tecla inválido %d", code)
	}
	_, err := c.ShellRaw(ctx, addr, "input keyevent "+strconv.Itoa(code))
	return err
}

// Text sends literal text through `input text`. Spaces are encoded as `%s`
// (the documented Android `input text` representation for space), and the
// payload is POSIX single-quoted so the device shell cannot interpret
// metacharacters. Control characters are rejected by the caller before this
// point; this function also fails closed.
func (c *Client) Text(ctx context.Context, addr, text string) error {
	if text == "" {
		return fmt.Errorf("adb: texto vacío")
	}
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("adb: el texto contiene caracteres de control")
		}
	}
	encoded := strings.ReplaceAll(text, " ", "%s")
	_, err := c.ShellRaw(ctx, addr, "input text "+Quote(encoded))
	return err
}

// GetProp reads one Android property (`getprop <name>`).
func (c *Client) GetProp(ctx context.Context, addr, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("adb: propiedad vacía")
	}
	out, err := c.ShellRaw(ctx, addr, "getprop "+Quote(name))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Quote returns a POSIX-shell single-quoted word. It is used both for
// arguments sent to the device shell and for text payloads.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
