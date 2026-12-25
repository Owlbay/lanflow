package i18n

// Japanese for the checksum check of downloaded cores
// (internal/app/coresums.go). Kept in its own file, apart from en.go,
// which another owner maintains.
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			"无法从 GitHub 取得内核的 SHA-256 校验值，未下载：%v": "GitHub からコアの SHA-256 チェックサムを取得できないため、ダウンロードしませんでした：%v",
			"GitHub 没有提供 %s 的 SHA-256 校验值，为安全起见不安装这个版本；请换一个版本，或点击「选择内核文件」使用自己核对过的内核。": "GitHub が %s の SHA-256 チェックサムを公開していないため、安全のためこのバージョンはインストールしません。別のバージョンを選ぶか、「コアファイルを選択」で自分で確認したコアを使用してください。",
			"GitHub 上的这个版本没有 %s":   "GitHub のこのバージョンには %s がありません",
			"无法计算下载文件的 SHA-256：%v": "ダウンロードしたファイルの SHA-256 を計算できません：%v",
			"内核文件 %s 校验失败：SHA-256 为 %s，应为 %s。文件可能在下载途中（例如经镜像）被替换，已丢弃，没有运行或安装。": "コアファイル %s の検証に失敗しました：SHA-256 は %s ですが、%s である必要があります。ダウンロード中（ミラー経由など）に差し替えられた可能性があるため、実行もインストールもせず破棄しました。",
		}
	})
}
