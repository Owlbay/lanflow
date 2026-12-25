package i18n

// Korean of the texts in en_atrust.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			atrustReferenceZH: atrustReferenceKO,
			"Lanflow aTrust 兼容配置。在「设置 › TUN › aTrust 兼容 › 配置… › 导入…」中载入；各项含义见「复制参考配置」。": "Lanflow aTrust 호환 구성입니다. “설정 › TUN › aTrust 호환 › 구성… › 가져오기…”에서 불러오세요. 각 항목의 의미는 “참고 구성 복사”를 참고하세요.",
			"读取 %s 失败：%v":                  "%s 읽기 실패: %v",
			"%s 是符号链接，不能写入":                "%s은(는) 심볼릭 링크라서 쓰지 않았습니다",
			"%s 过大（%d 字节），不像是 aTrust 配置文件": "%s이(가) 너무 큽니다(%d바이트). aTrust 구성 파일이 아닌 것 같습니다",
			"%s 不是有效的 YAML/JSON：%v":        "%s은(는) 유효한 YAML/JSON이 아닙니다: %v",
			"文件里没有可识别的 aTrust 配置。支持 Lanflow 的 YAML/JSON 格式，以及 JavaScript 覆写脚本（如 atrust-coexist.js）。": "파일에 인식할 수 있는 aTrust 구성이 없습니다. Lanflow의 YAML/JSON 형식과 JavaScript 오버라이드 스크립트(예: atrust-coexist.js)를 지원합니다.",
			"已从 %s 读取：内网域名 %d 个、直连域名 %d 个、公司 DNS %d 个、不进入 TUN 的网段 %d 个、仅直连的网段 %d 个。":                 "%s에서 읽음: 내부 도메인 %d개, 직접 연결 도메인 %d개, 회사 DNS %d개, TUN 제외 대역 %d개, 직접 연결 전용 대역 %d개.",
			"忽略了 %d 项无法识别的条目。":                          " 인식할 수 없는 항목 %d개를 건너뛰었습니다.",
			"第 %d 行不是有效的域名：%s":                          "%d번째 줄이 유효한 도메인이 아닙니다: %s",
			"第 %d 行不是有效的 IP 地址：%s":                      "%d번째 줄이 유효한 IP 주소가 아닙니다: %s",
			"第 %d 行不是有效的网段：%s":                          "%d번째 줄이 유효한 대역이 아닙니다: %s",
			"%s 已在「内网域名」中":                              "%s은(는) 이미 “내부 도메인”에 있습니다",
			"%s 已在「不进入 TUN 的网段」中":                       "%s은(는) 이미 “TUN 제외 대역”에 있습니다",
			"%s 包含公司 DNS %s，排除后 DNS 劫持会失效；请改放到「仅直连的网段」": "%s에 회사 DNS %s이(가) 있어 제외하면 DNS 하이재킹이 작동하지 않습니다. “직접 연결 전용 대역”에 넣으세요",
			"网关 %s":             "게이트웨이 %s",
			"已配置 %d 个域名、%d 个网段": "도메인 %d개, 대역 %d개 구성됨",
			"（未运行 aTrust 时也应用）": "(aTrust를 실행하지 않을 때도 적용)",
			"配置…":               "구성…",
			"aTrust 兼容配置":       "aTrust 호환 구성",
			"内网域名":              "내부 도메인",
			"直连域名":              "직접 연결 도메인",
			"需要直连但不能走公司 DNS 的公网域名（如钉钉、企业微信），由公网 DNS 解析": "직접 연결해야 하지만 회사 DNS를 쓰면 안 되는 공인 도메인(DingTalk, WeCom 등). 공용 DNS로 해석",
			"公司 DNS": "회사 DNS",
			"公司 DNS 服务器的 IP；留空则使用检测到的 aTrust 解析器": "회사 DNS 서버의 IP. 비우면 감지한 aTrust 리졸버 사용",
			"不进入 TUN 的网段": "TUN 제외 대역",
			"交给系统路由（aTrust）处理并直接连接；切勿放入含 DNS 服务器的网段": "시스템 라우팅(aTrust)에 맡겨 직접 연결합니다. DNS 서버가 포함된 대역은 넣지 마세요",
			"仅直连的网段": "직접 연결 전용 대역",
			"直接连接但仍经过 TUN，发往其中 DNS 的查询照常被接管（例如含公司 DNS 的 10.0.0.0/8）": "직접 연결하지만 TUN은 거치므로 그 안의 DNS로 가는 조회는 계속 가로챕니다(예: 회사 DNS가 있는 10.0.0.0/8)",
			"未运行 aTrust 时也应用":                   "aTrust 없이도 적용",
			"在公司办公网不开 aTrust 时，内网域名仍需公司 DNS 解析": "사내망에서 aTrust를 켜지 않아도 내부 도메인은 회사 DNS로 해석해야 합니다",
			"复制参考配置":                            "참고 구성 복사",
			"导出参考配置…":                           "참고 구성 내보내기…",
			"aTrust 兼容配置已保存":                    "aTrust 호환 구성을 저장했습니다",
			"aTrust 配置":                         "aTrust 구성",
			"导入 aTrust 配置":                      "aTrust 구성 가져오기",
			"选择 Lanflow 导出的 aTrust 配置（YAML/JSON），或 JavaScript 覆写脚本（如 atrust-coexist.js）。内容会填入表单，确认后再保存。": "Lanflow에서 내보낸 aTrust 구성(YAML/JSON) 또는 JavaScript 오버라이드 스크립트(예: atrust-coexist.js)를 선택하세요. 내용이 양식에 채워지며 확인한 뒤 저장합니다.",
			"导出 aTrust 配置":   "aTrust 구성 내보내기",
			"导出 aTrust 参考配置": "aTrust 참고 구성 내보내기",
		}
	})
}

