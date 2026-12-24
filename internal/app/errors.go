package app

import "lanflow/internal/i18n"

// ErrHelperRequired is returned by SetTUN when the privileged helper is not
// installed; the UI then offers InstallTUNHelper. Its text follows the
// language of the moment (i18n.Error).
var ErrHelperRequired = i18n.Error("TUN 模式需要先安装权限组件")

// ErrTUNChanging is returned by SetTUN while another SetTUN is under way
// (Status.TUNChanging). The UI shows the switch on its way already and says
// nothing of it.
var ErrTUNChanging = i18n.Error("TUN 模式正在切换，请稍后再试")

// ErrDelayTestsCancelled is returned by TestAllDelays when CancelDelayTests
// ended it: the nodes without a result kept the delay they had, so what
// Proxies() holds is not its outcome.
var ErrDelayTestsCancelled = i18n.Error("测速已停止")
