package model

import (
	"slices"
	"strings"
)

var domesticAppExact = map[string]bool{
	"com.tencent.mm":                  true, // WeChat
	"com.tencent.mobileqq":            true, // QQ
	"com.tencent.wework":              true, // WeCom
	"com.tencent.wemeet.app":          true, // Tencent Meeting
	"com.tencent.qqlive":              true, // Tencent Video
	"com.tencent.qqmusic":             true, // QQ Music
	"com.tencent.news":                true,
	"com.tencent.mtt":                 true, // QQ Browser
	"com.eg.android.AlipayGphone":     true, // Alipay
	"com.taobao.taobao":               true, // Taobao
	"com.taobao.idlefish":             true, // IdleFish
	"com.taobao.litetao":              true,
	"com.tmall.wireless":              true, // Tmall
	"com.autonavi.minimap":            true, // Amap
	"me.ele":                          true, // Ele.me
	"com.youku.phone":                 true, // Youku
	"com.cainiao.wireless":            true, // Cainiao
	"com.ss.android.ugc.aweme":        true, // Douyin (CN)
	"com.ss.android.ugc.aweme.lite":   true,
	"com.ss.android.article.news":     true, // Toutiao
	"com.ss.android.lark":             true, // Feishu
	"com.dragon.read":                 true, // Fanqie Novel
	"com.baidu.BaiduMap":              true, // Baidu Maps
	"com.baidu.searchbox":             true, // Baidu App
	"com.baidu.netdisk":               true, // Baidu Netdisk
	"com.baidu.tieba":                 true,
	"com.jingdong.app.mall":           true, // JD
	"com.sankuai.meituan":             true, // Meituan
	"com.sankuai.meituan.takeoutnew":  true,
	"com.dianping.v1":                 true, // Dianping
	"com.xunmeng.pinduoduo":           true, // Pinduoduo
	"com.sdu.didi.psnger":             true, // DiDi
	"ctrip.android.view":              true, // Ctrip
	"com.Qunar":                       true, // Qunar
	"com.MobileTicket":                true, // 12306
	"com.sf.activity":                 true, // SF Express
	"com.xingin.xhs":                  true, // Xiaohongshu
	"tv.danmaku.bili":                 true, // Bilibili
	"com.bilibili.app.in":             true,
	"com.netease.cloudmusic":          true, // NetEase Cloud Music
	"com.netease.newsreader.activity": true,
	"com.smile.gifmaker":              true, // Kuaishou
	"com.kuaishou.nebula":             true,
	"com.sina.weibo":                  true, // Weibo
	"com.zhihu.android":               true, // Zhihu
	"cn.wps.moffice_eng":              true, // WPS
	"com.douban.frodo":                true, // Douban
	"com.unionpay":                    true, // UnionPay
	"com.icbc":                        true, // ICBC
	"com.chinamworld.main":            true, // CCB
	"cmb.pb":                          true, // CMB
	"com.bankabc":                     true, // ABC
	"com.chinamobile.cmcc":            true, // China Mobile
	"com.sinovatech.unicom.ui":        true, // China Unicom
	"com.ct.client":                   true, // China Telecom
	"com.iqiyi.i":                     true,
	"com.qiyi.video":                  true, // iQIYI
	"com.hunantv.imgo.activity":       true, // Mango TV
	"com.xs.fm":                       true,
	"com.ximalaya.ting.android":       true,
	"com.gotokeep.keep":               true,
	"com.shizhuang.duapp":             true, // Dewu
	"com.achievo.vipshop":             true, // Vipshop
	"com.lingan.seeyou":               true,
	"com.quark.browser":               true, // Quark
	"com.UCMobile":                    true, // UC Browser
	"com.iflytek.inputmethod":         true,
	"com.sohu.inputmethod.sogou":      true,
	"com.netease.mail":                true,
}

var domesticAppPrefixes = []string{
	"cn.",
	"com.tencent.",
	"com.alibaba.",
	"com.taobao.",
	"com.alipay.",
	"com.baidu.",
	"com.sankuai.",
	"com.jingdong.",
	"com.xunmeng.",
	"com.netease.",
	"com.sina.",
	"com.bilibili.",
	"com.xiaomi.",
	"com.miui.",
	"com.huawei.",
	"com.hihonor.",
	"com.oppo.",
	"com.coloros.",
	"com.heytap.",
	"com.vivo.",
	"com.bbk.",
	"com.meizu.",
	"com.cmcc.",
	"com.chinamobile.",
}

