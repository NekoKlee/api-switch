package fsx

import (
	"github.com/NekoKlee/api-switch/internal/testkit"
	"golang.org/x/sys/windows"
	"path/filepath"
	"testing"
	"time"
)

func TestMoveFileExPrivateDACLAndSharingRetry(t *testing.T) {
	p := testkit.Sandbox(t)
	testkit.Must(t, PrivateDir(p.Data))
	testkit.Must(t, VerifyPrivate(p.Data))
	testkit.Must(t, Write(p.Credentials, []byte("before")))
	testkit.Must(t, VerifyPrivate(p.Credentials))
	lock := func() windows.Handle {
		name, err := windows.UTF16PtrFromString(p.Credentials)
		testkit.Must(t, err)
		h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
		testkit.Must(t, err)
		return h
	}
	h := lock()
	if Write(p.Credentials, []byte("failed")) == nil {
		t.Fatal("sharing lock ignored")
	}
	windows.CloseHandle(h)
	data, err := Read(p.Credentials)
	testkit.Must(t, err)
	if string(data) != "before" {
		t.Fatal("original lost")
	}
	if found, _ := filepath.Glob(filepath.Join(filepath.Dir(p.Credentials), "*.tmp")); len(found) != 0 {
		t.Fatal("tmp leaked")
	}
	h = lock()
	start := time.Now()
	time.AfterFunc(90*time.Millisecond, func() { windows.CloseHandle(h) })
	testkit.Must(t, Write(p.Credentials, []byte("after")))
	if time.Since(start) < 90*time.Millisecond {
		t.Fatal("retry skipped")
	}
	testkit.Must(t, VerifyPrivate(p.Credentials))
	data, err = Read(p.Credentials)
	if err != nil || string(data) != "after" {
		t.Fatal("replacement failed")
	}
}
