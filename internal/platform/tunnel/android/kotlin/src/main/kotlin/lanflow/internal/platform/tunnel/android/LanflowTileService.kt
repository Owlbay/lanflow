package lanflow.internal.platform.tunnel.android

import android.graphics.drawable.Icon
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService

/**
 * Quick Settings tile in Android's notification shade for toggling Lanflow's
 * VPN proxy and displaying the current routing mode and active node.
 */
class LanflowTileService : TileService() {
    override fun onStartListening() {
        super.onStartListening()
        syncTile()
    }

    override fun onClick() {
        super.onClick()
        val action = {
            if (LanflowControls.needsVpnPermission(this) &&
                !LanflowVpnService.isRunning() &&
                LanflowControls.currentState(this).state != "running"
            ) {
                LanflowControls.dispatch(this, "start")
                val pi = LanflowControls.launchAppPendingIntent(this, 101)
                if (Build.VERSION.SDK_INT >= 34 && pi != null) {
                    startActivityAndCollapse(pi)
                } else {
                    LanflowControls.launchAppIntent(this)?.let { intent ->
                        @Suppress("DEPRECATION")
                        startActivityAndCollapse(intent)
                    }
                }
            } else {
                LanflowControls.requestAction(this, "toggle")
                syncTile()
            }
        }
        if (isLocked) {
            unlockAndRun { action() }
        } else {
            action()
        }
    }

    private fun syncTile() {
        val tile = qsTile ?: return
        val st = LanflowControls.currentState(this)
        tile.icon = Icon.createWithResource(this, R.drawable.ic_tile_vpn)
        tile.label = st.title.ifEmpty { getString(R.string.lanflow_tile_label) }

        val active = st.state == "running" || st.state == "starting" || LanflowVpnService.isRunning()
        tile.state = if (active) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE

        if (Build.VERSION.SDK_INT >= 29) {
            tile.subtitle = when (st.state) {
                "running" -> {
                    val parts = listOfNotNull(
                        st.modeLabel.takeIf { it.isNotEmpty() },
                        st.node.takeIf { it.isNotEmpty() && st.mode != "direct" },
                    )
                    parts.joinToString(" · ").ifEmpty { st.statusLabel }
                }
                else -> st.statusLabel
            }
        }
        tile.updateTile()
    }
}
