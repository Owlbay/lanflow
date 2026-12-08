//go:build ios

package app

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
#include <string.h>
#import <Foundation/Foundation.h>

// lanflowICloudContainerDir returns <ubiquity-container>/Documents for
// iCloud.com.lanflow.app when the app is signed with iCloud Documents
// entitlement and the user is signed into iCloud, or NULL otherwise.
static char *lanflowICloudContainerDir(const char *containerID) {
	@autoreleasepool {
		NSString *cid = containerID && containerID[0] ? [NSString stringWithUTF8String:containerID] : nil;
		NSURL *url = [NSFileManager.defaultManager URLForUbiquityContainerIdentifier:cid];
		if (url == nil) {
			return NULL;
		}
		NSURL *docs = [url URLByAppendingPathComponent:@"Documents" isDirectory:YES];
		return strdup(docs.path.fileSystemRepresentation);
	}
}

// lanflowICloudStartDownload asks iOS to download an evicted iCloud file.
static char *lanflowICloudStartDownload(const char *path) {
	@autoreleasepool {
		if (!path || !path[0]) {
			return strdup("empty path");
		}
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
		NSError *err = nil;
		BOOL ok = [NSFileManager.defaultManager startDownloadingUbiquitousItemAtURL:url error:&err];
		if (!ok && err != nil) {
			return strdup(err.localizedDescription.UTF8String);
		}
		return NULL;
	}
}

// lanflowCreateBookmark creates a security-scoped bookmark for dirPath so iOS
// retains access to a user-picked iCloud Drive / Files folder across restarts.
static void *lanflowCreateBookmark(const char *dirPath, size_t *outLen) {
	@autoreleasepool {
		*outLen = 0;
		if (!dirPath || !dirPath[0]) {
			return NULL;
		}
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:dirPath] isDirectory:YES];
		BOOL started = [url startAccessingSecurityScopedResource];
		NSError *err = nil;
		NSData *data = [url bookmarkDataWithOptions:0
		             includingResourceValuesForKeys:nil
		                              relativeToURL:nil
		                                      error:&err];
		if (started) {
			[url stopAccessingSecurityScopedResource];
		}
		if (data == nil || data.length == 0) {
			return NULL;
		}
		void *buf = malloc(data.length);
		if (buf == NULL) {
			return NULL;
		}
		memcpy(buf, data.bytes, data.length);
		*outLen = data.length;
		return buf;
	}
}

// lanflowResolveBookmark resolves a persisted security-scoped bookmark and
// starts accessing the resource for the lifetime of this process.
static char *lanflowResolveBookmark(const void *bytes, size_t len) {
	@autoreleasepool {
		if (!bytes || len == 0) {
			return NULL;
		}
		NSData *data = [NSData dataWithBytes:bytes length:len];
		BOOL stale = NO;
		NSError *err = nil;
		NSURL *url = [NSURL URLByResolvingBookmarkData:data
		                                       options:0
		                                 relativeToURL:nil
		                           bookmarkDataIsStale:&stale
		                                         error:&err];
		if (url == nil) {
			return NULL;
		}
		[url startAccessingSecurityScopedResource];
		return strdup(url.path.fileSystemRepresentation);
	}
}
*/
import "C"

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"lanflow/internal/syncfile"
)

const syncBookmarkFile = "sync-bookmark.bin"

// detectICloudDir returns the app's iCloud Drive ubiquity container Documents
// directory on iOS when iCloud is available and entitled, or "" otherwise.
func detectICloudDir(string) string {
	cid := C.CString(syncfile.ICloudContainerID)
	defer C.free(unsafe.Pointer(cid))
	p := C.lanflowICloudContainerDir(cid)
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

// platformDownloadICloud asks iOS to download an evicted iCloud Drive item.
func platformDownloadICloud(path string) error {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	errStr := C.lanflowICloudStartDownload(cp)
	if errStr == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(errStr))
	return errors.New(C.GoString(errStr))
}

// saveSyncDirBookmark persists a security-scoped bookmark for a user-picked
// folder (such as iCloud Drive/Lanflow) so access survives app restarts on iOS.
func saveSyncDirBookmark(dataDir, dir string) {
	if dataDir == "" {
		return
	}
	bmPath := filepath.Join(dataDir, syncBookmarkFile)
	if dir == "" {
		_ = os.Remove(bmPath)
		return
	}
	cdir := C.CString(dir)
	defer C.free(unsafe.Pointer(cdir))
	var n C.size_t
	buf := C.lanflowCreateBookmark(cdir, &n)
	if buf == nil || n == 0 {
		return
	}
	defer C.free(buf)
	data := C.GoBytes(buf, C.int(n))
	_ = writeFileAtomic(bmPath, data, 0o600)
}

// restoreSyncDirBookmark re-activates the persisted security-scoped bookmark
// on iOS startup and returns the resolved folder path (or "" if none).
func restoreSyncDirBookmark(dataDir, dir string) string {
	if dataDir == "" || dir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dataDir, syncBookmarkFile))
	if err != nil || len(data) == 0 {
		return ""
	}
	p := C.lanflowResolveBookmark(unsafe.Pointer(&data[0]), C.size_t(len(data)))
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}
