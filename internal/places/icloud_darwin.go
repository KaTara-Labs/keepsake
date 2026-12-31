//go:build darwin && cgo

package places

/*
#cgo CFLAGS: -fobjc-arc -x objective-c
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
#import <Foundation/Foundation.h>

static int inICloud(const char *path) {
	@autoreleasepool {
		NSString *p = [NSString stringWithUTF8String:path];
		return p && [NSFileManager.defaultManager isUbiquitousItemAtURL:[NSURL fileURLWithPath:p isDirectory:YES]];
	}
}
*/
import "C"

import "unsafe"

// askICloud asks macOS whether iCloud Drive looks after a folder.
func askICloud(path string) bool {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	return C.inICloud(p) != 0
}
