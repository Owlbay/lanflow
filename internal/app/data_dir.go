package app

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"lanflow/internal/i18n"
)

// MoveDataDir moves the whole data directory from to to and removes from: the
// app keeps its settings, subscriptions and overrides when its data directory
// changes (a portable copy on Windows: <exe dir>\data).
//
// It does nothing when to already exists — a second start, or a folder the
// user filled in himself, is never merged over — and when the two paths are
// equal or either is empty. A missing from just makes to.
//
// A move inside one volume is a single rename; across volumes the tree is
// copied to a temporary sibling of to and renamed into place, so a copy that
// another process started first loses the rename and is thrown away instead of
// being merged.
func MoveDataDir(from, to string) error {
	if from == "" || to == "" {
		return nil
	}
	from, to = filepath.Clean(from), filepath.Clean(to)
	switch {
	case from == to:
		return nil
	case exists(to):
		return nil
	case !exists(from):
		return os.MkdirAll(to, 0o700)
	}
	if err := os.Rename(from, to); err == nil {
		return nil // same volume: nothing to copy
	}
	return copyThenRemove(from, to)
}

// copyThenRemove copies from to to across volumes and then removes from.
func copyThenRemove(from, to string) error {
	tmp := to + ".migrating"
	_ = os.RemoveAll(tmp) // a leftover of an earlier interrupted move
	if err := os.CopyFS(tmp, os.DirFS(from)); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf(i18n.T("复制数据目录失败：%w"), err)
	}
	if err := os.Rename(tmp, to); err != nil {
		_ = os.RemoveAll(tmp)
		if exists(to) {
			return nil // another process moved it first: its copy wins
		}
		return fmt.Errorf(i18n.T("放置数据目录失败：%w"), err)
	}
	if err := os.RemoveAll(from); err != nil {
		// The new directory is complete, so the app runs on it: the old one
		// staying behind is clutter, not a failure to start.
		// 新目录已完整就位，仅记录警告日志并返回 nil，避免调用方误回退到旧目录造成数据分裂。
		log.Print(i18n.Tf("删除旧数据目录 %s 失败（已切换到 %s）：%v", from, to, err))
	}
	return nil
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
