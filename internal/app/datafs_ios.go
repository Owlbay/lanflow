//go:build ios

package app

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
#include <string.h>
#import <Foundation/Foundation.h>

// lanflowCoordinatedRead reads path under an NSFileCoordinator read, so it
// waits for the iCloud daemon to finish writing the file. On success it
// returns NULL with the bytes in *out (malloc'd, NULL when empty) and their
// length in *outLen; else a malloc'd message, with *missing set when the
// file is not there.
static char *lanflowCoordinatedRead(const char *path, void **out, size_t *outLen, int *missing) {
	@autoreleasepool {
		*out = NULL;
		*outLen = 0;
		*missing = 0;
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
		NSFileCoordinator *fc = [[NSFileCoordinator alloc] initWithFilePresenter:nil];
		__block NSData *data = nil;
		__block NSError *readErr = nil;
		NSError *coordErr = nil;
		[fc coordinateReadingItemAtURL:url options:0 error:&coordErr byAccessor:^(NSURL *u) {
			NSError *e = nil;
			data = [NSData dataWithContentsOfURL:u options:0 error:&e];
			readErr = e;
		}];
		if (data == nil) {
			NSError *err = coordErr != nil ? coordErr : readErr;
			if (err != nil && [err.domain isEqualToString:NSCocoaErrorDomain] &&
			    (err.code == NSFileReadNoSuchFileError || err.code == NSFileNoSuchFileError)) {
				*missing = 1;
			}
			return strdup(err != nil ? err.localizedDescription.UTF8String : "read failed");
		}
		if (data.length > 0) {
			void *buf = malloc(data.length);
			if (buf == NULL) {
				return strdup("out of memory");
			}
			memcpy(buf, data.bytes, data.length);
			*out = buf;
			*outLen = data.length;
		}
		return NULL;
	}
}

// lanflowCoordinatedWrite replaces path with len bytes under an
// NSFileCoordinator write (atomic, mode 0600). It returns NULL on success,
// else a malloc'd message.
static char *lanflowCoordinatedWrite(const char *path, const void *bytes, size_t len) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
		NSData *data = [NSData dataWithBytes:bytes length:len];
		NSFileCoordinator *fc = [[NSFileCoordinator alloc] initWithFilePresenter:nil];
		__block BOOL ok = NO;
		__block NSError *writeErr = nil;
		NSError *coordErr = nil;
		[fc coordinateWritingItemAtURL:url options:NSFileCoordinatorWritingForReplacing error:&coordErr byAccessor:^(NSURL *u) {
			NSError *e = nil;
			ok = [data writeToURL:u options:NSDataWritingAtomic error:&e];
			if (ok) {
				[NSFileManager.defaultManager setAttributes:@{NSFilePosixPermissions: @(0600)} ofItemAtPath:u.path error:nil];
			}
			writeErr = e;
		}];
		if (ok) {
			return NULL;
		}
		NSError *err = coordErr != nil ? coordErr : writeErr;
		return strdup(err != nil ? err.localizedDescription.UTF8String : "write failed");
	}
}
*/
import "C"

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"
)

// platformCoordinatedRead reads a file of the sync folder's data/ under
// NSFileCoordinator. A file not downloaded is not read, which would wait
// for the download: missing (an iCloud placeholder beside it is
// errDataPlaceholder in dataReadFile) or evicted (errDataPlaceholder);
// dataDownloadAll has asked iCloud for it.
func platformCoordinatedRead(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if platformICloudPending(fi) {
		return nil, fmt.Errorf("%w: %s", errDataPlaceholder, filepath.Base(path))
	}
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	var out unsafe.Pointer
	var n C.size_t
	var missing C.int
	if msg := C.lanflowCoordinatedRead(cp, &out, &n, &missing); msg != nil {
		defer C.free(unsafe.Pointer(msg))
		if missing != 0 {
			return nil, &fs.PathError{Op: "read", Path: path, Err: fs.ErrNotExist}
		}
		return nil, fmt.Errorf("read %s: %s", filepath.Base(path), C.GoString(msg))
	}
	if out == nil {
		return []byte{}, nil
	}
	defer C.free(out)
	return C.GoBytes(out, C.int(n)), nil
}

// platformCoordinatedWrite writes a file of the sync folder's data/
// atomically under NSFileCoordinator, so the iCloud daemon does not
// upload a half-written file.
func platformCoordinatedWrite(path string, b []byte) error {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	var p unsafe.Pointer
	if len(b) > 0 {
		p = unsafe.Pointer(&b[0]) // bytes only: cgo may take it for the call
	}
	if msg := C.lanflowCoordinatedWrite(cp, p, C.size_t(len(b))); msg != nil {
		defer C.free(unsafe.Pointer(msg))
		return fmt.Errorf("write %s: %s", filepath.Base(path), C.GoString(msg))
	}
	return nil
}
