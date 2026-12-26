package lanflow.internal.platform.tunnel.android

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.Looper
import android.os.SystemClock

/**
 * Tells another app's VPN taking over from the user turning Lanflow's off.
 * Android says the same for both (VpnService.onRevoke), and says it before the
 * other VPN is up: so whether one comes up is watched for a moment after. One
 * that takes longer, or that the system does not show, goes unnoticed.
 */
internal object VpnTakeover {
    // Within the time a process without a service still runs.
    private const val WAIT_MS = 5_000L
    private const val EVERY_MS = 250L

    private val handler = Handler(Looper.getMainLooper())
    private var look: Runnable? = null

    /** Lanflow's VPN was just revoked: sends "vpn_taken" to Go once there is a VPN that was not there now. */
    @Synchronized
    fun watch(context: Context) {
        cancel()
        val cm = context.applicationContext.getSystemService(ConnectivityManager::class.java) ?: return
        val before = vpns(cm) ?: return // Lanflow's own too, which may linger, and that of a work profile
        val until = SystemClock.elapsedRealtime() + WAIT_MS
        val next = object : Runnable {
            override fun run() = look(this, cm, before, until)
        }
        look = next
        handler.postDelayed(next, EVERY_MS)
    }

    @Synchronized
    private fun look(self: Runnable, cm: ConnectivityManager, before: Set<Network>, until: Long) {
        if (look !== self) return
        if (vpns(cm).orEmpty().any { it !in before }) {
            look = null
            LanflowControls.emitSystemEvent("vpn_taken")
        } else if (SystemClock.elapsedRealtime() < until) {
            handler.postDelayed(self, EVERY_MS)
        } else {
            look = null
        }
    }

    /** Lanflow's VPN is about to come up again: a new VPN is no other app's. */
    @Synchronized
    fun cancel() {
        look?.let { handler.removeCallbacks(it) }
        look = null
    }

    private fun vpns(cm: ConnectivityManager): Set<Network>? = runCatching {
        // A callback would miss a VPN that leaves Lanflow out.
        @Suppress("DEPRECATION")
        cm.allNetworks.filter {
            cm.getNetworkCapabilities(it)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true
        }.toSet()
    }.getOrNull()
}
