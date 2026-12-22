// Package env is the only place where client paths are derived.
package env

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
)

type Paths struct{ Codex, Credentials, Patch, Claude, Data, Sandbox string }

var ErrEscape = errors.New("ERR_UNSAFE_PATH")

func Resolve() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	app, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, err
	}
	get := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return filepath.Clean(v)
		}
		return fallback
	}
	dsh := get("DSH_HOME", filepath.Join(home, ".dsh"))
	p := Paths{
		Codex:       filepath.Join(get("CODEX_HOME", filepath.Join(home, ".codex")), "config.toml"),
		Patch:       filepath.Join(dsh, "profiles", "desktop", "cordis.patch.yml"),
		Credentials: filepath.Join(dsh, ".credentials.yaml"),
		Claude:      filepath.Join(get("CLAUDE_HOME", filepath.Join(home, ".claude")), "settings.json"),
		Data:        get("API_SWITCH_DATA_DIR", filepath.Join(app, "api-switch")),
		Sandbox:     get("API_SWITCH_SANDBOX_ROOT", ""),
	}
	if err := p.CheckIsolation(); err != nil {
		return Paths{}, err
	}
	return p, nil
}

// Resolve the existing prefix even on first run. An existing but dangling
// link must fail closed, not be treated as a missing directory.
func canonical(path string) (string, error) {
	path = filepath.Clean(path)
	tail := ""
	for filepath.Dir(path) != path {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			break
		}
		tail = filepath.Join(filepath.Base(path), tail)
		path = filepath.Dir(path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	full := filepath.Join(resolved, tail)
	if err != nil || !local(full) {
		return "", ErrEscape
	}
	return full, nil
}

// CheckIsolation reserves the entire private data tree, including future
// backup and journal paths. Check requires absolute local paths and enforces
// sandbox boundaries before any link resolution.
func (p Paths) CheckIsolation() error {
	targets := []string{p.Codex, p.Patch, p.Credentials, p.Claude}
	for _, path := range append(targets, p.Data) {
		if err := Check(path); err != nil {
			return err
		}
	}
	data, err := canonical(p.Data)
	if err != nil {
		return err
	}
	var files []os.FileInfo
	for _, target := range targets {
		path, err := canonical(target)
		// filepath.Rel compares Windows path components case-insensitively.
		if err != nil || within(p.Data, target) || within(target, p.Data) ||
			within(data, path) || within(path, data) {
			return ErrEscape
		}
		if info, err := os.Stat(target); err == nil {
			files = append(files, info)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	// App-owned entries must not redirect outside the tree or be hard links
	// to an existing client file. Inspect parents before their children.
	for _, name := range []string{"settings.json", "profiles.json", "tx", "tx/tx.json", "backups", "schema", "webview"} {
		path := filepath.Join(p.Data, name)
		if err := Check(path); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return ErrEscape
		}
		for _, target := range files {
			if os.SameFile(info, target) {
				return ErrEscape
			}
		}
	}
	return nil
}

func within(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && filepath.IsLocal(rel)
}

// AssertSandbox refuses an unset root, sibling-prefix tricks and NTFS redirects.
// Check lexical boundaries before making any filesystem queries.
func AssertSandbox(path string) error {
	root := os.Getenv("API_SWITCH_SANDBOX_ROOT")
	home, _ := os.UserHomeDir()
	app, _ := os.UserConfigDir()
	if !local(root) || !local(path) || !within(root, path) || within(root, home) {
		return ErrEscape
	}
	for _, blocked := range []string{filepath.Join(home, ".codex"), filepath.Join(home, ".dsh"), filepath.Join(home, ".claude"), filepath.Join(app, "api-switch")} {
		if within(blocked, path) || within(root, blocked) {
			return ErrEscape
		}
	}
	for dir := filepath.Clean(path); filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		name, e := windows.UTF16PtrFromString(dir)
		if e != nil {
			return ErrEscape
		}
		attr, e := windows.GetFileAttributes(name)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if e == nil && attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return ErrEscape
		}
	}
	return nil
}

func local(path string) bool {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || strings.Contains(path[2:], ":") {
		return false
	}
	for _, part := range strings.Split(path[3:], "\\") {
		if strings.TrimRight(part, ". ") != part || !filepath.IsLocal(part) {
			return false
		}
	}
	return true
}

func Check(path string) error {
	if os.Getenv("API_SWITCH_SANDBOX_ROOT") != "" {
		return AssertSandbox(path)
	}
	if !local(path) {
		return ErrEscape
	}
	return nil
}
