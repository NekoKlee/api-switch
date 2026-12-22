package scripts

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
)

//go:embed verify_dsh_schema.mjs
var verifier []byte

var ErrUnavailable = errors.New("ERR_DSH_SCHEMA_UNAVAILABLE")
var ErrInvalid = errors.New("ERR_DSH_SCHEMA_INVALID")

func Available() bool { return executable() != "" }

func DefaultInstallDir() string {
	exe := executable()
	if exe == "" {
		return ""
	}
	return filepath.Dir(exe)
}

func validateInstallDir(dir string) string {
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	name := filepath.Join(resolvedDir, "DeepSeek Harness.exe")
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	resources := filepath.Join(resolvedDir, "resources")
	hasApp := false
	for _, layout := range []string{"app.asar", "app.asar.unpacked", "app"} {
		if _, err := os.Stat(filepath.Join(resources, layout)); err == nil {
			hasApp = true
			break
		}
	}
	if !hasApp {
		return ""
	}
	return name
}

func executable() string { return findExecutable("") }
func findExecutable(custom string) string {
	var roots []string
	if dir := os.Getenv("DSH_INSTALL_DIR"); dir != "" {
		roots = []string{dir}
	} else if custom != "" {
		roots = []string{custom}
	} else {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			roots = append(roots, filepath.Join(local, "Programs", "DeepSeek Harness"))
		}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			roots = append(roots, filepath.Join(pf, "DeepSeek Harness"))
		}
	}
	for _, dir := range roots {
		if exe := validateInstallDir(dir); exe != "" {
			return exe
		}
	}
	return ""
}

// Verify runs the embedded module directly in Electron. A successful exit
// alone is insufficient, e.g. GUI builds may ignore RUN_AS_NODE.
func Verify(ctx context.Context, dataDir string, patch []byte) error {
	return verify(ctx, dataDir, patch, nil, false, "")
}

// VerifyPair sends credential bytes over an anonymous pipe, never through
// command-line arguments, environment variables or a plaintext staging copy.
func VerifyPair(ctx context.Context, dataDir string, patch, credentials []byte) error {
	return verify(ctx, dataDir, patch, credentials, true, "")
}
func VerifyPairAt(ctx context.Context, dataDir string, patch, credentials []byte, install string) error {
	return verify(ctx, dataDir, patch, credentials, true, install)
}
func verify(ctx context.Context, dataDir string, patch, credentials []byte, pair bool, install string) error {
	exe := findExecutable(install)
	if exe == "" {
		return ErrUnavailable
	}
	dir := filepath.Join(dataDir, "schema")
	if err := fsx.PrivateDir(dir); err != nil {
		return err
	}
	id := uuid.NewString()
	module := filepath.Join(dir, id+".mjs")
	input := filepath.Join(dir, id+".yml")
	if err := fsx.Stage(module, verifier); err != nil {
		return err
	}
	defer os.Remove(module)
	if err := fsx.Stage(input, patch); err != nil {
		return err
	}
	defer os.Remove(input)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--expose-internals", module, input)
	if pair {
		cmd.Args = append(cmd.Args, "--credentials-stdin")
		cmd.Stdin = bytes.NewReader(credentials)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "ELECTRON_RUN_AS_NODE=1")
	out, err := cmd.Output()
	if err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 4 {
			return ErrInvalid
		}
		return ErrUnavailable
	}
	var receipt struct {
		OK          bool
		Validator   string
		Runtime     string
		Credentials bool
	}
	if json.Unmarshal(out, &receipt) != nil || !receipt.OK || receipt.Runtime != "provider.internal/config" || receipt.Credentials != pair || receipt.Validator != "llm-pi-ai.Config" {
		return ErrUnavailable
	}
	return nil
}
