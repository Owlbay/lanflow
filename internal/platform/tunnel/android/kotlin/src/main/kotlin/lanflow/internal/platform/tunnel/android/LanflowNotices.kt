package lanflow.internal.platform.tunnel.android

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import dev.mygo.Native
import dev.mygo.PluginHost
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.UUID

/**
 * Notifications of events (the core exited, a subscription failed to
 * update), posted as MyGo's host posts its own but with Lanflow's waves as
 * the small icon. Everything here runs on the main thread.
 */
internal object LanflowNotices {
    // The channel of MyGo's notifications, which these were before: what the
    // user set for it stays, and the system's settings list one channel.
    private const val CHANNEL = "mygo"
    private const val EXTRA_ID = "lanflow.notice"

    /** Android shows no more notifications of an app than this. */
    private const val MAX_CLICKS = 50

    /** What a tap runs, by the notification's id, oldest first. */
    private val clicks = LinkedHashMap<String, () -> Unit>()

    /** The permission request on screen; notifications that come meanwhile share its answer. */
    private var asking: CompletableDeferred<Boolean>? = null

    suspend fun post(title: String, body: String, onClick: () -> Unit) = withContext(Dispatchers.Main) {
        val ctx = Native.context
        if (!allowed(ctx)) throw IllegalStateException("notifications are not allowed")
        val nm = ctx.getSystemService(NotificationManager::class.java)
        if (nm.getNotificationChannel(CHANNEL) == null) {
            val name = ctx.applicationInfo.loadLabel(ctx.packageManager)
            nm.createNotificationChannel(NotificationChannel(CHANNEL, name, NotificationManager.IMPORTANCE_DEFAULT))
        }
        val id = UUID.randomUUID().toString()
        val open = LanflowControls.launchAppIntent(ctx)?.putExtra(EXTRA_ID, id)?.let {
            PendingIntent.getActivity(ctx, id.hashCode(), it, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        }
        clicks[id] = onClick
        if (clicks.size > MAX_CLICKS) clicks.remove(clicks.keys.first())
        PluginHost.onIntent = ::opened
        nm.notify(
            id,
            0,
            Notification.Builder(ctx, CHANNEL)
                .setSmallIcon(R.drawable.ic_notif_vpn)
                .setColor(0xFF2563EB.toInt()) // as the VPN's notice
                .setContentTitle(title)
                .setContentText(body)
                .setContentIntent(open)
                .setAutoCancel(true)
                .build(),
        )
    }

    /** The app was opened with intent: runs the click of the notification it came from, once. */
    private fun opened(intent: Intent) {
        val id = intent.getStringExtra(EXTRA_ID) ?: return
        intent.removeExtra(EXTRA_ID)
        clicks.remove(id)?.invoke()
    }

    private suspend fun allowed(ctx: Context): Boolean {
        if (Build.VERSION.SDK_INT < 33 ||
            ctx.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
        ) {
            return true
        }
        val answer = asking ?: CompletableDeferred<Boolean>().also { d ->
            asking = d
            // Answers false at once while no Activity shows the app.
            PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) {
                asking = null
                d.complete(it)
            }
        }
        return answer.await()
    }
}
