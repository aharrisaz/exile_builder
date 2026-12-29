package bot

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The token is encrypted with the Windows account's own key, so the file is
// useless on another PC or to another user.

func SaveToken(path, token string) error {
	b, err := dpapi([]byte(token), true)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func LoadToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	b, err = dpapi(b, false)
	return string(b), err
}

func dpapi(in []byte, protect bool) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("nothing to read")
	}
	src := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	var dst windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dst)
	} else {
		err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dst)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(dst.Data)))
	return append([]byte(nil), unsafe.Slice(dst.Data, dst.Size)...), nil
}
