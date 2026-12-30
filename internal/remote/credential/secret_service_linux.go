//go:build linux && !android

package credential

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// secretServiceBackend stores credentials in the freedesktop.org Secret
// Service (gnome-keyring / KWallet Secret Service provider) through the
// libsecret `secret-tool` helper. Secrets are passed on stdin for Put and
// read from stdout for Get; neither secrets nor helper stderr are ever
// included in errors, logs or argv.
type secretServiceBackend struct {
	bin     string
	gdbus   string
	timeout time.Duration
}

const secretToolTimeout = 10 * time.Second

// PlatformBackend detects the Secret Service helper and verifies the
// service is reachable, returning ErrBackendUnavailable (fail closed)
// when it is absent or cannot be contacted. No plaintext or memory
// fallback is ever substituted.
func PlatformBackend() (Backend, error) {
	bin, err := exec.LookPath("secret-tool")
	if err != nil {
		return nil, ErrBackendUnavailable
	}
	gdbus, err := exec.LookPath("gdbus")
	if err != nil {
		return nil, ErrBackendUnavailable
	}
	b := &secretServiceBackend{bin: bin, gdbus: gdbus, timeout: secretToolTimeout}
	// A SearchItems call over D-Bus returns 0 when the Secret Service answers
	// (even with no items) and non-zero when no bus/service exists. It fetches
	// attributes only, never secret values.
	if !b.available(ServiceName) {
		return nil, ErrBackendUnavailable
	}
	return b, nil
}

// run executes secret-tool with a bounded timeout. It returns stdout and a
// classification only; helper stderr is deliberately discarded so platform
// error strings can never leak secrets or account details.
func (b *secretServiceBackend) run(stdin []byte, args ...string) ([]byte, int, error) {
	return b.runBin(b.bin, stdin, args...)
}

func (b *secretServiceBackend) runBin(bin string, stdin []byte, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), b.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = nil
	err := cmd.Run()
	if err == nil {
		return out.Bytes(), 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.Bytes(), ee.ExitCode(), err
	}
	return out.Bytes(), -1, err
}

// available reports whether the Secret Service still answers on the session
// bus. `secret-tool lookup/clear` return exit 1 for both "absent" and
// "service unavailable", so a reachability query disambiguates them.
func (b *secretServiceBackend) available(service string) bool {
	_, err := b.searchItems(service)
	return err == nil
}

func (b *secretServiceBackend) Get(service, account string) (string, bool, error) {
	out, code, err := b.run(nil, "lookup", "service", service, "account", account)
	if err != nil {
		// `secret-tool lookup` exits 1 with no output when the item is absent.
		if code == 1 && len(out) == 0 && b.available(service) {
			return "", false, nil
		}
		return "", false, ErrBackendFailed
	}
	return string(out), true, nil
}

func (b *secretServiceBackend) Put(service, account, secret string) error {
	out, _, err := b.run([]byte(secret), "store", "--label=CastUI credential", "service", service, "account", account)
	if err != nil || len(out) != 0 {
		return ErrBackendFailed
	}
	return nil
}

func (b *secretServiceBackend) Delete(service, account string) error {
	_, code, err := b.run(nil, "clear", "service", service, "account", account)
	if err != nil {
		// Clearing an absent item is a documented no-op for the Backend.
		if code == 1 && b.available(service) {
			return nil
		}
		return ErrBackendFailed
	}
	return nil
}

// searchItems queries item object paths by service attribute over D-Bus
// (gdbus), returning attributes/paths only and never secret values.
func (b *secretServiceBackend) searchItems(service string) (string, error) {
	service = strings.ReplaceAll(service, "\\", "\\\\")
	service = strings.ReplaceAll(service, "'", "\\'")
	q := fmt.Sprintf("{'service': '%s'}", service)
	out, _, err := b.runBin(b.gdbus, nil,
		"call", "--session", "--dest", "org.freedesktop.secrets",
		"--object-path", "/org/freedesktop/secrets",
		"--method", "org.freedesktop.Secret.Service.SearchItems", q)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// List queries the Secret Service over D-Bus (gdbus) and reads only item
// attributes. It deliberately does not use `secret-tool search`, whose
// text output can include secret values.
func (b *secretServiceBackend) List(service string) ([]string, error) {
	out, err := b.searchItems(service)
	if err != nil {
		return nil, ErrBackendFailed
	}
	paths := parseGDBusObjectPaths(out)
	var accounts []string
	seen := map[string]bool{}
	for _, path := range paths {
		attrOut, _, err := b.runBin(b.gdbus, nil,
			"call", "--session", "--dest", "org.freedesktop.secrets",
			"--object-path", path,
			"--method", "org.freedesktop.DBus.Properties.Get",
			"org.freedesktop.Secret.Item", "Attributes")
		if err != nil {
			return nil, ErrBackendFailed
		}
		account, ok := parseGDBusAccount(string(attrOut))
		if !ok || account == "" || seen[account] {
			continue
		}
		seen[account] = true
		accounts = append(accounts, account)
	}
	return accounts, nil
}

// gdbus prints GVariant object-path arrays with the `objectpath` annotation
// only on the first element: ([objectpath '/a', '/b'], @ao []).
var gdbusObjectPathRE = regexp.MustCompile(`'/org/freedesktop/secrets/[^']+'`)

func parseGDBusObjectPaths(out string) []string {
	m := gdbusObjectPathRE.FindAllString(out, -1)
	paths := make([]string, 0, len(m))
	for _, quoted := range m {
		paths = append(paths, strings.Trim(quoted, "'"))
	}
	return paths
}

func parseGDBusAccount(out string) (string, bool) {
	const marker = "'account': '"
	i := strings.Index(out, marker)
	if i < 0 {
		return "", false
	}
	rest := out[i+len(marker):]
	j := strings.Index(rest, "'")
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}

var _ Backend = (*secretServiceBackend)(nil)
