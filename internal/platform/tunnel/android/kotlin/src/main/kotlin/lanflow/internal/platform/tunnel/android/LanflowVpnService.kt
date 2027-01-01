package lanflow.internal.platform.tunnel.android

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ApplicationInfo
import android.content.pm.ServiceInfo
import android.content.res.Configuration
import android.content.res.Resources
import android.graphics.drawable.Icon
import android.net.IpPrefix
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.PowerManager
import android.widget.RemoteViews
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import java.net.InetAddress

/**
 * Lanflow's VPN: a foreground service whose interface Mihomo serves as its
 * TUN. Go asks for it through AndroidVPN, which starts the service and
 * waits for the descriptor that onStartCommand establishes.
 *
 * The app itself is left out of the VPN (addDisallowedApplication or
 * omitted from addAllowedApplication): Mihomo runs as a program of the app,
 * under its user id, and its connections to the proxies must not loop back
 * into the VPN. A program cannot call protect() on its sockets, which only
 * this process can.
 */
class LanflowVpnService : VpnService() {
    companion object {
        const val ACTION_START = "lanflow.vpn.START"
        const val ACTION_STOP = "lanflow.vpn.STOP"
        const val ACTION_CYCLE_MODE = "lanflow.vpn.CYCLE_MODE"
        private const val ACTION_DISMISSED = "lanflow.vpn.NOTICE_DISMISSED"
        private const val NOTICE = 0x4c46

        private val lock = Any()
        private var config: Config? = null
        private var pending: CompletableDeferred<ParcelFileDescriptor>? = null
        private var instance: LanflowVpnService? = null
        private var lastStats: NotifyStats? = null

        private val _events = MutableSharedFlow<String>(extraBufferCapacity = 8)

        /** Why the VPN went down without stopAll: "stopped", "revoked", or "destroyed". */
        val events: SharedFlow<String> get() = _events

        /** Reports whether the VPN foreground service is currently active. */
        fun isRunning(): Boolean = synchronized(lock) {
            val s = instance ?: return@synchronized false
            !s.asked && !s.noticeGone
        }

        /** Stops the VPN cleanly on explicit user request (notification, widget, or tile). */
        fun stopByUser(context: Context) {
            val s = synchronized(lock) {
                pending?.cancel()
                pending = null
                config = null
                lastStats = null
                instance
            }
            if (s != null) {
                if (!s.asked) _events.tryEmit("stopped")
                s.asked = true
                Handler(Looper.getMainLooper()).post { s.finish() }
            }
            LanflowControls.onVpnStopped(context)
        }

        /** Sets the VPN the next start establishes, and the descriptor it will answer with. */
        fun request(cfg: Config): CompletableDeferred<ParcelFileDescriptor> = synchronized(lock) {
            VpnTakeover.cancel()
            pending?.cancel()
            val d = CompletableDeferred<ParcelFileDescriptor>()
            config = cfg
            pending = d
            d
        }

        /** Forgets a request that timed out or was canceled. */
        fun cancel(d: CompletableDeferred<ParcelFileDescriptor>) = synchronized(lock) {
            if (pending === d) {
                pending = null
                config = null
            }
            if (d.isCompleted && !d.isCancelled) runCatching { d.getCompleted().close() }
            d.cancel()
        }

        /** Takes the VPN down, as asked: no event follows. */
        fun stopAll() {
            val s = synchronized(lock) {
                instance?.asked = true
                pending?.cancel()
                pending = null
                config = null
                lastStats = null
                instance
            } ?: return
            Handler(Looper.getMainLooper()).post { s.finish() }
        }

        /** Updates the ongoing foreground notification while the VPN is up. */
        fun updateNotification(st: NotifyStats) = synchronized(lock) {
            lastStats = st
            // Under lock: finish and onDestroy cancel the notice under it,
            // so no update can bring it back once the service stops.
            val s = instance ?: return@synchronized
            val pm = s.getSystemService(PowerManager::class.java)
            if (pm != null && !pm.isInteractive) return@synchronized
            s.postNotice(st)
        }

        /** Posts the notice again, which the system kept back until notifications were allowed. */
        fun repostNotification() = synchronized(lock) {
            instance?.lastPostedStats = null
            lastStats?.let { updateNotification(it) }
        }

        /** Takes or drops the WakeLock of the running service, on the main thread. */
        fun setWakeLock(on: Boolean) {
            val s = synchronized(lock) { instance } ?: return
            Handler(Looper.getMainLooper()).post {
                if (!s.asked && !s.noticeGone) s.updateWakeLock(on)
            }
        }

        /** Reports whether the current VPN service instance holds an active WakeLock. */
        fun isWakeLockActive(): Boolean = synchronized(lock) {
            instance?.wakeLock?.isHeld == true
        }
    }

