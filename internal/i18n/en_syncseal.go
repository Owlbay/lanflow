package i18n

// English of the sync passphrase: secrets sealed into lanflow.yaml
// (internal/syncfile/seal.go, internal/app/configseal.go) and its part of
// 设置 › 同步 › 配置同步.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			// internal/syncfile
			"salt 应为至少 16 字节的 base64":                         "salt should be base64 of at least 16 bytes",
			"webdavPassword 应为 keychain:<id> 引用或 enc:v1: 加密值": "webdavPassword should be a keychain:<id> reference or an enc:v1: sealed value",
			"不支持的密钥派生方式「%s」":                                  "unsupported key derivation \"%s\"",
			"加密的值已损坏，或不属于这个字段。":                               "the encrypted value is damaged, or belongs to another field.",
			"加密的值应为 enc:v1:<base64>":                          "an encrypted value should be enc:v1:<base64>",
			"同步口令不正确。":                                        "The sync passphrase is not correct.",
			"同步口令至少需要 8 个字符。":                                 "The sync passphrase needs at least 8 characters.",
			"密钥派生参数超出允许范围":                                    "the key derivation parameters are out of range",
			"有加密的值，但文件缺少 encryption（口令参数）":                    "there are encrypted values, but the file has no encryption block (passphrase parameters)",
			"订阅链接应为 keychain:<id> 引用、enc:v1: 加密值或 http(s) 链接": "the subscription link should be a keychain:<id> reference, an enc:v1: encrypted value or an http(s) link",
			// internal/syncfile/seal.go (encryption.mac), filemac.go
			"校验码 mac 应为 64 位十六进制数":        "the mac should be 64 hexadecimal digits",
			"同步文件没有用同步口令加密，无法确认它是否被改动。":   "The sync file is not encrypted with a sync passphrase, so whether it was changed cannot be checked.",
			"同步文件缺少校验码，可能由旧版本写入，或校验码被删除。": "The sync file has no check code: it was written by an older version, or the code was removed.",
			"同步文件的校验码不符，文件可能被改动过。":        "The sync file's check code does not match; the file may have been changed.",
			// internal/app/configseal.go
			"同步文件中没有用口令加密的链接。":          "The sync file has no links encrypted with a passphrase.",
			"同步文件无效：%v":                 "The sync file is invalid: %v",
			"本机没有可用的钥匙串，无法保存同步口令派生的密钥。": "This machine has no keychain to keep the key derived from the sync passphrase.",
			"请先输入当前的同步口令解锁，再修改口令。":      "Enter the current sync passphrase to unlock first, then change it.",
			"现在读不到同步文件，不能设置或修改同步口令。请等同步文件夹可用，或立即同步一次后再试。": "The sync file can't be read right now, so the sync passphrase can't be set or changed. Try again once the sync folder is available, or after you sync now.",
			// internal/view/settings/syncpass.go, configsync.go; overview
			"用口令加密链接":             "Encrypt links with a passphrase",
			"关闭口令加密？":             "Turn off passphrase encryption?",
			"关闭加密":                "Turn Off",
			"同步口令":                "Sync passphrase",
			"修改口令…":               "Change Passphrase…",
			"在本机忘记口令":             "Forget on This Device",
			"在本机忘记同步口令？":          "Forget the sync passphrase on this machine?",
			"忘记口令":                "Forget",
			"已在本机忘记同步口令":          "The sync passphrase is forgotten on this machine",
			"请输入同步口令。":            "Enter the sync passphrase.",
			"两次输入的口令不一致。":         "The two passphrases do not match.",
			"同步口令正确，已解锁订阅链接":      "Passphrase accepted; subscription links unlocked",
			"已用口令加密同步文件中的链接":      "Links in the sync file are now encrypted with the passphrase",
			"同步口令已修改；其他设备需要输入新口令": "Sync passphrase changed; other devices need the new one",
			"同步口令不正确，请重新输入。":      "The sync passphrase is not correct. Try again.",
			"设置同步口令":              "Set Sync Passphrase",
			"加密":                  "Encrypt",
			"修改同步口令":              "Change Sync Passphrase",
			"修改口令":                "Change",
			"输入同步口令":              "Enter Sync Passphrase",
			"再次输入口令":              "Repeat passphrase",
			"输入口令…":               "Enter Passphrase…",
			"输入同步口令以解锁订阅链接。":      "Enter the sync passphrase to unlock the subscription links.",
		}
	})
}