const atrustReferenceKO = `# Lanflow · aTrust 호환 구성(참고 템플릿)
# 사용법: “설정 › TUN › aTrust 호환 › 구성…”에 한 줄에 하나씩 입력하거나,
# 이 파일을 수정해 “가져오기…”로 불러온 뒤 확인하고 저장합니다.
# 아래 값은 모두 예시(corp.example.com, 10.x, 203.0.113.x)이므로 회사의 실제 주소로 바꾸세요.
# Lanflow에는 어떤 회사의 주소도 내장되어 있지 않습니다. 비워 둔 항목은 적용되지 않으며 자동 감지는 그대로 동작합니다.
#
# 자동 감지와 이 구성은 합쳐집니다. aTrust가 실행 중이면 Lanflow가 라우팅 테이블과 리졸버에서 읽은
# 대역, 도메인, DNS, 게이트웨이가 자동으로 추가됩니다.
# 여기에는 감지할 수 없는 부분을 적습니다. 예: aTrust를 실행하지 않을 때도 회사 DNS를 써야 하는 도메인.

# aTrust를 실행하지 않을 때도 이 목록을 적용합니다. 사내망에서 aTrust를 켜지 않아도 내부 도메인은 회사 DNS로 해석해야 합니다.
always: false

# 내부 도메인 접미사: 직접 연결하고, fake-ip를 할당하지 않고, 스니핑하지 않으며, corp-dns로 해석합니다.
# 실제 내부 도메인만 넣으세요. 공용 DNS로도 같은 결과가 나오는 도메인은 direct-domains에 넣습니다.
corp-domains:
  - corp.example.com
  - intranet.example.net

# 직접 연결해야 하지만 회사 DNS를 절대 쓰면 안 되는 공인 도메인(DingTalk, WeCom 같은 SaaS).
# 사무실 밖에서는 회사 DNS가 aTrust를 통해서만 연결되어 조회가 시간 초과되고 이 도메인들이 모두 열리지 않습니다.
# 이 도메인들은 공용 DNS(일반 UDP)로 해석합니다.
direct-domains:
  - chat.example.org
  - docs.example.org

# 회사 DNS 서버(IP). 비우면 감지한 aTrust 리졸버 주소를 사용합니다.
corp-dns:
  - 10.1.0.53
  - 10.1.0.54

# TUN에 넣지 않을 대역: tun.route-exclude-address에 기록해 시스템 라우팅(aTrust)에 맡기고 직접 연결합니다.
# 넣기 좋은 것: aTrust의 매핑 대역(보통 198.18.0.0/16. /16만 제외하고 /15로 쓰지 마세요), aTrust 게이트웨이의 /32,
# aTrust를 통해서만 연결되는 내부 대역.
# DNS 서버가 하나라도 포함된 대역은 넣지 마세요. 예: 회사 DNS가 10.1.0.53이면 10.0.0.0/8을 제외하지 마세요.
# 제외하면 그쪽으로 가는 DNS 조회가 코어를 우회해 DNS 하이재킹이 작동하지 않고, 프록시가 필요한 사이트가 모두 열리지 않습니다.
# 이런 대역은 direct-cidrs에 넣으세요.
# aTrust 실행 중에는 게이트웨이를 자동으로 감지해 제외하므로 직접 적을 필요가 없습니다.
# 감지한 대역에 DNS 서버가 있으면 자동으로 직접 연결 전용으로 바꿉니다.
exclude-cidrs:
  - 198.18.0.0/16
  - 172.16.0.0/12
  - 203.0.113.10/32

# 직접 연결 전용 대역: 직접 연결하지만 TUN은 거치므로 그 안의 DNS 서버로 가는 조회는 코어가 계속 가로챕니다.
direct-cidrs:
  - 10.0.0.0/8
`
