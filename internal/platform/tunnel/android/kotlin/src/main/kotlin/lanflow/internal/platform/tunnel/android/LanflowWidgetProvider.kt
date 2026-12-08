package lanflow.internal.platform.tunnel.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.Context
import android.content.Intent
import android.view.View
import android.widget.RemoteViews

/**
 * 4x2 home screen widget showing VPN status, active mode/node, live speeds,
 * and quick toggle / mode-switch controls with full day/night adaptation.
 */
class LanflowWidgetProvider : AppWidgetProvider() {
    companion object {
        const val ACTION_TOGGLE = "lanflow.widget.TOGGLE"
        const val ACTION_CYCLE_MODE = "lanflow.widget.CYCLE_MODE"

        fun updateWidgets(
            context: Context,
            appWidgetManager: AppWidgetManager,
            appWidgetIds: IntArray,
            st: WidgetState,
        ) {
            val themed = LanflowControls.themedContext(context, st.appearance)
            val isForcedTheme = st.appearance == "light" || st.appearance == "dark"
            val darkForced = st.appearance == "dark"

            for (id in appWidgetIds) {
                val rv = RemoteViews(context.packageName, R.layout.widget_lanflow)
                bindCommonTheme(rv, themed, isForcedTheme, darkForced)
                bindState(context, rv, themed, st, isForcedTheme, darkForced)
                bindIntents(context, rv)
                appWidgetManager.updateAppWidget(id, rv)
            }
        }

        private fun bindCommonTheme(
            rv: RemoteViews,
            themed: Context,
            isForcedTheme: Boolean,
            darkForced: Boolean,
        ) {
            val cardBg = when {
                !isForcedTheme -> R.drawable.widget_card_bg
                darkForced -> R.drawable.widget_card_bg_dark
                else -> R.drawable.widget_card_bg_light
            }
            val pillBg = when {
                !isForcedTheme -> R.drawable.widget_pill_bg
                darkForced -> R.drawable.widget_pill_bg_dark
                else -> R.drawable.widget_pill_bg_light
            }
            rv.setInt(R.id.widget_root, "setBackgroundResource", cardBg)
            rv.setInt(R.id.widget_mode_btn, "setBackgroundResource", pillBg)
            rv.setInt(R.id.widget_down_pill, "setBackgroundResource", pillBg)
            rv.setInt(R.id.widget_up_pill, "setBackgroundResource", pillBg)

            rv.setTextColor(R.id.widget_title, themed.getColor(R.color.widget_text_primary))
            rv.setTextColor(R.id.widget_node, themed.getColor(R.color.widget_text_secondary))
            rv.setTextColor(R.id.widget_mode_text, themed.getColor(R.color.widget_accent))
            rv.setTextColor(R.id.widget_down_arrow, themed.getColor(R.color.widget_speed_down))
            rv.setTextColor(R.id.widget_up_arrow, themed.getColor(R.color.widget_speed_up))
            rv.setTextColor(R.id.widget_down_speed, themed.getColor(R.color.widget_text_primary))
            rv.setTextColor(R.id.widget_up_speed, themed.getColor(R.color.widget_text_primary))
            rv.setInt(R.id.widget_mode_icon, "setColorFilter", themed.getColor(R.color.widget_accent))
        }

        private fun bindState(
            context: Context,
            rv: RemoteViews,
            themed: Context,
            st: WidgetState,
            isForcedTheme: Boolean,
            darkForced: Boolean,
        ) {
            val title = st.title.ifEmpty { context.getString(R.string.lanflow_widget_default_title) }
            rv.setTextViewText(R.id.widget_title, title)
            rv.setTextViewText(R.id.widget_status, st.statusLabel)
            rv.setTextViewText(R.id.widget_mode_text, st.modeLabel.ifEmpty { context.getString(R.string.lanflow_widget_default_mode) })
            rv.setContentDescription(R.id.widget_toggle_btn, st.toggleLabel)

            val (dotRes, statusColorRes, btnBgRes, activeBtn) = when (st.state) {
                "running" -> Quad(R.drawable.widget_dot_running, R.color.widget_status_running, R.drawable.widget_btn_running, true)
                "starting" -> Quad(R.drawable.widget_dot_starting, R.color.widget_status_starting, R.drawable.widget_btn_starting, true)
                "error" -> Quad(R.drawable.widget_dot_error, R.color.widget_status_error, R.drawable.widget_btn_error, true)
                else -> {
                    val idleBg = when {
                        !isForcedTheme -> R.drawable.widget_btn_idle
                        darkForced -> R.drawable.widget_btn_idle_dark
                        else -> R.drawable.widget_btn_idle_light
                    }
                    Quad(R.drawable.widget_dot_stopped, R.color.widget_status_stopped, idleBg, false)
                }
            }

            rv.setInt(R.id.widget_status_dot, "setBackgroundResource", dotRes)
            rv.setTextColor(R.id.widget_status, themed.getColor(statusColorRes))
            rv.setInt(R.id.widget_toggle_btn, "setBackgroundResource", btnBgRes)
            val iconColor = themed.getColor(if (activeBtn) R.color.widget_btn_active_icon else R.color.widget_btn_idle_icon)
            rv.setInt(R.id.widget_toggle_btn, "setColorFilter", iconColor)

            if (st.state == "running") {
                rv.setTextViewText(R.id.widget_node, st.node)
                rv.setTextViewText(R.id.widget_down_speed, st.downSpeed)
                rv.setTextViewText(R.id.widget_up_speed, st.upSpeed)
                rv.setViewVisibility(R.id.widget_down_pill, View.VISIBLE)
                rv.setViewVisibility(R.id.widget_up_pill, View.VISIBLE)
            } else {
                val hint = st.idleHint.ifEmpty { context.getString(R.string.lanflow_widget_default_node) }
                rv.setTextViewText(R.id.widget_node, hint)
                rv.setTextViewText(R.id.widget_down_speed, "—")
                rv.setTextViewText(R.id.widget_up_speed, "—")
            }
        }

        private fun bindIntents(context: Context, rv: RemoteViews) {
            LanflowControls.launchAppPendingIntent(context, 200)?.let { pi ->
                rv.setOnClickPendingIntent(R.id.widget_root, pi)
            }
            val toggleIntent = Intent(context, LanflowWidgetProvider::class.java).setAction(ACTION_TOGGLE)
            val togglePi = PendingIntent.getBroadcast(
                context,
                201,
                toggleIntent,
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            rv.setOnClickPendingIntent(R.id.widget_toggle_btn, togglePi)

            val modeIntent = Intent(context, LanflowWidgetProvider::class.java).setAction(ACTION_CYCLE_MODE)
            val modePi = PendingIntent.getBroadcast(
                context,
                202,
                modeIntent,
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            rv.setOnClickPendingIntent(R.id.widget_mode_btn, modePi)
        }
    }

    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            ACTION_TOGGLE -> LanflowControls.requestAction(context, "toggle")
            ACTION_CYCLE_MODE -> LanflowControls.requestAction(context, "cycle_mode")
        }
        super.onReceive(context, intent)
    }

    override fun onUpdate(context: Context, appWidgetManager: AppWidgetManager, appWidgetIds: IntArray) {
        updateWidgets(context, appWidgetManager, appWidgetIds, LanflowControls.currentState(context))
    }

    private data class Quad(val dot: Int, val statusColor: Int, val btnBg: Int, val active: Boolean)
}
