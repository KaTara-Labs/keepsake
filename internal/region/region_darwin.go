//go:build darwin && cgo

package region

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>

// kept copies a CoreFoundation string into out, "" when it does not fit.
static void kept(CFStringRef s, char *out, int size) {
	out[0] = 0;
	if (s && !CFStringGetCString(s, out, size, kCFStringEncodingUTF8)) out[0] = 0;
}

// regionRead gives the short date's pattern, the short time's pattern and
// the region's name, as the user set them in System Settings.
static void regionRead(char *date, char *clock, char *name, int size) {
	date[0] = clock[0] = name[0] = 0;
	CFLocaleRef l = CFLocaleCopyCurrent();
	if (!l) return;
	kept(CFLocaleGetIdentifier(l), name, size);
	CFDateFormatterRef d = CFDateFormatterCreate(NULL, l, kCFDateFormatterShortStyle, kCFDateFormatterNoStyle);
	if (d) {
		kept(CFDateFormatterGetFormat(d), date, size);
		CFRelease(d);
	}
	CFDateFormatterRef t = CFDateFormatterCreate(NULL, l, kCFDateFormatterNoStyle, kCFDateFormatterShortStyle);
	if (t) {
		kept(CFDateFormatterGetFormat(t), clock, size);
		CFRelease(t);
	}
	CFRelease(l);
}
*/
import "C"

// read takes the region from the Mac's Language & Region settings. An app
// opened from Finder has none of the locale variables a Terminal has.
func read() Info {
	var date, clock, name [128]C.char
	C.regionRead(&date[0], &clock[0], &name[0], C.int(len(date)))
	i := Info{Order: OrderOfPattern(C.GoString(&date[0])), Locale: C.GoString(&name[0])}
	i.Hour12, i.Hour12Known = Hour12OfPattern(C.GoString(&clock[0]))
	if i.Order == "" {
		i.Order = fromTag(i.Locale)
	}
	return i
}
