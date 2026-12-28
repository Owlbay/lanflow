package i18n

// English of the root certificate of 抓包: internal/app/capture_root.go and
// internal/view/capture/cert.go.
func init() {
	registerEN(func() map[string]string {
		return map[string]string{
			"抓包根证书 7 天没用，私钥已删除。":                         "The capture root certificate was not used for 7 days, and its private key has been deleted.",
			"抓包根证书已过期，私钥已删除。":                            "The capture root certificate has expired, and its private key has been deleted.",
			"系统里还留着对它的信任。":                               "The system still trusts it.",
			"抓包根证书 7 天没用，私钥已删除。系统里还留着对它的信任。":             "The capture root certificate was not used for 7 days, and its private key has been deleted. The system still trusts it.",
			"抓包根证书已过期，私钥已删除。系统里还留着对它的信任。":                "The capture root certificate has expired, and its private key has been deleted. The system still trusts it.",
			"抓包根证书的私钥已删除。系统里还留着对它的信任。":                   "The private key of the capture root certificate has been deleted. The system still trusts it.",
			"根证书的私钥已删除，请先在「抓包」页重新生成根证书。":                 "The root certificate's private key has been deleted: regenerate the root certificate on the Capture page first.",
			"没有移除，系统仍信任这张根证书。":                           "Not removed: the system still trusts this root certificate.",
			"没有移除，系统仍信任这张根证书：%v":                         "Not removed, the system still trusts this root certificate: %v",
			"系统已不再信任根证书，但私钥没有删除：%v":                      "The system no longer trusts the root certificate, but its private key was not deleted: %v",
			"系统已不再信任根证书，但证书还留在钥匙串里：%v":                   "The system no longer trusts the root certificate, but the certificate is still in the keychain: %v",
			"Lanflow 不能在这个系统上安装根证书。请在「抓包」页导出证书，再让系统信任它。": "Lanflow cannot install a root certificate on this system. Export it on the Capture page, then have the system trust it.",
			"重新生成抓包根证书":                                  "Regenerate the capture root certificate",
			"移除旧的抓包根证书":                                  "Remove old capture root certificates",
			"系统会要求确认。":                                   "The system asks you to confirm.",
			"会生成新的根证书并请求系统信任，旧根证书的信任和私钥随后移除；正在解密的连接会断开。系统会要求确认，可能询问两次。": "A new root is made and submitted for trust, then the old root's trust and key are removed; decrypted connections are closed. The system asks you to confirm, possibly twice.",
			"旧根证书的私钥会删除，解密会关闭。新证书要重新导出，并让系统信任。":                         "The old root's private key is deleted and decryption turns off. Export the new certificate and have the system trust it.",
			"解密需要系统信任 Lanflow 根证书。": "Decryption needs the system to trust the Lanflow root certificate.",
			"导出证书…": "Export Certificate…",
			"Debian、Ubuntu：把导出的证书放进 /usr/local/share/ca-certificates，运行 sudo update-ca-certificates。\nFedora：放进 /etc/pki/ca-trust/source/anchors，运行 sudo update-ca-trust。": "Debian, Ubuntu: put the exported certificate in /usr/local/share/ca-certificates and run sudo update-ca-certificates.\nFedora: put it in /etc/pki/ca-trust/source/anchors and run sudo update-ca-trust.",
			"删除当时放进去的证书文件，再运行 sudo update-ca-certificates 或 sudo update-ca-trust。":                                                                                         "Delete the certificate file you put there, then run sudo update-ca-certificates or sudo update-ca-trust.",
			"在系统设置的「VPN 与设备管理」里移除描述文件。":                                                                                                                                    "Remove the profile under VPN & Device Management in the system settings.",
			"删除根证书私钥…": "Delete Root Certificate Key…",
			"删除根证书私钥？": "Delete the root certificate's private key?",
			"解密会关闭。再次开启需要重新生成根证书，并让系统信任。": "Decryption turns off. To turn it on again, regenerate the root certificate and have the system trust it.",
			"已删除根证书私钥": "Root certificate key deleted",
		}
	})
}
