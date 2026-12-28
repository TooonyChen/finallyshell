//go:build windows

package main

import (
	"encoding/hex"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

var (
	crypt32          = syscall.NewLazyDLL("crypt32.dll")
	cryptProtectData = crypt32.NewProc("CryptProtectData")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	localFree        = kernel32.NewProc("LocalFree")
)

// rdpPasswordLine returns the .rdp password line for password: the bytes
// of the password in UTF-16, encrypted for the current user with DPAPI,
// as mstsc reads them. "" when password is empty or cannot be protected.
func rdpPasswordLine(password string) string {
	if password == "" {
		return ""
	}
	u := utf16.Encode([]rune(password))
	raw := make([]byte, len(u)*2)
	for i, c := range u {
		raw[2*i] = byte(c)
		raw[2*i+1] = byte(c >> 8)
	}
	in := dataBlob{cbData: uint32(len(raw)), pbData: &raw[0]}
	var out dataBlob
	r, _, _ := cryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0x1, // CRYPTPROTECT_UI_FORBIDDEN
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return ""
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	blob := unsafe.Slice(out.pbData, out.cbData)
	return "password 51:b:" + strings.ToUpper(hex.EncodeToString(blob)) + "\r\n"
}
