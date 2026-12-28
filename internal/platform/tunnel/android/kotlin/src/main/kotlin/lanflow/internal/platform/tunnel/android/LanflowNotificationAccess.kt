package lanflow.internal.platform.tunnel.android

import android.Manifest
import android.app.Activity
import android.app.Application
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import dev.mygo.Native
import dev.mygo.PluginHost
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

fun makeNotifications(): Notifications = AndroidNotifications()

/** Whether Lanflow may show notifications: looking and asking, not posting. */
private class AndroidNotifications : Notifications {
    private val prefs get() = Native.context.getSharedPreferences("lanflow.permissions", Context.MODE_PRIVATE)

    /** Whether they were allowed when last looked at. */
    private var allowed = false

    override suspend fun access(): NotificationAccess = withContext(Dispatchers.Main) {
        val ctx = Native.context
        val asks = Build.VERSION.SDK_INT >= 33
        val granted = !asks ||
            ctx.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
        val enabled = ctx.getSystemService(NotificationManager::class.java).areNotificationsEnabled()
        val was = allowed
        allowed = granted && enabled
        if (allowed && !was) LanflowVpnService.repostNotification()
        NotificationAccess(
            asks = asks,
            granted = granted,
            enabled = enabled,
            rationale = rationale(),
            refused = prefs.getBoolean(REFUSED, false),
        )
    }

    /** As the Activity says, or said last: Android tells nobody else, and the VPN's process outlives it. */
    private fun rationale(): Boolean {
        val said = prefs.getBoolean(RATIONALE, false)
        val a = PluginHost.activity
        if (Build.VERSION.SDK_INT < 33 || a == null) return said
        val says = a.shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS)
        if (says != said) prefs.edit().putBoolean(RATIONALE, says).apply()
        return says
    }

    /** The last prompt, which outlives the call that waits for it: Android takes no second request beside it. */
    private var prompt: NotificationPrompt? = null

    override suspend fun request(): Boolean {
        if (Build.VERSION.SDK_INT < 33) return true
        return withContext(Dispatchers.Main) {
            // It would say no at once, as the user does.
            val a = PluginHost.activity ?: throw IllegalStateException("the app is not on the screen")
            val p = prompt?.takeIf { it.answered.isActive } ?: NotificationPrompt(a).also {
                prompt = it
                it.show()
            }
            p.answered.await()
        }
    }

    override suspend fun setRefused(on: Boolean) {
        prefs.edit().putBoolean(REFUSED, on).apply()
    }

    override suspend fun openSettings() = withContext(Dispatchers.Main) {
        val ctx = Native.context
        val page = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
            .putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        (PluginHost.activity ?: ctx).startActivity(page)
    }

    override suspend fun blocked(): List<String> = withContext(Dispatchers.Default) {
        LanflowNotices.blocked(Native.context)
    }

    private companion object {
        const val RATIONALE = "notifications.rationale"
        const val REFUSED = "notifications.refused"
    }
}

/**
 * A prompt that asker shows. MyGo tells of its answer alone, which never comes
 * when the user swipes the task away under it. On the UI thread.
 */
private class NotificationPrompt(private var asker: Activity?) : Application.ActivityLifecycleCallbacks {
    /** False when the prompt went without an answer. */
    val answered = CompletableDeferred<Boolean>()

    private val app = Native.context.applicationContext as Application
    private val kind = asker?.javaClass

    fun show() {
        app.registerActivityLifecycleCallbacks(this)
        PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) { end(true) }
    }

    private fun end(said: Boolean) {
        if (!answered.complete(said)) return
        asker = null
        app.unregisterActivityLifecycleCallbacks(this)
    }

    override fun onActivityDestroyed(activity: Activity) {
        if (activity !== asker) return
        asker = null // the one Android makes from its saved state gets the answer
        if (activity.isFinishing) end(false)
    }

    override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) {
        if (asker != null || activity.javaClass != kind) return
        if (savedInstanceState == null) end(false) else asker = activity
    }

    override fun onActivityStarted(activity: Activity) {}
    override fun onActivityResumed(activity: Activity) {}
    override fun onActivityPaused(activity: Activity) {}
    override fun onActivityStopped(activity: Activity) {}
    override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) {}
}
