package lanflow.internal.platform.tunnel.android

import android.app.Activity
import android.app.Application
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.content.res.Resources
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.service.quicksettings.TileService
import android.widget.RemoteViews
import dev.mygo.HostImpl
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow

/**
 * Coordinates home screen widgets, Quick Settings tiles, and VPN notification
 * actions with the Go service lifecycle, including cold-start headless execution
 * and state persistence across process restarts.
 */
internal object LanflowControls {
    private const val PREFS = "lanflow_widget_state"
    private const val KEY_STATE = "state"
    private const val KEY_STATUS_LABEL = "status_label"
    private const val KEY_MODE = "mode"
    private const val KEY_MODE_LABEL = "mode_label"
    private const val KEY_NODE = "node"
    private const val KEY_UP = "up_speed"
    private const val KEY_DOWN = "down_speed"
    private const val KEY_APPEARANCE = "appearance"
    private const val KEY_TITLE = "title"
    private const val KEY_TOGGLE_LABEL = "toggle_label"
    private const val KEY_IDLE_HINT = "idle_hint"

    /** How long after a click the app may take to come to the screen. */
    private const val OPEN_WAIT_MS = 60_000L

    private val lock = Any()
    private val mainHandler = Handler(Looper.getMainLooper())
    private val commandChannel = Channel<String>(capacity = 32)

    @Volatile
    private var cachedState: WidgetState? = null

    @Volatile
    private var lastNonSpeedSignature: String = ""

    @Volatile
    var fullWidgetsPresent: Boolean? = null

    fun emitSystemEvent(event: String) {
        commandChannel.trySend(event)
    }

    fun commands(): Flow<String> = flow {
        for (cmd in commandChannel) {
            emit(cmd)
        }
    }

    fun dispatch(context: Context, action: String) {
        runCatching { HostImpl.startHeadless(context.applicationContext) }
        commandChannel.trySend(action)
    }

    /** Whether a start would lack the user's permission; for a click that starts the VPN. */
    fun needsVpnPermission(context: Context): Boolean {
        return runCatching { !VpnPermission.ready(context) }.getOrDefault(false)
    }

    private var waiting: WindowWatch? = null

    /**
     * Marks that the user clicked to connect and the VPN has yet to be
     * allowed: "connect" goes to Go as the app comes to the screen, where the
     * system can ask. The caller opens the app; when it does not come up
     * soon, that click is over.
     */
    fun connectOnceOpen(context: Context) {
        val app = context.applicationContext as? Application ?: return
        mainHandler.post {
            waiting?.let { app.unregisterActivityLifecycleCallbacks(it) }
            val until = SystemClock.elapsedRealtime() + OPEN_WAIT_MS
            val watch = object : WindowWatch() {
                override fun onActivityResumed(a: Activity) {
                    app.unregisterActivityLifecycleCallbacks(this)
                    if (waiting === this) waiting = null
                    if (SystemClock.elapsedRealtime() < until) commandChannel.trySend("connect")
                }
            }
            waiting = watch
            app.registerActivityLifecycleCallbacks(watch)
        }
    }

    fun launchAppIntent(context: Context): Intent? {
        return context.packageManager.getLaunchIntentForPackage(context.packageName)?.apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
    }

