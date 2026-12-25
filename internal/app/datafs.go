package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/syncfile"
)

// File access of the data bundle (databundle.go) in the sync folder. Every
// read and write of data/ goes through platformCoordinatedRead and
// platformCoordinatedWrite: on iOS they coordinate with the iCloud daemon
// (NSFileCoordinator, datafs_ios.go); on macOS a read of a file iCloud has
// evicted (dataless) does not wait for it (icloud_darwin.go); on Windows a
// read Files On-Demand does not deliver within dataHydrateTimeout gives up
// (icloud_windows.go); elsewhere they are a plain read and an atomic write
// (datafs_default.go).

// errDataPlaceholder says a file of data/ is not downloaded yet: an iCloud
// placeholder, an evicted (dataless) file, or one the cloud service did
// not deliver in time. The plan shows its item as incomplete.
var errDataPlaceholder = errors.New("data bundle: iCloud placeholder")

// dataHydrateTimeout is how long a read of data/ waits for a cloud
// service (Windows Files On-Demand) to download the file.
const dataHydrateTimeout = 30 * time.Second

// dataReadFile reads a file of data/. Reading the manifest first asks
// iCloud to download every file of data/ not downloaded yet
// (dataDownloadAll), so the items' downloads run while the plan reads.
// A file not downloaded returns errDataPlaceholder; a file that is not
// there at all returns an error satisfying os.IsNotExist.
func (s *Service) dataReadFile(path string) ([]byte, error) {
	if filepath.Base(path) == dataManifestName {
		s.dataDownloadAll(filepath.Dir(path))
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxDataFile {
		return nil, fmt.Errorf(i18n.T("数据包文件 %s 过大（%d 字节），已拒绝读取。"), filepath.Base(path), fi.Size())
	}
	b, err := platformCoordinatedRead(path)
	if err == nil && len(b) > maxDataFile {
		return nil, fmt.Errorf(i18n.T("数据包文件 %s 过大（%d 字节），已拒绝读取。"), filepath.Base(path), len(b))
	}
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return b, err
	}
	ph := filepath.Join(filepath.Dir(path), syncfile.PlaceholderName(filepath.Base(path)))
	if _, perr := os.Stat(ph); perr == nil {
		return nil, errDataPlaceholder
	}
	return nil, err
}

// maxDataFile is the largest file of data/ that is read: anyone who can
// write the sync folder could otherwise make this machine read a file of
// any size into memory. An item holds a subscription's content at most
// (profile's maxBody, 32 MiB), sealed and encoded.
const maxDataFile = 64 << 20

// maxSyncFile is the largest lanflow.yaml (or conflict copy of it) that
// is read, like ApplyConfigFile's limit.
const maxSyncFile = 8 << 20

var errSyncFileTooLarge = i18n.Error("文件过大，不像是 Lanflow 的设置文件。")

// readSyncFile reads a lanflow.yaml of the sync folder, refusing one
// larger than maxSyncFile (what it is given may grow while it reads).
// Open errors are os.Open's, so os.IsNotExist holds for a missing file.
func readSyncFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > maxSyncFile {
		return nil, errSyncFileTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSyncFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSyncFile {
		return nil, errSyncFileTooLarge
	}
	return b, nil
}

// dataWriteFile writes a file of data/, creating its folder.
func (s *Service) dataWriteFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return platformCoordinatedWrite(path, b)
}

// dataPendingFiles lists, by the paths they will have, the files of
// dataDir (the sync folder's data/: the manifest and items/) not
// downloaded yet: iCloud placeholders (".x.icloud") and the files the
// platform reports as evicted (platformICloudPending). None: all ready.
func dataPendingFiles(dataDir string) []string {
	var out []string
	for _, dir := range []string{dataDir, filepath.Join(dataDir, dataItemsDir)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if target, ok := placeholderTarget(name); ok {
				if _, err := os.Lstat(filepath.Join(dir, target)); errors.Is(err, os.ErrNotExist) {
					out = append(out, filepath.Join(dir, target))
				}
				continue
			}
			if !e.Type().IsRegular() {
				continue
			}
			if fi, err := e.Info(); err == nil && platformICloudPending(fi) {
				out = append(out, filepath.Join(dir, name))
			}
		}
	}
	sort.Strings(out)
	return out
}

// placeholderTarget is the name of the file an iCloud placeholder name
// (".x.icloud") stands for.
func placeholderTarget(name string) (string, bool) {
	if !strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".icloud") {
		return "", false
	}
	target := strings.TrimSuffix(strings.TrimPrefix(name, "."), ".icloud")
	return target, target != ""
}

// dataDownloadAll asks iCloud to download, one by one, every file of
// dataDir not downloaded yet, and returns how many there are (0: all
// ready).
func (s *Service) dataDownloadAll(dataDir string) int {
	pending := dataPendingFiles(dataDir)
	if len(pending) == 0 {
		return 0
	}
	s.alog.Infof("data bundle: %d file(s) not downloaded yet; asking iCloud", len(pending))
	for _, p := range pending {
		s.dataAskDownload(p)
	}
	return len(pending)
}

// dataAskDownload asks iCloud to download path (the test hook of the sync
// engine, else the platform's request; unsupported platforms ignore it).
func (s *Service) dataAskDownload(path string) {
	s.cs.mu.Lock()
	dl := s.cs.download
	s.cs.mu.Unlock()
	if dl == nil {
		dl = platformDownloadICloud
	}
	if err := dl(path); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		s.alog.Warnf("data bundle: iCloud download %s: %v", filepath.Base(path), err)
	}
}

// readWithin reads path with read, giving up at deadline: a read still
// running then is a file the cloud service has not delivered yet
// (errDataPlaceholder). The read itself goes on in the background and
// ends when the service delivers the file or fails.
func readWithin(read func(string) ([]byte, error), path string, deadline time.Time) ([]byte, error) {
	type result struct {
		b   []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		b, err := read(path)
		ch <- result{b, err}
	}()
	t := time.NewTimer(time.Until(deadline))
	defer t.Stop()
	select {
	case r := <-ch:
		return r.b, r.err
	case <-t.C:
		return nil, fmt.Errorf("%w: %s not downloaded in time", errDataPlaceholder, filepath.Base(path))
	}
}

// defaultCoordinatedRead is the plain read of platformCoordinatedRead.
func defaultCoordinatedRead(path string) ([]byte, error) { return os.ReadFile(path) }

// defaultCoordinatedWrite is the atomic write (temporary file and
// rename) of platformCoordinatedWrite.
func defaultCoordinatedWrite(path string, b []byte) error { return writeFileAtomic(path, b, 0o600) }
