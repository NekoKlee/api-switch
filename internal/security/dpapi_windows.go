package security

import (
	"encoding/base64"
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var entropy = []byte("github.com/NekoKlee/api-switch/profiles/v1")

func blob(b []byte) *windows.DataBlob {
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}
func convert(b []byte, protect bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("ERR_EMPTY_DPAPI")
	}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(blob(b), nil, blob(entropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(blob(b), nil, blob(entropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	raw := unsafe.Slice(out.Data, out.Size)
	defer clear(raw)
	return append([]byte(nil), raw...), nil
}
func Protect(v string) (string, error) {
	data, err := convert([]byte(v), true)
	if err != nil {
		return "", err
	}
	return "dpapi:" + base64.StdEncoding.EncodeToString(data), nil
}
func Unprotect(cipher string) (string, error) {
	encoded, ok := strings.CutPrefix(cipher, "dpapi:")
	if !ok {
		return "", errors.New("ERR_NOT_DPAPI")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	plain, err := convert(data, false)
	defer clear(plain)
	return string(plain), err
}
