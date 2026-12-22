package locking

import (
	"github.com/NekoKlee/api-switch/internal/testkit"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"testing"
)

func TestTwoLevelLock(t *testing.T) {
	if name := os.Getenv("TEST_MUTEX_CHILD"); name != "" {
		runtime.LockOSThread()
		ptr, _ := windows.UTF16PtrFromString(name)
		h, err := windows.CreateMutex(nil, false, ptr)
		if err != windows.ERROR_ALREADY_EXISTS {
			os.Exit(2)
		}
		if status, _ := windows.WaitForSingleObject(h, 1000); status != windows.WAIT_OBJECT_0 {
			os.Exit(3)
		}
		os.Exit(0)
	}
	p := testkit.Sandbox(t)
	n := 0
	var wg sync.WaitGroup
	for range 150 {
		wg.Go(func() {
			if err := With(p.Data, func(bool) error { before := n; runtime.Gosched(); n = before + 1; return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n != 150 {
		t.Fatal(n)
	}
	name := Name(p.Data)
	ptr, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateMutex(nil, false, ptr)
	testkit.Must(t, err)
	defer windows.CloseHandle(h)
	cmd := exec.Command(os.Args[0], "-test.run=^TestTwoLevelLock$")
	cmd.Env = append(os.Environ(), "TEST_MUTEX_CHILD="+name)
	testkit.Must(t, cmd.Run())
	testkit.Must(t, With(p.Data, func(abandoned bool) error {
		if !abandoned {
			t.Error("missed WAIT_ABANDONED")
		}
		return nil
	}))
}