    /**
     * This instance is being stopped as Go asked: its end is no event. Per
     * instance, as a stopped service may end after the next one started.
     */
    @Volatile
    var asked = false

    @Volatile
    private var wakeLock: PowerManager.WakeLock? = null

    /** The foreground notice was taken down (finish, onDestroy); guarded by lock. */
    @Volatile
    var noticeGone = false

    /**
     * The user swiped the notice away, which Android 14 and later let them: it
     * stays away until the VPN starts again, and the VPN goes on without it.
     */
    @Volatile
    private var dismissed = false

    private var lastPostedStats: NotifyStats? = null
    private var lastNightMode: Int = Resources.getSystem().configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
    private var cachedLaunchPi: PendingIntent? = null
    private var cachedStopPi: PendingIntent? = null
    private var cachedCycleModePi: PendingIntent? = null

    private val screenReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            when (intent?.action) {
                Intent.ACTION_SCREEN_OFF -> LanflowControls.emitSystemEvent("screen_off")
                Intent.ACTION_SCREEN_ON -> {
                    LanflowControls.emitSystemEvent("screen_on")
                    synchronized(lock) { lastStats?.let { postNotice(it) } }
                }
                ACTION_DISMISSED -> synchronized(lock) { dismissed = true }
                // Turned off, the channel took the notice away without a word; on again, it brings none back.
                NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED ->
                    if (intent.getStringExtra(NotificationManager.EXTRA_NOTIFICATION_CHANNEL_ID) == LanflowNotices.STATUS &&
                        !intent.getBooleanExtra(NotificationManager.EXTRA_BLOCKED_STATE, true)
                    ) {
                        repostNotification()
                    }
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        LanflowNotices.channels(this)
        cachedLaunchPi = launchIntent()
        cachedStopPi = stopIntent()
        cachedCycleModePi = cycleModeIntent()
        lastNightMode = Resources.getSystem().configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_OFF)
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED)
            if (Build.VERSION.SDK_INT >= 34) addAction(ACTION_DISMISSED) // from there on the receiver is not exported
        }
        runCatching {
            if (Build.VERSION.SDK_INT >= 33) {
                registerReceiver(screenReceiver, filter, Context.RECEIVER_NOT_EXPORTED)
            } else {
                @Suppress("UnspecifiedRegisterReceiverFlag")
                registerReceiver(screenReceiver, filter)
            }
        }
        synchronized(lock) {
            lastPostedStats = null
            instance = this
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopByUser(this)
            return START_NOT_STICKY
        }
        if (intent?.action == ACTION_CYCLE_MODE) {
            LanflowControls.dispatch(this, "cycle_mode")
            return START_NOT_STICKY
        }
        // A foreground service must say so within seconds of its start.
        foreground()
        asked = false
        if (intent?.action != ACTION_START) {
            // Restarted by the system, or the always-on VPN setting: Go
            // starts the VPN with the core, not the service alone.
            finish()
            return START_NOT_STICKY
        }
        val (cfg, d) = synchronized(lock) { config to pending }
        if (cfg == null || d == null || d.isCompleted) return START_NOT_STICKY
        updateWakeLock(cfg.wakeLock)
        try {
            val pfd = establish(cfg) ?: throw IllegalStateException("VPN permission was not granted")
            if (!d.complete(pfd)) {
                pfd.close()
            } else {
                val interactive = getSystemService(PowerManager::class.java)?.isInteractive != false
                LanflowControls.emitSystemEvent(if (interactive) "screen_on" else "screen_off")
            }
        } catch (e: Throwable) {
            updateWakeLock(false)
            d.completeExceptionally(e)
            finish()
        }
        return START_NOT_STICKY
    }

    fun updateWakeLock(enable: Boolean) {
        if (enable) {
            if (wakeLock?.isHeld == true) return
            val pm = getSystemService(PowerManager::class.java) ?: return
            val wl = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "Lanflow:VpnWakeLock")
            wl.setReferenceCounted(false)
            runCatching { wl.acquire() }
            wakeLock = wl
            return
        }
        releaseWakeLock()
    }

    private fun releaseWakeLock() {
        val wl = wakeLock ?: return
        wakeLock = null
        if (wl.isHeld) runCatching { wl.release() }
    }

    private fun establish(cfg: Config): ParcelFileDescriptor? {
        val b = Builder().setSession(cfg.session).setMtu(cfg.mtu.toInt())
        val (a4, p4) = prefix(cfg.address4)
        b.addAddress(a4, p4)
        b.addRoute("0.0.0.0", 0)
        if (cfg.address6.isNotEmpty()) {
            val (a6, p6) = prefix(cfg.address6)
            b.addAddress(a6, p6)
            b.addRoute("::", 0)
        }
        for (d in cfg.dns) b.addDnsServer(d)
        if (Build.VERSION.SDK_INT >= 33) {
            for (x in cfg.exclude) {
                val (a, p) = prefix(x)
                runCatching { b.excludeRoute(IpPrefix(InetAddress.getByName(a), p)) }
            }
        }
        applyAppRouting(b, cfg)
        if (Build.VERSION.SDK_INT >= 29) b.setMetered(false)
        launchIntent()?.let { b.setConfigureIntent(it) }
        return b.establish()
    }

    /**
     * Configures per-app routing while keeping Lanflow itself outside the VPN.
     * Note: Builder.addAllowedApplication and addDisallowedApplication are
     * mutually exclusive and throw IllegalStateException if combined.
     */
    private fun applyAppRouting(b: Builder, cfg: Config) {
        val pkgs = cfg.appPackages.map { it.trim() }.filter { it.isNotEmpty() && it != packageName }.distinct()
        if (cfg.appMode == "allowlist" && pkgs.isNotEmpty()) {
            var added = 0
            for (pkg in pkgs) {
                if (runCatching { b.addAllowedApplication(pkg) }.isSuccess) added++
            }
            if (added > 0) return
        }
        b.addDisallowedApplication(packageName)
        if (cfg.appMode == "blocklist") {
            for (pkg in pkgs) {
                runCatching { b.addDisallowedApplication(pkg) }
            }
        }
        if (cfg.bypassSystemApps) {
            disallowSystemApps(b)
        }
    }

    private fun disallowSystemApps(b: Builder) {
        val apps = runCatching { packageManager.getInstalledApplications(0) }.getOrNull() ?: return
        for (ai in apps) {
            if (ai.packageName == packageName) continue
            val isSystem = (ai.flags and ApplicationInfo.FLAG_SYSTEM) != 0 &&
                (ai.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
            if (isSystem) {
                runCatching { b.addDisallowedApplication(ai.packageName) }
            }
        }
    }

    private fun prefix(s: String): Pair<String, Int> {
        val i = s.lastIndexOf('/')
        require(i > 0) { "not a prefix: $s" }
        return s.substring(0, i) to s.substring(i + 1).toInt()
    }

    private fun launchIntent(): PendingIntent? {
        val i = packageManager.getLaunchIntentForPackage(packageName) ?: return null
        return PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun stopIntent(): PendingIntent {
        val i = Intent(this, LanflowVpnService::class.java).setAction(ACTION_STOP)
        return PendingIntent.getService(this, 1, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun cycleModeIntent(): PendingIntent {
        val i = Intent(this, LanflowVpnService::class.java).setAction(ACTION_CYCLE_MODE)
        return PendingIntent.getService(this, 2, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** Broadcast to this service alone as the user swipes the notice away. */
    private fun dismissIntent(): PendingIntent {
        val i = Intent(ACTION_DISMISSED).setPackage(packageName)
        return PendingIntent.getBroadcast(this, 3, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** The notice as st says, or, before Go has said anything, that the VPN is on its way. */
    private fun buildNotification(st: NotifyStats?): Notification {
        fun String?.or(res: Int) = this?.takeIf { it.isNotEmpty() } ?: getString(res)
        val text = st?.text.orEmpty()
        val launchPi = cachedLaunchPi ?: launchIntent().also { cachedLaunchPi = it }
        val cyclePi = cachedCycleModePi ?: cycleModeIntent().also { cachedCycleModePi = it }
        val stopPi = cachedStopPi ?: stopIntent().also { cachedStopPi = it }
        val nb = Notification.Builder(this, LanflowNotices.STATUS)
            .setSmallIcon(R.drawable.ic_notif_vpn)
            .setColor(0xFF2563EB.toInt())
            .setContentTitle(st?.title.or(R.string.lanflow_widget_status_connecting))
            .setCategory(Notification.CATEGORY_SERVICE)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setPublicVersion(
                LanflowNotices.locked(this, LanflowNotices.STATUS, st?.locked.or(R.string.lanflow_widget_status_connecting)),
            )
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(launchPi)
            .addAction(Notification.Action.Builder(null as Icon?, st?.modeLabel.or(R.string.lanflow_notice_mode), cyclePi).build())
            .addAction(Notification.Action.Builder(null as Icon?, st?.stopLabel.or(R.string.lanflow_notice_stop), stopPi).build())
        if (Build.VERSION.SDK_INT >= 34) nb.setDeleteIntent(dismissIntent())
        if (text.isNotEmpty()) {
            val summary = st?.summary?.takeIf { it.isNotEmpty() } ?: text
            nb.setContentText(summary)
            val applied = runCatching {
                val (collapsed, expanded) = buildSpeedViews(st, summary, text)
                nb.setCustomContentView(collapsed)
                nb.setCustomBigContentView(expanded)
                nb.setStyle(Notification.DecoratedCustomViewStyle())
                true
            }.getOrDefault(false)
            if (!applied) {
                nb.setStyle(Notification.BigTextStyle().bigText(text))
            }
        }
        return nb.build()
    }

    private fun buildSpeedViews(st: NotifyStats?, summary: String, fallbackText: String): Pair<RemoteViews, RemoteViews> {
        val title = st?.title?.takeIf { it.isNotEmpty() } ?: getString(R.string.lanflow_widget_status_connecting)
        val lines = fallbackText.split('\n')
        val proxyLine = st?.proxyLine?.takeIf { it.isNotEmpty() } ?: lines.getOrElse(0) { fallbackText }
        val directLine = st?.directLine?.takeIf { it.isNotEmpty() } ?: lines.getOrElse(1) { "" }
        val downSpeed = st?.downSpeed?.takeIf { it.isNotEmpty() } ?: summary
        val upSpeed = st?.upSpeed.orEmpty()
        val upHist = st?.upHistory.orEmpty()
        val downHist = st?.downHistory.orEmpty()

        val collapsed = RemoteViews(packageName, R.layout.notif_vpn_collapsed)
        val expanded = RemoteViews(packageName, R.layout.notif_vpn_expanded)

        collapsed.setTextViewText(R.id.notif_collapsed_title, title)
        collapsed.setTextViewText(R.id.notif_collapsed_summary, summary)
        expanded.setTextViewText(R.id.notif_big_title, title)
        expanded.setTextViewText(R.id.notif_big_down, downSpeed)
        expanded.setTextViewText(R.id.notif_big_up, upSpeed)
        expanded.setTextViewText(R.id.notif_big_proxy, proxyLine)
        expanded.setTextViewText(R.id.notif_big_direct, directLine)

        applyNotifPalette(collapsed, expanded)

        collapsed.setImageViewBitmap(
            R.id.notif_collapsed_chart,
            LanflowNotificationChart.renderCollapsed(this, upHist, downHist),
        )
        expanded.setImageViewBitmap(
            R.id.notif_big_chart,
            LanflowNotificationChart.renderExpanded(this, upHist, downHist),
        )
        return collapsed to expanded
    }

    private fun applyNotifPalette(collapsed: RemoteViews, expanded: RemoteViews) {
        if (Build.VERSION.SDK_INT >= 31) {
            val light = LanflowControls.themedContext(this, "light")
            val dark = LanflowControls.themedContext(this, "dark")
            fun textPair(rv: RemoteViews, id: Int, colorRes: Int) {
                rv.setColorInt(id, "setTextColor", light.getColor(colorRes), dark.getColor(colorRes))
            }
            fun tintPair(rv: RemoteViews, id: Int, colorRes: Int) {
                rv.setColorInt(id, "setColorFilter", light.getColor(colorRes), dark.getColor(colorRes))
            }
            textPair(collapsed, R.id.notif_collapsed_title, R.color.widget_text_primary)
            textPair(collapsed, R.id.notif_collapsed_summary, R.color.widget_text_secondary)
            textPair(expanded, R.id.notif_big_title, R.color.widget_text_primary)
            textPair(expanded, R.id.notif_big_down, R.color.widget_speed_down)
            textPair(expanded, R.id.notif_big_up, R.color.widget_speed_up)
            textPair(expanded, R.id.notif_big_proxy, R.color.widget_text_secondary)
            textPair(expanded, R.id.notif_big_direct, R.color.widget_text_secondary)
            tintPair(expanded, R.id.notif_big_proxy_dot, R.color.widget_speed_down)
            tintPair(expanded, R.id.notif_big_direct_dot, R.color.widget_status_running)
            return
        }
        val shade = LanflowNotificationChart.shadeContext(this)
        collapsed.setTextColor(R.id.notif_collapsed_title, shade.getColor(R.color.widget_text_primary))
        collapsed.setTextColor(R.id.notif_collapsed_summary, shade.getColor(R.color.widget_text_secondary))
        expanded.setTextColor(R.id.notif_big_title, shade.getColor(R.color.widget_text_primary))
        expanded.setTextColor(R.id.notif_big_down, shade.getColor(R.color.widget_speed_down))
        expanded.setTextColor(R.id.notif_big_up, shade.getColor(R.color.widget_speed_up))
        expanded.setTextColor(R.id.notif_big_proxy, shade.getColor(R.color.widget_text_secondary))
        expanded.setTextColor(R.id.notif_big_direct, shade.getColor(R.color.widget_text_secondary))
        expanded.setInt(R.id.notif_big_proxy_dot, "setColorFilter", shade.getColor(R.color.widget_speed_down))
        expanded.setInt(R.id.notif_big_direct_dot, "setColorFilter", shade.getColor(R.color.widget_status_running))
    }

    /** Posts st, unless the notice is gone or shows it already. Under lock. */
    private fun postNotice(st: NotifyStats) {
        if (asked || noticeGone || dismissed || st == lastPostedStats) return
        getSystemService(NotificationManager::class.java)?.notify(NOTICE, buildNotification(st))
        lastPostedStats = st
    }

    private fun foreground() {
        val st = synchronized(lock) {
            noticeGone = false
            dismissed = false
            lastStats
        }
        val n = buildNotification(st)
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTICE, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTICE, n)
        }
    }

    /** Removes the notice for good; no later update shows it again. */
    private fun dropNotice() = synchronized(lock) {
        noticeGone = true
        lastPostedStats = null
        getSystemService(NotificationManager::class.java)?.cancel(NOTICE)
    }

    fun finish() {
        releaseWakeLock()
        dropNotice()
        if (Build.VERSION.SDK_INT >= 24) stopForeground(STOP_FOREGROUND_REMOVE) else @Suppress("DEPRECATION") stopForeground(true)
        stopSelf()
    }

    override fun onRevoke() {
        // The user turned the VPN off in the system's settings, or another
        // app's VPN took over.
        if (!asked) {
            _events.tryEmit("revoked")
            VpnTakeover.watch(this)
        }
        asked = true
        finish()
        LanflowControls.onVpnStopped(this)
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        val night = Resources.getSystem().configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
        if (night != lastNightMode) {
            lastNightMode = night
            repostNotification()
        }
    }

    override fun onDestroy() {
        runCatching { unregisterReceiver(screenReceiver) }
        releaseWakeLock()
        dropNotice()
        synchronized(lock) {
            if (instance === this) {
                instance = null
                lastStats = null
                lastPostedStats = null
            }
        }
        if (!asked) _events.tryEmit("destroyed")
        super.onDestroy()
    }
}
