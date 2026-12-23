//go:build ios

package app

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
#include <string.h>
#import <Foundation/Foundation.h>

// lanflowExcludeFromBackup leaves the directory dir and all it holds out of
// the iCloud and computer backups. It returns NULL on success, else a
// malloc'd message.
static char *lanflowExcludeFromBackup(const char *dir) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:dir] isDirectory:YES];
		NSError *err = nil;
		if ([url setResourceValue:@YES forKey:NSURLIsExcludedFromBackupKey error:&err]) {
			return NULL;
		}
		return strdup(err != nil ? err.localizedDescription.UTF8String : "failed");
	}
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// excludeFromBackup keeps dir and all it holds out of the system's backup.
// The mark is on the directory, as a file loses its own when it is replaced.
func excludeFromBackup(dir string) error {
	cp := C.CString(dir)
	defer C.free(unsafe.Pointer(cp))
	if msg := C.lanflowExcludeFromBackup(cp); msg != nil {
		defer C.free(unsafe.Pointer(msg))
		return fmt.Errorf("exclude from backup: %s", C.GoString(msg))
	}
	return nil
}
