package env

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func tempTree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func treeOf(t *testing.T, root string) (files []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// TestCleanTemp: at the start the files the last run left go, and nothing else
// of the temporary directory, which on Android is the app's cache.
func TestCleanTemp(t *testing.T) {
	const id = "3F2504E0-4F89-41D3-9A0C-0305E82C3301"
	temp, users := t.TempDir(), t.TempDir()
	tempTree(t, users, "mine.yaml", "123/mine.yaml")
	tempTree(t, temp,
		"save1234567/lanflow-diagnostics-20261224-1200.zip",
		"save89/.lanflow.zip.tmp-1", // half written
		"lanflow-export42/lanflow.yaml",
		"lanflow-pack42/lanflow.lanflow",
		id+"/lanflow.lanflow",
		"com.lanflow.app-Inbox/lanflow.yaml",
		"com.lanflow.app-Inbox/bundle/a",
		"picked/1234567890/sub.yaml",
	)
	keep := []string{
		"lanflow-501.sock",
		"save1234", // a file, not a directory
		"saved/a.yaml",
		"save/a.yaml",
		"my-save12/a.yaml",
		"lanflow-export/a.yaml",
		"updates/Lanflow-0.1.40.apk",
		"clipboard/image.png",
		"other/lanflow.yaml",
		"3F2504E0-4F89-41D3-9A0C-0305E82C3302/image.jpg",   // not of ours
		"3F2504E0-4F89-41D3-9A0C-0305E82C3303/lanflow.lan", // with another beside it
		"3F2504E0-4F89-41D3-9A0C-0305E82C3303/other",
	}
	tempTree(t, temp, keep...)
	for _, l := range []string{"save777", "picked/link", "x-Inbox"} { // links to the user's files
		if err := os.Symlink(users, filepath.Join(temp, l)); err != nil {
			t.Skip(err) // Windows without the right to
		}
	}
	keep = append(keep, "save777", "x-Inbox")
	cleanTemp(temp)
	slices.Sort(keep)
	got := treeOf(t, temp)
	slices.Sort(got)
	if strings.Join(got, "\n") != strings.Join(keep, "\n") {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(keep, "\n"))
	}
	if got := treeOf(t, users); len(got) != 2 {
		t.Errorf("the user's files: %q", got)
	}
	cleanTemp(filepath.Join(temp, "none"))
}

// TestDropTemp: only a file in a directory of the temporary one goes, where it
// really is there, and only on phones and tablets.
func TestDropTemp(t *testing.T) {
	root := t.TempDir()
	temp, users := filepath.Join(root, "real"), filepath.Join(root, "users")
	tempTree(t, temp, "a-Inbox/one", "a-Inbox/two", "picked/1/one", "picked/2/one", "picked/2/two", "c.sock", "dir/sub/one", "a-Inbox/linked")
	tempTree(t, users, "mine", "d/mine")
	tempTree(t, root, "real-too/mine")
	link := filepath.Join(root, "link") // as /var is to /private/var
	if err := os.Symlink(temp, link); err != nil {
		t.Skip(err)
	}
	for from, to := range map[string]string{"out": users, "a-Inbox/mine": filepath.Join(users, "mine")} {
		if err := os.Symlink(to, filepath.Join(temp, from)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", link)
	t.Setenv("TMP", link)
	e := &Env{}
	drop := func(form Form, rel string) bool {
		e.SetForm(form)
		path := filepath.Join(root, rel)
		if strings.Contains(rel, "..") {
			path = root + "/" + rel // as given, not cleaned
		}
		e.DropTemp(path)
		_, err := os.Lstat(path)
		return err != nil
	}
	for _, x := range []struct {
		path string
		gone bool
	}{
		{"real/c.sock", false},
		{"real/dir/sub", false}, // a directory
		{"real/a-Inbox/mine", false},
		{"real/out/mine", false},
		{"real/out/d/mine", false},
		{"real/../users/mine", false},
		{"real-too/mine", false},
		{"users/mine", false},
		{"real/a-Inbox/one", true},
		{"link/a-Inbox/linked", true},
		{"link/picked/1/one", true},
		{"real/picked/2/one", true},
	} {
		if drop(FormDesktop, x.path) {
			t.Errorf("a computer removed %s", x.path)
		}
		if gone := drop(FormPhone, x.path); gone != x.gone {
			t.Errorf("%s: gone %v, want %v", x.path, gone, x.gone)
		}
	}
	e.DropTemp("")
	e.DropTemp(filepath.Join(temp, "none", "one"))
	for dir, want := range map[string]bool{"a-Inbox": true, "picked/1": false, "picked/2/two": true, "dir/sub/one": true} {
		if _, err := os.Lstat(filepath.Join(temp, dir)); (err == nil) != want {
			t.Errorf("%s there: %v, want %v", dir, err == nil, want)
		}
	}
	drop(FormTablet, "real/a-Inbox/two")
	if _, err := os.Stat(filepath.Join(temp, "a-Inbox")); err != nil {
		t.Errorf("the system's directory: %v", err)
	}
	if got := treeOf(t, users); len(got) != 2 {
		t.Errorf("the user's files: %q", got)
	}
}
