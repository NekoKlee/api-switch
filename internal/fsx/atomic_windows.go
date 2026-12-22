package fsx

import (
	"github.com/NekoKlee/api-switch/internal/env"
	"errors"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func currentSID() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid, nil
}

func descriptor() (*windows.SECURITY_DESCRIPTOR, error) {
	sid, err := currentSID()
	if err != nil {
		return nil, err
	}
	return windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + sid.String() + ")")
}

var ErrACL = errors.New("ERR_PRIVATE_DACL")

func VerifyPrivate(path string) error {
	if err := env.Check(path); err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	flags, _, err := sd.Control()
	if err != nil || flags&windows.SE_DACL_PROTECTED == 0 {
		return ErrACL
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		return ErrACL
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err = windows.GetAce(acl, 0, &ace); err != nil {
		return err
	}
	sid, err := currentSID()
	if err != nil {
		return err
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Mask != 0x1f01ff || !sid.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
		return ErrACL
	}
	return nil
}

func PrivateDir(path string) error {
	if err := env.Check(path); err != nil {
		return err
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	sd, err := descriptor()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		return err
	}
	return VerifyPrivate(path)
}

func Read(path string) ([]byte, error) {
	if err := env.Check(path); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return b, err
}

func TempName(path, id string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".apiswitch."+id+".tmp")
}

// Apply a protected security descriptor at creation, before the first byte.
func Stage(path string, data []byte) (err error) {
	if err = env.Check(path); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	sd, err := descriptor()
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), path)
	defer func() {
		if err != nil {
			os.Remove(path)
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = windows.FlushFileBuffers(h)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return VerifyPrivate(path)
}

func Replace(tmp, path string, check func() error) error {
	if filepath.Dir(tmp) != filepath.Dir(path) {
		return env.ErrEscape
	}
	if err := env.Check(tmp); err != nil {
		return err
	}
	if err := env.Check(path); err != nil {
		return err
	}
	from, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	for attempt := 0; attempt <= 5; attempt++ {
		if attempt > 0 {
			time.Sleep((50 * time.Millisecond) << (attempt - 1))
		}
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		err = windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
	}
	return err
}

func Write(path string, data []byte) error {
	return WriteChecked(path, data, nil)
}

// WriteChecked repeats the revision check after staging and on every retry.
func WriteChecked(path string, data []byte, check func() error) error {
	tmp := TempName(path, uuid.NewString())
	if err := Stage(tmp, data); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return Replace(tmp, path, check)
}
