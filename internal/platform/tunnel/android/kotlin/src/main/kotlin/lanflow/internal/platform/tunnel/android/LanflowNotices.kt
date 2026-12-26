package lanflow.internal.platform.tunnel.android

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import androidx.core.app.NotificationCompat

/**
 * Lanflow's notification channels, and the notifications of events (the VPN
 * was lost, subscriptions failed to update). Nothing here asks for the
 * permission: LanflowNotificationAccess does, when the user wants it.
 */
internal object LanflowNotices {
    // As in android.go. The first was there before, under the name "VPN".
    const val STATUS = "lanflow.vpn"
    private const val CONN = "lanflow.conn"
    private const val SUBS = "lanflow.subs"

    /** The one channel of all events before, named as the app. */
    private const val OLD = "mygo"

    /** What MyGoActivity reads a tapped notification's ID from, for mygo.App.OnNotificationClick. */
    const val EXTRA_KEY = "mygo.notification"

    private const val COLOR = 0xFF2563EB.toInt()

    /**
     * Makes the channels, or names them anew in the system's language: the
     * system keeps everything else as the user left it. Before anything is
     * posted, and before the user's switches are read.
     */
    @Synchronized
    fun channels(ctx: Context): NotificationManager {
        val nm = ctx.getSystemService(NotificationManager::class.java)
        val status = NotificationChannel(
            STATUS, ctx.getString(R.string.lanflow_channel_status), NotificationManager.IMPORTANCE_LOW,
        ).apply {
            setShowBadge(false)
            setSound(null, null)
            enableLights(false)
            enableVibration(false)
        }
        fun conn(importance: Int) = NotificationChannel(CONN, ctx.getString(R.string.lanflow_channel_conn), importance)
        fun subs(importance: Int) = NotificationChannel(SUBS, ctx.getString(R.string.lanflow_channel_subs), importance)
        nm.createNotificationChannels(
            listOf(status, conn(NotificationManager.IMPORTANCE_HIGH), subs(NotificationManager.IMPORTANCE_DEFAULT)),
        )
        // What the user turned off or down in the old channel stays so in the
        // two that take its place. A channel that is there can only be lowered,
        // and keeps in mind what it was made with, for when it is turned on
        // again. The old one goes last: cut short, this is done over.
        val old = nm.getNotificationChannel(OLD) ?: return nm
        if (old.importance == NotificationManager.IMPORTANCE_NONE ||
            old.importance < NotificationManager.IMPORTANCE_DEFAULT && old.hasUserSetImportance()
        ) {
            nm.createNotificationChannels(listOf(conn(old.importance), subs(old.importance)))
        }
        nm.deleteNotificationChannel(OLD)
        return nm
    }

    /** The channels that are turned off in the system settings. */
    fun blocked(ctx: Context): List<String> {
        val nm = channels(ctx)
        return listOf(STATUS, CONN, SUBS).filter {
            nm.getNotificationChannel(it)?.importance == NotificationManager.IMPORTANCE_NONE
        }
    }

    /** Shows n in the place of the one with its key, or fails when notifications are not allowed. */
    fun post(ctx: Context, n: Notice) {
        val nm = channels(ctx)
        check(nm.areNotificationsEnabled()) { "notifications are not allowed" }
        nm.notify(
            n.key,
            0,
            NotificationCompat.Builder(ctx, n.channel)
                .setSmallIcon(R.drawable.ic_notif_vpn)
                .setColor(COLOR)
                .setContentTitle(n.title)
                .setContentText(n.body)
                .setStyle(NotificationCompat.BigTextStyle().bigText(n.body))
                .setContentIntent(open(ctx, n.key))
                .setAutoCancel(true)
                .setSilent(n.silent)
                .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
                .setPublicVersion(locked(ctx, n.channel, n.locked))
                .build(),
        )
    }

    fun remove(ctx: Context, key: String) {
        ctx.getSystemService(NotificationManager::class.java).cancel(key, 0)
    }

    /** What a locked screen shows of a notification whose user hides what is private: text alone. */
    fun locked(ctx: Context, channel: String, text: String): Notification =
        Notification.Builder(ctx, channel)
            .setSmallIcon(R.drawable.ic_notif_vpn)
            .setColor(COLOR)
            .setContentTitle(text)
            .build()

    /**
     * Opens the app with the key alone. Any app can open it so: Go takes the
     * key for one of a few places in the window, or for nothing
     * (view.ClickedNotification).
     */
    private fun open(ctx: Context, key: String): PendingIntent? {
        val intent = LanflowControls.launchAppIntent(ctx) ?: return null
        // Extras do not tell one PendingIntent from another; the identifier does.
        intent.putExtra(EXTRA_KEY, key).setIdentifier("lanflow.notice:$key")
        return PendingIntent.getActivity(
            ctx, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }
}
