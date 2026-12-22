package locking

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/NekoKlee/api-switch/internal/fsx"
	"golang.org/x/sys/windows"
)

var ErrModified = errors.New("ERR_EXTERNAL_MODIFIED")
var ErrBusy = errors.New("ERR_BUSY")

func Hash(b []byte) string {
	if b == nil {
		return "absent"
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func Check(path, expected string) error {
	b, err := fsx.Read(path)
	if err != nil {
		return err
	}
	if Hash(b) != expected {
		return ErrModified
	}
	return nil
}

var local sync.Map

func Name(dir string) string {
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dir))))
	return fmt.Sprintf("Local\\ApiSwitch_Lock_%x", key[:6])
}

// All resources for one data directory serialize together. Win32 mutex ownership
// belongs to an OS thread, so keep that thread pinned through ReleaseMutex.
func With(dir string, fn func(abandoned bool) error) error {
	name := Name(dir)
	m, _ := local.LoadOrStore(name, new(sync.Mutex))
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, err := windows.CreateMutex(nil, false, n)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	defer windows.CloseHandle(h)
	status, err := windows.WaitForSingleObject(h, 3000)
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 && status != windows.WAIT_ABANDONED {
		return ErrBusy
	}
	defer windows.ReleaseMutex(h)
	return fn(status == windows.WAIT_ABANDONED)
}
