package lanflow.internal.platform.tunnel.android

import android.app.Activity
import android.app.AppOpsManager
import android.app.Application
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Process
import android.os.UserManager
import dev.mygo.PluginHost
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlin.coroutines.resume

/**
 * Whether the user lets Lanflow set up a VPN, and asking for it. The system's
 * own question, VpnService.prepare, ends another app's VPN once the user has
 * allowed ours, so it is for the moment before a start alone: how things stand
 * is read from the app op that it goes by.
 */
internal object VpnPermission {
    /** AppOpsManager.OPSTR_ACTIVATE_VPN, which the SDK leaves out. */
    private const val ACTIVATE_VPN = "android:activate_vpn"

    /** What prepare said where the app op says otherwise, null where they agree. */
    @Volatile
    private var told: Boolean? = null

    /**
     * "allowed", "missing" or "restricted" (the administrator of the device does not let the user
     * allow VPNs; one that the administrator allowed connects all the same).
     */
    fun state(context: Context): String = when {
        LanflowVpnService.isRunning() -> "allowed"
        told ?: noted(context) -> "allowed"
        restricted(context) -> "restricted"
        else -> "missing"
    }

    /** Right before a start: whether the VPN may be set up. */
    fun ready(context: Context): Boolean = question(context) == null

    /** Asks the user where it has to, and returns the answer. */
    suspend fun ask(context: Context): Boolean {
        val intent = question(context) ?: return true
        val activity = PluginHost.activity ?: throw IllegalStateException("the app is not on the screen")
        val granted = answer(activity, intent)
        note(context, granted)
        return granted
    }

    private fun question(context: Context): Intent? =
        VpnService.prepare(context).also { note(context, it == null) }

    private suspend fun answer(activity: Activity, intent: Intent): Boolean = suspendCancellableCoroutine { k ->
        val app = activity.application
        // With the task swiped away the answer never comes: that is a no.
        val gone = object : WindowWatch() {
            override fun onActivityDestroyed(a: Activity) {
                if (!a.isFinishing || a.javaClass != activity.javaClass) return
                app.unregisterActivityLifecycleCallbacks(this)
                if (k.isActive) k.resume(false)
            }
        }
        app.registerActivityLifecycleCallbacks(gone)
        k.invokeOnCancellation { app.unregisterActivityLifecycleCallbacks(gone) }
        try {
            PluginHost.startForResult(intent) { code, _ ->
                app.unregisterActivityLifecycleCallbacks(gone)
                if (k.isActive) k.resume(code == Activity.RESULT_OK)
            }
        } catch (e: Exception) { // a device without the system's dialog
            app.unregisterActivityLifecycleCallbacks(gone)
            throw e
        }
    }

    private fun note(context: Context, allowed: Boolean) {
        told = if (noted(context) == allowed) null else allowed
    }

    private fun noted(context: Context): Boolean = runCatching {
        val ops = context.getSystemService(AppOpsManager::class.java)
        val mode = if (Build.VERSION.SDK_INT >= 29) {
            ops.unsafeCheckOpNoThrow(ACTIVATE_VPN, Process.myUid(), context.packageName)
        } else {
            @Suppress("DEPRECATION")
            ops.checkOpNoThrow(ACTIVATE_VPN, Process.myUid(), context.packageName)
        }
        mode == AppOpsManager.MODE_ALLOWED
    }.getOrDefault(false)

    private fun restricted(context: Context): Boolean =
        context.getSystemService(UserManager::class.java)?.hasUserRestriction(UserManager.DISALLOW_CONFIG_VPN) == true
}

/** Hears of the app's Activities; what of them, the subclass says. */
internal open class WindowWatch : Application.ActivityLifecycleCallbacks {
    override fun onActivityCreated(a: Activity, state: Bundle?) {}
    override fun onActivityStarted(a: Activity) {}
    override fun onActivityResumed(a: Activity) {}
    override fun onActivityPaused(a: Activity) {}
    override fun onActivityStopped(a: Activity) {}
    override fun onActivitySaveInstanceState(a: Activity, state: Bundle) {}
    override fun onActivityDestroyed(a: Activity) {}
}
