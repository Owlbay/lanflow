//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"

	"lanflow/internal/syncfile"
)

// detectICloudDir locates Lanflow's iCloud Drive folder on Windows when
// iCloud for Windows is installed (%USERPROFILE%\iCloudDrive\Lanflow, or
// the path recorded in the Windows registry).
func detectICloudDir(home string) string {
	for _, drive := range windowsICloudDrives(home) {
		if fi, err := os.Stat(drive); err == nil && fi.IsDir() {
			return filepath.Join(drive, syncfile.ICloudSubdir)
		}
	}
	return ""
}

func windowsICloudDrives(home string) []string {
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		for _, prev := range out {
			if strings.EqualFold(prev, p) {
				return
			}
		}
		out = append(out, p)
	}
	if home != "" {
		add(syncfile.ICloudDriveWindows(home))
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Apple Inc.\Internet Services\iCloudDrive`, registry.QUERY_VALUE); err == nil {
		if p, _, err := k.GetStringValue("LocalPath"); err == nil {
			add(p)
		}
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		// iCloud for Windows (Microsoft Store) registers its shell folder GUID here.
		if p, _, err := k.GetStringValue("{F0D63F85-37EC-4097-B30D-61B4A8917118}"); err == nil {
			add(os.ExpandEnv(p))
		}
		_ = k.Close()
	}
	return out
}

// winHydrating holds the files platformDownloadICloud is having
// downloaded, by path, with when it started.
var winHydrating struct {
	sync.Mutex
	m map[string]time.Time
}

// platformDownloadICloud triggers Windows Cloud Files (iCloud for Windows /
// OneDrive) on-demand hydration by opening the placeholder and reading 1
// byte. The read waits for the download, so it runs in the background (one
// per file at a time) and this returns at once, as brctl does on macOS.
func platformDownloadICloud(path string) error {
	winHydrating.Lock()
	if _, busy := winHydrating.m[path]; busy {
		winHydrating.Unlock()
		return nil
	}
	if winHydrating.m == nil {
		winHydrating.m = map[string]time.Time{}
	}
	winHydrating.m[path] = time.Now()
	winHydrating.Unlock()
	go func() {
		defer func() {
			winHydrating.Lock()
			delete(winHydrating.m, path)
			winHydrating.Unlock()
		}()
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		var buf [1]byte
		_, _ = f.Read(buf[:])
	}()
	return nil
}

// platformICloudPending reports whether fi is a Files On-Demand
// placeholder: reading it downloads it first.
func platformICloudPending(fi os.FileInfo) bool {
	const (
		offline            = 0x00001000 // FILE_ATTRIBUTE_OFFLINE
		recallOnOpen       = 0x00040000 // FILE_ATTRIBUTE_RECALL_ON_OPEN
		recallOnDataAccess = 0x00400000 // FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
	)
	a, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return ok && a.FileAttributes&(offline|recallOnOpen|recallOnDataAccess) != 0
}

// platformCoordinatedRead reads a file of the sync folder's data/. Reading
// a Files On-Demand placeholder downloads it first; a read not done within
// dataHydrateTimeout (counted from when dataDownloadAll asked for the file,
// if earlier, so a plan of many evicted items waits once) is
// errDataPlaceholder, and the item is incomplete.
func platformCoordinatedRead(path string) ([]byte, error) {
	deadline := time.Now().Add(dataHydrateTimeout)
	winHydrating.Lock()
	if start, ok := winHydrating.m[path]; ok && start.Add(dataHydrateTimeout).Before(deadline) {
		deadline = start.Add(dataHydrateTimeout)
	}
	winHydrating.Unlock()
	return readWithin(defaultCoordinatedRead, path, deadline)
}

// platformCoordinatedWrite writes a file of the sync folder's data/
// atomically.
func platformCoordinatedWrite(path string, b []byte) error { return defaultCoordinatedWrite(path, b) }

func saveSyncDirBookmark(string, string) {}

func restoreSyncDirBookmark(string, string) string { return "" }
