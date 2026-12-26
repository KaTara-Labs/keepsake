//go:build windows

package region

import (
	"syscall"
	"unsafe"
)

var getLocaleInfoEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLocaleInfoEx")

// LCTYPE values (winnls.h).
const (
	localeSShortDate  = 0x1F
	localeSTimeFormat = 0x1003
	localeSName       = 0x5C
)

// info reads one value of the user's regional format.
func info(lctype uint32) string {
	if getLocaleInfoEx.Find() != nil {
		return ""
	}
	buf := make([]uint16, 128)
	// A nil locale name is LOCALE_NAME_USER_DEFAULT: the user's own format.
	n, _, _ := getLocaleInfoEx.Call(0, uintptr(lctype), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// read takes the region from Windows' regional format: its short date
// pattern, its time pattern and its name.
func read() Info {
	i := Info{Order: OrderOfPattern(info(localeSShortDate)), Locale: info(localeSName)}
	i.Hour12, i.Hour12Known = Hour12OfPattern(info(localeSTimeFormat))
	if i.Order == "" {
		i.Order = fromTag(i.Locale)
	}
	return i
}
