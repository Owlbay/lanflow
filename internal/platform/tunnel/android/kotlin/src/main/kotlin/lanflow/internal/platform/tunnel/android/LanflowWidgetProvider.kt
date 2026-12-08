package lanflow.internal.platform.tunnel.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.Context
import android.content.Intent
import android.os.Bundle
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
            for (id in appWidgetIds) {
                val rv = RemoteViews(context.packageName, R.layout.widget_lanflow)
                bindCommonTheme(context, rv, st)
                bindState(context, rv, st)
                bindIntents(context, rv)
                appWidgetManager.updateAppWidget(id, rv)
            }
        }

        private fun bindCommonTheme(
            context: Context,
            rv: RemoteViews,
            st: WidgetState,
        ) {
            val appearance = st.appearance
            val cardBg = if (st.state == "running") {
                LanflowControls.selectThemedDrawable(
                    appearance,
                    R.drawable.widget_card_bg_running,
                    R.drawable.widget_card_bg_running_light,
                    R.drawable.widget_card_bg_running_dark,
                )
            } else {
                LanflowControls.selectThemedDrawable(
                    appearance,
                    R.drawable.widget_card_bg,
                    R.drawable.widget_card_bg_light,
                    R.drawable.widget_card_bg_dark,
                )
            }
            val pillBg = LanflowControls.selectThemedDrawable(
                appearance,
                R.drawable.widget_pill_bg,
                R.drawable.widget_pill_bg_light,
                R.drawable.widget_pill_bg_dark,
            )
            val modeChipBg = LanflowControls.selectThemedDrawable(
                appearance,
                R.drawable.widget_mode_chip_bg,
                R.drawable.widget_mode_chip_bg_light,
                R.drawable.widget_mode_chip_bg_dark,
            )

            rv.setInt(R.id.widget_root, "setBackgroundResource", cardBg)
            rv.setInt(R.id.widget_route_bar, "setBackgroundResource", pillBg)
            rv.setInt(R.id.widget_mode_btn, "setBackgroundResource", modeChipBg)
            rv.setInt(R.id.widget_down_pill, "setBackgroundResource", pillBg)
            rv.setInt(R.id.widget_up_pill, "setBackgroundResource", pillBg)

            LanflowControls.applyTextColor(context, rv, R.id.widget_title, R.color.widget_text_primary, appearance)
            LanflowControls.applyTextColor(context, rv, R.id.widget_node, R.color.widget_text_secondary, appearance)
            LanflowControls.applyTextColor(context, rv, R.id.widget_mode_text, R.color.widget_accent, appearance)
            LanflowControls.applyTextColor(context, rv, R.id.widget_down_arrow, R.color.widget_speed_down, appearance)
            LanflowControls.applyTextColor(context, rv, R.id.widget_up_arrow, R.color.widget_speed_up, appearance)
            LanflowControls.applyImageTint(context, rv, R.id.widget_mode_icon, R.color.widget_accent, appearance)
        }

        private fun bindState(
            context: Context,
            rv: RemoteViews,
            st: WidgetState,
        ) {
            val appearance = st.appearance
            val title = st.title.ifEmpty { context.getString(R.string.lanflow_widget_default_title) }
            rv.setTextViewText(R.id.widget_title, title)
            rv.setTextViewText(R.id.widget_status, st.statusLabel)
            rv.setTextViewText(
                R.id.widget_mode_text,
                st.modeLabel.ifEmpty { context.getString(R.string.lanflow_widget_default_mode) },
            )
            rv.setContentDescription(R.id.widget_toggle_btn, st.toggleLabel)

            val (dotRes, statusColorRes, btnBgRes, activeBtn) = when (st.state) {
                "running" -> Quad(R.drawable.widget_dot_running, R.color.widget_status_running, R.drawable.widget_btn_running, true)
                "starting" -> Quad(R.drawable.widget_dot_starting, R.color.widget_status_starting, R.drawable.widget_btn_starting, true)
                "error" -> Quad(R.drawable.widget_dot_error, R.color.widget_status_error, R.drawable.widget_btn_error, true)
                else -> {
                    val idleBg = LanflowControls.selectThemedDrawable(
                        appearance,
                        R.drawable.widget_btn_idle,
                        R.drawable.widget_btn_idle_light,
                        R.drawable.widget_btn_idle_dark,
                    )
                    Quad(R.drawable.widget_dot_stopped, R.color.widget_status_stopped, idleBg, false)
                }
            }

            rv.setImageViewResource(R.id.widget_status_dot, dotRes)
            LanflowControls.applyTextColor(context, rv, R.id.widget_status, statusColorRes, appearance)
            rv.setInt(R.id.widget_toggle_btn, "setBackgroundResource", btnBgRes)
            LanflowControls.applyImageTint(
                context,
                rv,
                R.id.widget_toggle_icon,
                if (activeBtn) R.color.widget_btn_active_icon else R.color.widget_btn_idle_icon,
                appearance,
            )

            if (st.state == "running") {
                rv.setTextViewText(R.id.widget_node, st.node)
                rv.setTextViewText(R.id.widget_down_speed, st.downSpeed)
                rv.setTextViewText(R.id.widget_up_speed, st.upSpeed)
                LanflowControls.applyTextColor(context, rv, R.id.widget_down_speed, R.color.widget_text_primary, appearance)
                LanflowControls.applyTextColor(context, rv, R.id.widget_up_speed, R.color.widget_text_primary, appearance)
            } else {
                val hint = st.idleHint.ifEmpty { context.getString(R.string.lanflow_widget_default_node) }
                rv.setTextViewText(R.id.widget_node, hint)
                rv.setTextViewText(R.id.widget_down_speed, "—")
                rv.setTextViewText(R.id.widget_up_speed, "—")
                LanflowControls.applyTextColor(context, rv, R.id.widget_down_speed, R.color.widget_text_secondary, appearance)
                LanflowControls.applyTextColor(context, rv, R.id.widget_up_speed, R.color.widget_text_secondary, appearance)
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

    override fun onAppWidgetOptionsChanged(
        context: Context,
        appWidgetManager: AppWidgetManager,
        appWidgetId: Int,
        newOptions: Bundle,
    ) {
        super.onAppWidgetOptionsChanged(context, appWidgetManager, appWidgetId, newOptions)
        updateWidgets(context, appWidgetManager, intArrayOf(appWidgetId), LanflowControls.currentState(context))
    }

    private data class Quad(val dot: Int, val statusColor: Int, val btnBg: Int, val active: Boolean)
}