var overseasAppExact = map[string]bool{
	"org.telegram.messenger":                  true, // Telegram
	"org.telegram.messenger.web":              true,
	"org.thunderdog.challegram":               true, // Telegram X
	"com.whatsapp":                            true, // WhatsApp
	"com.whatsapp.w4b":                        true,
	"com.discord":                             true, // Discord
	"com.twitter.android":                     true, // X / Twitter
	"com.instagram.android":                   true, // Instagram
	"com.instagram.barcelona":                 true, // Threads
	"com.facebook.katana":                     true, // Facebook
	"com.facebook.orca":                       true, // Messenger
	"com.reddit.frontpage":                    true, // Reddit
	"com.snapchat.android":                    true, // Snapchat
	"jp.naver.line.android":                   true, // LINE
	"com.pinterest":                           true, // Pinterest
	"com.linkedin.android":                    true, // LinkedIn
	"org.thoughtcrime.securesms":              true, // Signal
	"com.zhiliaoapp.musically":                true, // TikTok
	"com.ss.android.ugc.trill":                true, // TikTok Asia
	"com.android.chrome":                      true, // Chrome
	"com.chrome.beta":                         true,
	"org.mozilla.firefox":                     true, // Firefox
	"com.brave.browser":                       true, // Brave
	"com.microsoft.emmx":                      true, // Edge
	"com.google.android.youtube":              true, // YouTube
	"com.google.android.apps.youtube.music":   true,
	"com.google.android.gm":                   true, // Gmail
	"com.google.android.apps.maps":            true, // Google Maps
	"com.google.android.apps.docs":            true, // Google Drive/Docs
	"com.google.android.apps.photos":          true, // Google Photos
	"com.google.android.apps.translate":       true, // Google Translate
	"com.google.android.apps.bard":            true, // Gemini
	"com.google.android.googlequicksearchbox": true,
	"com.android.vending":                     true, // Google Play
	"com.openai.chatgpt":                      true, // ChatGPT
	"com.anthropic.claude":                    true, // Claude
	"ai.perplexity.app.android":               true, // Perplexity
	"com.github.android":                      true, // GitHub
	"notion.id":                               true, // Notion
	"com.Slack":                               true, // Slack
	"com.dropbox.android":                     true, // Dropbox
	"com.microsoft.teams":                     true, // Teams
	"com.microsoft.office.outlook":            true, // Outlook
	"com.spotify.music":                       true, // Spotify
	"com.netflix.mediaclient":                 true, // Netflix
	"tv.twitch.android.app":                   true, // Twitch
	"com.disney.disneyplus":                   true, // Disney+
	"com.amazon.avod.thirdpartyclient":        true, // Prime Video
	"com.soundcloud.android":                  true, // SoundCloud
}

var overseasAppPrefixes = []string{
	"org.telegram.",
	"com.google.android.apps.youtube",
	"com.google.android.apps.bard",
	"com.openai.",
	"com.anthropic.",
}

// IsDomesticAndroidApp reports whether pkg belongs to a common Chinese domestic app.
func IsDomesticAndroidApp(pkg string) bool {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" || IsOverseasAndroidApp(pkg) {
		return false
	}
	if domesticAppExact[pkg] {
		return true
	}
	lower := strings.ToLower(pkg)
	for _, p := range domesticAppPrefixes {
		if strings.HasPrefix(lower, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

// IsOverseasAndroidApp reports whether pkg belongs to a common overseas app.
func IsOverseasAndroidApp(pkg string) bool {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" {
		return false
	}
	if overseasAppExact[pkg] {
		return true
	}
	lower := strings.ToLower(pkg)
	for _, p := range overseasAppPrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

// AutoSelectAndroidApps returns recommended non-system package names from apps
// for the given per-app proxy mode (domestic apps for blocklist, overseas apps
// for allowlist). Returns nil for "all" or unknown modes.
func AutoSelectAndroidApps(apps []InstalledApp, mode string) []string {
	var match func(string) bool
	switch mode {
	case AndroidAppProxyBlocklist:
		match = IsDomesticAndroidApp
	case AndroidAppProxyAllowlist:
		match = IsOverseasAndroidApp
	default:
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, a := range apps {
		if a.System || a.Package == "" || seen[a.Package] {
			continue
		}
		if match(a.Package) {
			seen[a.Package] = true
			out = append(out, a.Package)
		}
	}
	slices.Sort(out)
	return out
}
