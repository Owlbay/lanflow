package i18n

// English of what the capture agent writes into its records and answers. The
// agent itself always writes the Chinese keys; Message translates them where
// they are shown.
func init() {
	registerWireEN(func() map[string]string {
		return map[string]string{
			"无法解析 ClientHello":    "Cannot parse the ClientHello",
			"来源不是本机或无法确认":         "The source is not this computer or cannot be confirmed",
			"非 HTTP":              "Not HTTP",
			"没有根证书":               "No root certificate",
			"没有 SNI":              "No SNI",
			"不在选择范围内":             "Not in the selection",
			"在跳过列表中":              "In the skip list",
			"证书固定，暂时跳过":           "Certificate pinned; skipped for now",
			"ECH 加密的 ClientHello": "ClientHello encrypted with ECH",
			"SNI 与目标主机不一致":        "The SNI does not match the target host",
			"内网地址被排除（可在选择中为该目标允许内网抓包）": "Private addresses are excluded (you can allow LAN capture for this target in the selection)",
			"客户端未接受证书":         "The client did not accept the certificate",
			"检测到回环，已拒绝":        "Loop detected; refused",
			"连接回流入口失败：%w":      "Failed to connect to the return inbound: %w",
			"回流入口无响应：%w":       "The return inbound did not respond: %w",
			"回流入口拒绝：%s":        "The return inbound refused: %s",
			"并发解密连接已达上限":       "The limit of concurrent decrypted connections was reached",
			"上游握手失败，已透传":       "Upstream handshake failed; passed through",
			"上游要求客户端证书，已透传":    "The upstream asks for a client certificate; passed through",
			"上游证书无效，已透传":       "Invalid upstream certificate; passed through",
			"签发证书失败：%s":        "Failed to issue a certificate: %s",
			"证书固定：此主机暂时跳过解密":   "Certificate pinned: decryption is skipped for this host for now",
			"两侧 ALPN 不一致":      "The two sides negotiated different ALPN protocols",
			"解析器内部错误，已停止记录此连接": "Internal parser error; recording of this connection stopped",
			"请求体解析失败":          "Failed to parse the request body",
			"响应解析失败":           "Failed to parse the response",
			"响应体解析失败":          "Failed to parse the response body",
			"连接在响应前关闭":         "The connection closed before a response",
			"HTTP/2 解析中止：%v":   "HTTP/2 parsing stopped: %v",
			"连接已关闭":            "The connection closed",
			"HTTP/2 解析中止：EOF":  "HTTP/2 parsing stopped: EOF",
			"根证书私钥暂时无法读取":      "The root certificate's private key cannot be read right now",
			"%w：%v":            "%w: %v",
			"生成根证书失败：%w":       "Failed to create a root certificate: %w",
			"客户端未接受证书：%s":      "The client did not accept the certificate: %s",
			"%s；%s":            "%s; %s",
		}
	})
}
