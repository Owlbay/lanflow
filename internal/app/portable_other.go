//go:build !windows

package app

// portableDataDir 在非 Windows 平台上不启用便携目录，始终返回空字符串，
// 让 DefaultOptions 继续使用平台常规的用户数据目录。
func portableDataDir(string) string { return "" }
