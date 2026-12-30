package rpc

// methodLevels is the permission level of every app.API method
// (docs/service-split.md §4). It is the source the generator
// (internal/app/remote/apigen) reads to fill Level in manifest_gen.go, and a
// test fails when an API method is missing here.
//
// Harmless actions that change no configuration (delay tests, probes,
// refreshes, DNS queries) count as reads: they only measure.
var methodLevels = map[string]Level{
	// ---- reads ----
	"Status":                 LevelRead,
	"TrafficHistory":         LevelRead,
	"Proxies":                LevelRead,
	"Subscriptions":          LevelRead, // URLs removed for agents
	"Connections":            LevelSensitive,
	"ClosedConnections":      LevelSensitive,
	"Logs":                   LevelSensitive,
	"ConnectionsSince":       LevelSensitive,
	"ClosedConnectionsSince": LevelSensitive,
	"LogsSince":              LevelSensitive,
	"AppLogsSince":           LevelRead, // redacted when written, like AppLogs
	"Rules":                  LevelRead,
	"RulesSince":             LevelRead,
	"CustomRules":            LevelRead,
	"RuleProviders":          LevelRead,
	"ExitRoutes":             LevelRead,
	"You":                    LevelRead,
	"NetInfo":                LevelRead,
	"Sites":                  LevelRead,
	"Settings":               LevelRead, // redacted for agents
	"Overrides":              LevelRead,
	"TakeNotices":            LevelUI, // clears the queue the window shows
	"ConfigDir":              LevelRead,
	"LogDir":                 LevelRead,
	"OnChange":               LevelRead, // served as subscribe
	"RetryNotice":            LevelUI,   // a button of the window's notifications

	// ---- core & switches ----
	"StartCore":          LevelWrite,
	"StopCore":           LevelWrite,
	"RestartCore":        LevelWrite,
	"CancelStart":        LevelWrite,
	"SetSystemProxy":     LevelWrite,
	"SetTUN":             LevelWrite,
	"TUNHelperInstalled": LevelRead,
	"InstallTUNHelper":   LevelDanger,
	"UninstallTUNHelper": LevelDanger,
	"SetMode":            LevelWrite,
	"ResolveRecovery":    LevelUI,

	// ---- proxies ----
	"SelectProxy":             LevelWrite,
	"UnfixProxy":              LevelWrite,
	"TestGroupDelay":          LevelRead,
	"TestProxyDelay":          LevelRead,
	"TestAllDelays":           LevelRead,
	"CancelDelayTests":        LevelRead,
	"SuggestPort":             LevelRead,
	"SetMainGroup":            LevelWrite,
	"ProxyProviders":          LevelRead,
	"UpdateProxyProvider":     LevelWrite,
	"UpdateAllProxyProviders": LevelWrite,
	"HealthCheckProvider":     LevelRead,
	"IconData":                LevelRead,

	// ---- UI state ----
	"UIState":       LevelUI,
	"SaveUIState":   LevelUI,
	"UpdateUIState": LevelUI,

	// ---- subscriptions ----
	"ImportSubscriptionURL":   LevelWrite,
	"ImportSubscriptionFile":  LevelWrite,
	"UpdateSubscription":      LevelWrite,
	"UpdateAllSubscriptions":  LevelWrite,
	"UseSubscription":         LevelWrite,
	"EditSubscription":        LevelWrite,
	"DeleteSubscription":      LevelDanger,
	"SubscriptionRaw":         LevelSensitive,
	"AggregateSpec":           LevelSensitive, // source links
	"PreviewAggregate":        LevelSensitive, // downloads the sources; the result holds the profile
	"SaveAggregate":           LevelWrite,
	"AggregateTemplates":      LevelRead,
	"SaveAggregateTemplate":   LevelWrite,
	"DeleteAggregateTemplate": LevelWrite,

	// ---- manual nodes ----
	"ManualNodes":      LevelSensitive,
	"SaveManualNode":   LevelWrite,
	"DeleteManualNode": LevelWrite,

	// ---- proxy chains: change traffic paths like the manual nodes ----
	"ProxyChains":    LevelRead, // names only, no secrets
	"SetProxyChains": LevelWrite,

	// ---- connections & logs ----
	"CloseConnection":     LevelWrite,
	"CloseAllConnections": LevelWrite,
	"ClearLogs":           LevelWrite,
	"ProcessIcon":         LevelRead,

	// ---- traffic statistics ----
	"TrafficStats":       LevelRead,
	"ExportTrafficStats": LevelRead,
	"ResetTrafficStats":  LevelDanger,

	// ---- rules ----
	"RefreshRules":           LevelRead,
	"SaveCustomRule":         LevelWrite,
	"DeleteCustomRule":       LevelWrite,
	"MoveCustomRule":         LevelWrite,
	"OptimizeCustomRules":    LevelWrite,
	"SetRuleDisabled":        LevelWrite,
	"TestRule":               LevelRead,
	"UpdateRuleProvider":     LevelWrite,
	"UpdateAllRuleProviders": LevelWrite,

	// ---- exits & network ----
	"ProbeExits":       LevelRead,
	"RefreshNetwork":   LevelRead,
	"CurrentWiFi":      LevelUI, // where the user is; a click in the window
	"TestSites":        LevelRead,
	"DNSQuery":         LevelRead,
	"FlushDNSCache":    LevelWrite,
	"FlushFakeIPCache": LevelWrite,
	"LookupIP":         LevelRead,
	"DismissProxyHint": LevelUI,
	"LeakCheck":        LevelRead,
	"RunLeakCheck":     LevelRead,
	"RunLeakCheckWith": LevelRead,

	// ---- 检测 page ----
	"Probe":             LevelRead,
	"ProbeIP":           LevelRead,
	"ProbeUnlock":       LevelRead,
	"ProbeAll":          LevelUI,
	"StopProbe":         LevelUI,
	"ProbeStability":    LevelUI,
	"ProbeReach":        LevelUI,
	"ProbeLists":        LevelUI,
	"UpdateProbeLists":  LevelUI,
	"ProbeHistory":      LevelUI,
	"ClearProbeHistory": LevelUI,

	// ---- settings ----
	"EffectiveDNS":     LevelRead,
	"EffectiveSniffer": LevelRead,
	"GeoDataInfo":      LevelRead,
	"SaveSettings":     LevelWrite, // agents use settings.patch instead
	"UpdateSettings":   LevelWrite, // agents use settings.patch instead
	"ApplyDNS":         LevelWrite, // agents use settings.patch instead
	"ApplySniffer":     LevelWrite, // agents use settings.patch instead
	"SaveOverride":     LevelWrite,
	"PreviewOverride":  LevelRead,

	// ---- override list ----
	"OverrideList":        LevelRead,
	"SaveOverrideEntry":   LevelWrite,
	"DeleteOverrideEntry": LevelWrite,
	"MoveOverrideEntry":   LevelWrite,
	"UpdateOverrideEntry": LevelWrite,
	"RuntimeConfig":       LevelSensitive, // carries node servers and passwords
	"UpdateGeoData":       LevelWrite,

	// ---- core versions ----
	"CoreReleases":    LevelRead,
	"InstalledCores":  LevelRead,
	"InstallCore":     LevelDanger,
	"UseCore":         LevelDanger,
	"RemoveCore":      LevelDanger,
	"CheckCoreUpdate": LevelRead,
	"CoreDownload":    LevelRead,
	"DownloadCore":    LevelDanger,

	// ---- settings export / import ----
	"ExportSettings": LevelDanger,
	"ImportSettings": LevelDanger,

	// ---- configuration sync ----
	"ConfigSyncStatus":      LevelRead,
	"LookForICloud":         LevelUI,
	"SetConfigSync":         LevelDanger, // writes outside the data directory
	"SetConfigSyncAuto":     LevelDanger, // changes sync mode
	"SyncConfigNow":         LevelDanger, // reads or writes outside the data directory
	"ImportConfigFile":      LevelUI,     // reads a user-chosen file and may take a passphrase
	"ResolveConfigConflict": LevelDanger,
	"ApplyConfigFile":       LevelWrite, // like the settings writes; undo restores settings, rules and overrides
	"ConfirmSyncFile":       LevelUI,    // the user's confirmation of an unverified change: never an agent's
	"SetSyncPassphrase":     LevelUI,    // the passphrase is typed in the window only, never by an agent
	"UnlockSync":            LevelUI,
	"ForgetSyncPassphrase":  LevelUI,

	// ---- data bundle ----
	"DataBundlePlan":         LevelRead,   // reads only
	"DataBundleApply":        LevelDanger, // writes the sync folder and this machine's data
	"ExportLanflowPack":      LevelUI,     // takes the export passphrase
	"ImportLanflowPackPlan":  LevelUI,     // takes the export passphrase
	"ImportLanflowPackApply": LevelDanger, // writes this machine's data

	// ---- aTrust ----
	"ATrustReference":    LevelRead,
	"ImportATrustConfig": LevelSensitive, // reads a local file
	"ExportATrustConfig": LevelWrite,

	// ---- Tailscale ----
	"TailscaleReport": LevelRead,
	// the auth key is a credential: only the user enters it, in the window
	"SetTailscaleAuthKey": LevelUI,
	"TailscaleAuthKeySet": LevelRead,
	"LogoutTailscale":     LevelDanger,

	// ---- mirror ----
	"TestMirrors": LevelRead,

	// ---- WebDAV backup ----
	"WebDAVInfo":                LevelRead,
	"SetWebDAVPassword":         LevelDanger,
	"SetWebDAVBackupPassphrase": LevelUI,
	"HasWebDAVBackupPassphrase": LevelRead,
	// Testing and listing sign in with the stored password and confirm
	// the server for automatic backups (webdavClient): to a server that
	// arrived through sync or an import they would send the password.
	"TestWebDAV":                  LevelDanger,
	"BackupNow":                   LevelDanger,
	"ListBackups":                 LevelDanger,
	"RestoreBackup":               LevelDanger,
	"RestoreBackupWithPassphrase": LevelUI,
	"DeleteBackup":                LevelDanger,

	// ---- Lanflow's own log & diagnostics ----
	"AppLogs":           LevelRead, // redacted when written
	"ClearAppLogs":      LevelWrite,
	"ExportDiagnostics": LevelWrite,

	// ---- 反馈问题 ----
	// Agents may draft a report (BuildFeedback); only the window sends it,
	// after the user has seen it.
	"FeedbackInfo":     LevelRead,
	"SetFeedbackToken": LevelUI,
	"DismissLastCrash": LevelUI,
	"BuildFeedback":    LevelRead, // redacted like the diagnostics bundle
	"SendFeedback":     LevelUI,
	"SaveFeedback":     LevelWrite,

	// ---- HTTPS 选择性解密 (docs/capture.md §10) ----
	// Agents read the state, the record summaries (sensitive: asked per
	// connection) and one record's structure (headers masked, bodies as
	// keys / types / lengths, never values); they cannot turn decryption
	// on, change the selection or touch the root: danger (MCP refused,
	// ctl confirmed every time) or window only.
	"CaptureStatus":              LevelRead,
	"CaptureFlows":               LevelSensitive,
	"CaptureFlowsSince":          LevelSensitive,
	"CaptureFlow":                LevelSensitive,
	"SetCapture":                 LevelDanger,
	"ExtendCapture":              LevelDanger,
	"SaveCaptureSettings":        LevelDanger,
	"AddCaptureDomain":           LevelDanger,
	"AddCaptureApp":              LevelDanger,
	"ClearCaptureFlows":          LevelWrite,
	"SearchCaptureBodies":        LevelUI,
	"CheckCaptureTarget":         LevelSensitive,
	"SetCaptureRecording":        LevelWrite,
	"ReplayRequest":              LevelDanger,
	"InstallCACert":              LevelDanger,
	"RegenerateCA":               LevelDanger,
	"RemoveCACert":               LevelDanger,
	"CaptureLeftoverRoots":       LevelRead,
	"RemoveCaptureLeftoverRoots": LevelDanger,
	"ExportCACert":               LevelUI,
	"ExportHAR":                  LevelUI,

	// ---- Android ----
	"InstalledApps":              LevelSensitive, // which apps the user has
	"AppIcon":                    LevelRead,
	"AndroidBatteryStatus":       LevelRead,
	"RequestBatteryUnrestricted": LevelUI,

	// ---- 消息: about the user, in the user's words ----
	"Messages":        LevelUI,
	"ReadMessages":    LevelUI,
	"IgnoreMessage":   LevelUI,
	"ClearMessages":   LevelUI,
	"RestoreMessages": LevelUI,
	"KeepMessage":     LevelUI,

	// ---- the system's permissions ----
	// Only a click in the window makes the system prompt.
	"Permissions":            LevelRead,
	"NotificationPermission": LevelRead,
	"AndroidChannelsOff":     LevelRead,
	"RecheckPermissions":     LevelUI,
	"RequestPermissions":     LevelUI,
	"RunPermissionOp":        LevelUI,
	"SwitchCore":             LevelUI,
	"CancelPermission":       LevelUI,
	"OpenPermissionSettings": LevelUI,
	"Unreadable":             LevelRead, // names, no secrets
	"NewLocalKey":            LevelUI,

	"Shutdown": LevelDanger,
}
