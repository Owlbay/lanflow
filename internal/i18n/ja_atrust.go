package i18n

// Japanese for the aTrust 兼容 configuration: the reference template, the
// import/export and the settings sheet.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			atrustReferenceZH: atrustReferenceJA,
			"Lanflow aTrust 兼容配置。在「设置 › TUN › aTrust 兼容 › 配置… › 导入…」中载入；各项含义见「复制参考配置」。": "Lanflow の aTrust 互換構成です。「設定 › TUN › aTrust 互換 › 構成… › 読み込み…」で読み込んでください。各項目の意味は「参考構成をコピー」で確認できます。",
			"读取 %s 失败：%v":                  "%s の読み込みに失敗しました：%v",
			"%s 是符号链接，不能写入":                "%s はシンボリックリンクのため書き込めません",
			"%s 过大（%d 字节），不像是 aTrust 配置文件": "%s は大きすぎます（%d バイト）。aTrust の構成ファイルではないようです",
			"%s 不是有效的 YAML/JSON：%v":        "%s は有効な YAML/JSON ではありません：%v",
			"文件里没有可识别的 aTrust 配置。支持 Lanflow 的 YAML/JSON 格式，以及 JavaScript 覆写脚本（如 atrust-coexist.js）。": "ファイルに認識できる aTrust の構成がありません。Lanflow の YAML/JSON 形式と、JavaScript のオーバーライドスクリプト（atrust-coexist.js など）に対応しています。",
			"已从 %s 读取：内网域名 %d 个、直连域名 %d 个、公司 DNS %d 个、不进入 TUN 的网段 %d 个、仅直连的网段 %d 个。":                 "%s から読み込みました：社内ドメイン %d 件、直接接続ドメイン %d 件、社内 DNS %d 件、TUN に入れない IP 範囲 %d 件、直接接続のみの IP 範囲 %d 件。",
			"忽略了 %d 项无法识别的条目。":                          "認識できない %d 件は無視しました。",
			"第 %d 行不是有效的域名：%s":                          "%d 行目は有効なドメインではありません：%s",
			"第 %d 行不是有效的 IP 地址：%s":                      "%d 行目は有効な IP アドレスではありません：%s",
			"第 %d 行不是有效的网段：%s":                          "%d 行目は有効な IP 範囲ではありません：%s",
			"%s 已在「内网域名」中":                              "%s はすでに「社内ドメイン」にあります",
			"%s 已在「不进入 TUN 的网段」中":                       "%s はすでに「TUN に入れない IP 範囲」にあります",
			"%s 包含公司 DNS %s，排除后 DNS 劫持会失效；请改放到「仅直连的网段」": "%s は社内 DNS %s を含むため、除外すると DNS ハイジャックが効かなくなります。「直接接続のみの IP 範囲」に移してください",
			"网关 %s":             "ゲートウェイ %s",
			"已配置 %d 个域名、%d 个网段": "ドメイン %d 件、IP 範囲 %d 件を設定済み",
			"（未运行 aTrust 时也应用）": "（aTrust 未実行でも適用）",
			"配置…":               "構成…",
			"aTrust 兼容配置":       "aTrust 互換の構成",
			"内网域名":              "社内ドメイン",
			"直连域名":              "直接接続ドメイン",
			"需要直连但不能走公司 DNS 的公网域名（如钉钉、企业微信），由公网 DNS 解析": "直接接続するが社内 DNS は使わない公開ドメイン（DingTalk、WeCom など）。パブリック DNS で解決します",
			"公司 DNS": "社内 DNS",
			"公司 DNS 服务器的 IP；留空则使用检测到的 aTrust 解析器": "社内 DNS サーバーの IP。空欄は検出した aTrust のリゾルバー",
			"不进入 TUN 的网段": "TUN に入れない IP 範囲",
			"交给系统路由（aTrust）处理并直接连接；切勿放入含 DNS 服务器的网段": "システムのルート（aTrust）に任せて直接接続します。DNS サーバーを含む範囲は入れないでください",
			"仅直连的网段": "直接接続のみの IP 範囲",
			"直接连接但仍经过 TUN，发往其中 DNS 的查询照常被接管（例如含公司 DNS 的 10.0.0.0/8）": "直接接続しますが TUN は通り、範囲内の DNS への問い合わせは引き続き処理します（社内 DNS を含む 10.0.0.0/8 など）",
			"未运行 aTrust 时也应用":                   "aTrust 未実行でも適用",
			"在公司办公网不开 aTrust 时，内网域名仍需公司 DNS 解析": "社内ネットワークで aTrust を使わなくても、社内ドメインの解決には社内 DNS が必要です",
			"复制参考配置":                            "参考構成をコピー",
			"导出参考配置…":                           "参考構成を書き出し…",
			"aTrust 兼容配置已保存":                    "aTrust 互換の構成を保存しました",
			"aTrust 配置":                         "aTrust の構成",
			"导入 aTrust 配置":                      "aTrust の構成を読み込み",
			"选择 Lanflow 导出的 aTrust 配置（YAML/JSON），或 JavaScript 覆写脚本（如 atrust-coexist.js）。内容会填入表单，确认后再保存。": "Lanflow で書き出した aTrust の構成（YAML/JSON）か、JavaScript のオーバーライドスクリプト（atrust-coexist.js など）を選んでください。内容はフォームに入力されるので、確認してから保存してください。",
			"导出 aTrust 配置":   "aTrust の構成を書き出し",
			"导出 aTrust 参考配置": "aTrust の参考構成を書き出し",
		}
	})
}