    fun launchAppPendingIntent(context: Context, requestCode: Int = 100): PendingIntent? {
        val intent = launchAppIntent(context) ?: return null
        return PendingIntent.getActivity(
            context,
            requestCode,
            intent,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }

    /**
     * Executes a control action ("toggle", "start", "stop", "cycle_mode", "refresh_status")
     * from a widget. A start that lacks the user's permission for the VPN only
     * opens the app, which asks for it; returns true then.
     */
    fun requestAction(context: Context, action: String): Boolean {
        val appCtx = context.applicationContext
        val cur = currentState(appCtx)
        val effectiveRunning = cur.state == "running" || cur.state == "starting" || LanflowVpnService.isRunning()
        val resolved = when (action) {
            "toggle" -> if (effectiveRunning) "stop" else "start"
            else -> action
        }

        if (resolved == "stop") {
            if (LanflowVpnService.isRunning()) {
                LanflowVpnService.stopByUser(appCtx)
                return false
            }
            onVpnStopped(appCtx)
            dispatch(appCtx, "stop")
            return false
        }

        if (resolved == "start" && needsVpnPermission(appCtx)) {
            connectOnceOpen(appCtx)
            launchAppIntent(appCtx)?.let { runCatching { appCtx.startActivity(it) } }
            return true
        }

        if (resolved == "start") {
            val next = cur.copy(
                state = "starting",
                statusLabel = appCtx.getString(R.string.lanflow_widget_status_connecting),
                toggleLabel = appCtx.getString(R.string.lanflow_widget_disconnect_vpn),
            )
            saveState(appCtx, next)
            refreshExternalUi(appCtx, next, force = true)
        }

        dispatch(appCtx, resolved)
        return false
    }

    fun onVpnStopped(context: Context) {
        val appCtx = context.applicationContext
        val cur = currentState(appCtx)
        val next = cur.copy(
            state = "stopped",
            statusLabel = appCtx.getString(R.string.lanflow_widget_default_status),
            upSpeed = "0 B/s",
            downSpeed = "0 B/s",
            toggleLabel = appCtx.getString(R.string.lanflow_widget_connect_vpn),
        )
        saveState(appCtx, next)
        refreshExternalUi(appCtx, next, force = true)
    }

    fun updateState(context: Context, st: WidgetState) {
        val appCtx = context.applicationContext
        val sig = "${st.state}|${st.statusLabel}|${st.mode}|${st.modeLabel}|${st.node}|${st.appearance}|${st.title}|${st.toggleLabel}|${st.idleHint}"
        val nonSpeedChanged: Boolean
        synchronized(lock) {
            nonSpeedChanged = sig != lastNonSpeedSignature
            if (!nonSpeedChanged && st == cachedState) {
                return
            }
            lastNonSpeedSignature = sig
            cachedState = st
        }
        if (nonSpeedChanged) {
            saveState(appCtx, st)
        }
        refreshExternalUi(appCtx, st, force = nonSpeedChanged)
    }

    fun currentState(context: Context): WidgetState {
        synchronized(lock) {
            cachedState?.let { return reconcileWithService(context, it) }
        }
        val appCtx = context.applicationContext
        val sp = appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val defaultTitle = appCtx.getString(R.string.lanflow_widget_default_title)
        val defaultStatus = appCtx.getString(R.string.lanflow_widget_default_status)
        val defaultMode = appCtx.getString(R.string.lanflow_widget_default_mode)
        val defaultHint = appCtx.getString(R.string.lanflow_widget_default_node)
        val defaultToggle = appCtx.getString(R.string.lanflow_widget_connect_vpn)
        val st = WidgetState(
            state = sp.getString(KEY_STATE, "stopped") ?: "stopped",
            statusLabel = sp.getString(KEY_STATUS_LABEL, defaultStatus) ?: defaultStatus,
            mode = sp.getString(KEY_MODE, "rule") ?: "rule",
            modeLabel = sp.getString(KEY_MODE_LABEL, defaultMode) ?: defaultMode,
            node = sp.getString(KEY_NODE, defaultHint) ?: defaultHint,
            upSpeed = sp.getString(KEY_UP, "0 B/s") ?: "0 B/s",
            downSpeed = sp.getString(KEY_DOWN, "0 B/s") ?: "0 B/s",
            appearance = sp.getString(KEY_APPEARANCE, "system") ?: "system",
            title = sp.getString(KEY_TITLE, defaultTitle) ?: defaultTitle,
            toggleLabel = sp.getString(KEY_TOGGLE_LABEL, defaultToggle) ?: defaultToggle,
            idleHint = sp.getString(KEY_IDLE_HINT, defaultHint) ?: defaultHint,
        )
        synchronized(lock) { cachedState = st }
        return reconcileWithService(appCtx, st)
    }

    private fun reconcileWithService(context: Context, st: WidgetState): WidgetState {
        if (LanflowVpnService.isRunning() && st.state == "stopped") {
            return st.copy(
                state = "running",
                statusLabel = context.getString(R.string.lanflow_widget_status_connected),
            )
        }
        return st
    }

    private fun saveState(context: Context, st: WidgetState) {
        synchronized(lock) { cachedState = st }
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString(KEY_STATE, st.state)
            .putString(KEY_STATUS_LABEL, st.statusLabel)
            .putString(KEY_MODE, st.mode)
            .putString(KEY_MODE_LABEL, st.modeLabel)
            .putString(KEY_NODE, st.node)
            .putString(KEY_UP, st.upSpeed)
            .putString(KEY_DOWN, st.downSpeed)
            .putString(KEY_APPEARANCE, st.appearance)
            .putString(KEY_TITLE, st.title)
            .putString(KEY_TOGGLE_LABEL, st.toggleLabel)
            .putString(KEY_IDLE_HINT, st.idleHint)
            .apply()
    }

    fun refreshExternalUi(context: Context, st: WidgetState, force: Boolean) {
        if (!force && fullWidgetsPresent == false) {
            return
        }
        val pm = context.getSystemService(PowerManager::class.java)
        if (!force && pm != null && !pm.isInteractive) {
            return
        }
        mainHandler.post {
            val awm = AppWidgetManager.getInstance(context)
            val fullIds = awm.getAppWidgetIds(ComponentName(context, LanflowWidgetProvider::class.java))
            fullWidgetsPresent = fullIds.isNotEmpty()
            if (fullIds.isNotEmpty()) {
                if (force) {
                    LanflowWidgetProvider.updateWidgets(context, awm, fullIds, st)
                } else {
                    LanflowWidgetProvider.updateSpeeds(context, awm, fullIds, st)
                }
            }
            if (force) {
                val compactIds = awm.getAppWidgetIds(ComponentName(context, LanflowCompactWidgetProvider::class.java))
                if (compactIds.isNotEmpty()) {
                    LanflowCompactWidgetProvider.updateWidgets(context, awm, compactIds, st)
                }
                if (Build.VERSION.SDK_INT >= 24) {
                    runCatching {
                        TileService.requestListeningState(context, ComponentName(context, LanflowTileService::class.java))
                    }
                }
            }
        }
    }

    /**
     * Returns a configuration-adjusted Context when appearance is forced to "light"
     * or "dark", or the original Context when following the system ("system").
     */
    fun themedContext(context: Context, appearance: String): Context {
        val nightFlag = when (appearance) {
            "dark" -> Configuration.UI_MODE_NIGHT_YES
            "light" -> Configuration.UI_MODE_NIGHT_NO
            else -> return context
        }
        val cfg = Configuration(context.resources.configuration)
        cfg.uiMode = (cfg.uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or nightFlag
        return context.createConfigurationContext(cfg)
    }

    /**
     * The appearance a widget update draws. Following the system on Android
     * 10 and 11, whose RemoteViews cannot carry both looks for every color,
     * it is the system's of this moment, "light" or "dark": the whole
     * widget then keeps one look until the next update.
     */
    fun widgetAppearance(appearance: String): String {
        if (appearance == "light" || appearance == "dark" || Build.VERSION.SDK_INT >= 31) return appearance
        // Not the app's resources: MyGo gives them the look chosen in the app.
        val night = Resources.getSystem().configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
        return if (night == Configuration.UI_MODE_NIGHT_YES) "dark" else "light"
    }

    /** Picks a system-adaptive or forced light/dark drawable resource ID. */
    fun selectThemedDrawable(appearance: String, systemRes: Int, lightRes: Int, darkRes: Int): Int {
        return when (appearance) {
            "light" -> lightRes
            "dark" -> darkRes
            else -> systemRes
        }
    }

    /**
     * Caches light/dark/fixed themed Context instances for a single RemoteViews
     * render pass so createConfigurationContext is called at most twice per update.
     */
    class ThemePalette(context: Context, private val appearance: String) {
        private val adaptive = appearance != "light" && appearance != "dark" && Build.VERSION.SDK_INT >= 31
        private val singleCtx: Context by lazy(LazyThreadSafetyMode.NONE) { themedContext(context, appearance) }
        private val lightCtx: Context by lazy(LazyThreadSafetyMode.NONE) { themedContext(context, "light") }
        private val darkCtx: Context by lazy(LazyThreadSafetyMode.NONE) { themedContext(context, "dark") }

        fun applyTextColor(rv: RemoteViews, viewId: Int, colorRes: Int) {
            if (adaptive) {
                rv.setColorInt(viewId, "setTextColor", lightCtx.getColor(colorRes), darkCtx.getColor(colorRes))
            } else {
                rv.setTextColor(viewId, singleCtx.getColor(colorRes))
            }
        }

        fun applyImageTint(rv: RemoteViews, imageViewId: Int, colorRes: Int) {
            if (adaptive) {
                rv.setColorInt(imageViewId, "setColorFilter", lightCtx.getColor(colorRes), darkCtx.getColor(colorRes))
            } else {
                rv.setInt(imageViewId, "setColorFilter", singleCtx.getColor(colorRes))
            }
        }
    }

    /**
     * Applies a themed text color to a TextView inside RemoteViews. On API 31+ in
     * "system" mode, sets both light and dark colors so launcher theme changes
     * apply immediately without waking the app process.
     */
    fun applyTextColor(context: Context, rv: RemoteViews, viewId: Int, colorRes: Int, appearance: String) {
        ThemePalette(context, appearance).applyTextColor(rv, viewId, colorRes)
    }

    /**
     * Applies a themed color filter to an ImageView inside RemoteViews.
     * MUST only be called with an ImageView ID (never FrameLayout or LinearLayout).
     */
    fun applyImageTint(context: Context, rv: RemoteViews, imageViewId: Int, colorRes: Int, appearance: String) {
        ThemePalette(context, appearance).applyImageTint(rv, imageViewId, colorRes)
    }
}