const atrustReferenceJA = `# Lanflow · aTrust 互換構成（参考テンプレート）
# 使い方：「設定 › TUN › aTrust 互換 › 構成…」に 1 行ずつ入力するか、このファイルを書き換えて「読み込み…」で読み込み、確認して保存します。
# 以下の値はすべて例（corp.example.com、10.x、203.0.113.x）です。実際の社内アドレスに置き換えてください。
# Lanflow はどの会社のアドレスも内蔵していません。空の項目は効果がなく、自動検出は通常どおり動きます。
#
# 自動検出とこの構成は合算されます。aTrust の実行中、Lanflow はそのルートテーブルとリゾルバーから
# IP 範囲、ドメイン、DNS、ゲートウェイを読み取って自動で追加します。ここには検出できないもの、
# たとえば aTrust が動いていなくても社内 DNS を使うドメインを書きます。

# aTrust が動いていないときもこれらの一覧を適用します。社内ネットワークで aTrust を使わない場合でも、社内ドメインの解決には社内 DNS が必要です。
always: false

# 社内ドメインのサフィックス：直接接続し、fake-ip を割り当てず、スニッフィングせず、corp-dns で解決します。
# 本当の社内ドメインだけを入れてください。公開 DNS でも同じ結果になるドメインは direct-domains に入れます。
corp-domains:
  - corp.example.com
  - intranet.example.net

# 直接接続が必要で、社内 DNS を使ってはいけない公開ドメイン（DingTalk、WeCom などの SaaS）。
# 社外では社内 DNS に aTrust 経由でしか届かず、使うとタイムアウトしてすべて開けなくなります。公開 DNS（通常の UDP）で解決します。
direct-domains:
  - chat.example.org
  - docs.example.org

# 社内 DNS サーバー（IP）。空なら検出した aTrust リゾルバーのアドレスを使います。
corp-dns:
  - 10.1.0.53
  - 10.1.0.54

# TUN に入れない IP 範囲：tun.route-exclude-address に書き込み、システムのルート（aTrust）に任せて直接接続します。
# 向いているもの：aTrust のマッピング範囲（多くは 198.18.0.0/16。/16 だけを除外し、/15 にしない）、aTrust ゲートウェイの /32、
# aTrust 経由でしか届かない社内の範囲。
# DNS サーバーを含む範囲は絶対に入れないでください。社内 DNS が 10.1.0.53 なら 10.0.0.0/8 を除外してはいけません。
# 除外するとその DNS へのクエリがコアを迂回して DNS ハイジャックが効かず、プロキシが必要なサイトがすべて開けなくなります。そのような範囲は direct-cidrs に入れます。
# aTrust の実行中、ゲートウェイは自動で検出して除外するので入力は不要です。検出した範囲が DNS サーバーを含む場合も自動で直接接続のみになります。
exclude-cidrs:
  - 198.18.0.0/16
  - 172.16.0.0/12
  - 203.0.113.10/32

# 直接接続のみの IP 範囲：直接接続しますが TUN は通り、範囲内の DNS サーバーへのクエリは引き続きコアが処理します。
direct-cidrs:
  - 10.0.0.0/8
`
