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
            state: WidgetState,
        ) {
            val st = state.copy(appearance = LanflowControls.widgetAppearance(state.appearance))
            val palette = LanflowControls.ThemePalette(context, st.appearance)
            for (id in appWidgetIds) {
                val rv = RemoteViews(context.packageName, R.layout.widget_lanflow)
                bindCommonTheme(rv, st, palette)
                bindState(context, rv, st, palette)
                bindIntents(context, rv)
                appWidgetManager.updateAppWidget(id, rv)
            }
        }

        fun updateSpeeds(
            context: Context,
            appWidgetManager: AppWidgetManager,
            appWidgetIds: IntArray,
            st: WidgetState,
        ) {
            val rv = RemoteViews(context.packageName, R.layout.widget_lanflow)
            if (st.state == "running") {
                rv.setTextViewText(R.id.widget_down_speed, st.downSpeed)
                rv.setTextViewText(R.id.widget_up_speed, st.upSpeed)
            } else {
                rv.setTextViewText(R.id.widget_down_speed, "—")
                rv.setTextViewText(R.id.widget_up_speed, "—")
            }
            for (id in appWidgetIds) {
                appWidgetManager.partiallyUpdateAppWidget(id, rv)
            }
        }

        private fun bindCommonTheme(
            rv: RemoteViews,
            st: WidgetState,
            palette: LanflowControls.ThemePalette,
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

            palette.applyTextColor(rv, R.id.widget_title, R.color.widget_text_primary)
            palette.applyTextColor(rv, R.id.widget_node, R.color.widget_text_secondary)
            palette.applyTextColor(rv, R.id.widget_mode_text, R.color.widget_accent)
            palette.applyTextColor(rv, R.id.widget_down_arrow, R.color.widget_speed_down)
            palette.applyTextColor(rv, R.id.widget_up_arrow, R.color.widget_speed_up)
            palette.applyImageTint(rv, R.id.widget_mode_icon, R.color.widget_accent)
        }

        private fun bindState(
            context: Context,
            rv: RemoteViews,
            st: WidgetState,
            palette: LanflowControls.ThemePalette,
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
                "starting" -> Quad(R.drawable.widget_dot_starting, R.color.widget_status_starting, LanflowControls.selectThemedDrawable(appearance, R.drawable.widget_btn_starting, R.drawable.widget_btn_starting_light, R.drawable.widget_btn_starting_dark), true)
                "error" -> Quad(R.drawable.widget_dot_error, R.color.widget_status_error, LanflowControls.selectThemedDrawable(appearance, R.drawable.widget_btn_error, R.drawable.widget_btn_error_light, R.drawable.widget_btn_error_dark), true)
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
            palette.applyImageTint(rv, R.id.widget_status_dot, statusColorRes)
            palette.applyTextColor(rv, R.id.widget_status, statusColorRes)
            rv.setInt(R.id.widget_toggle_btn, "setBackgroundResource", btnBgRes)
            palette.applyImageTint(
                rv,
                R.id.widget_toggle_icon,
                if (activeBtn) R.color.widget_btn_active_icon else R.color.widget_btn_idle_icon,
            )

            if (st.state == "running") {
                rv.setTextViewText(R.id.widget_node, st.node)
                rv.setTextViewText(R.id.widget_down_speed, st.downSpeed)
                rv.setTextViewText(R.id.widget_up_speed, st.upSpeed)
                palette.applyTextColor(rv, R.id.widget_down_speed, R.color.widget_text_primary)
                palette.applyTextColor(rv, R.id.widget_up_speed, R.color.widget_text_primary)
            } else {
                val hint = st.idleHint.ifEmpty { context.getString(R.string.lanflow_widget_default_node) }
                rv.setTextViewText(R.id.widget_node, hint)
                rv.setTextViewText(R.id.widget_down_speed, "—")
                rv.setTextViewText(R.id.widget_up_speed, "—")
                palette.applyTextColor(rv, R.id.widget_down_speed, R.color.widget_text_secondary)
                palette.applyTextColor(rv, R.id.widget_up_speed, R.color.widget_text_secondary)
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

    override fun onEnabled(context: Context) {
        super.onEnabled(context)
        LanflowControls.fullWidgetsPresent = true
    }

    override fun onDisabled(context: Context) {
        super.onDisabled(context)
        LanflowControls.fullWidgetsPresent = false
    }

    override fun onDeleted(context: Context, appWidgetIds: IntArray) {
        super.onDeleted(context, appWidgetIds)
        LanflowControls.fullWidgetsPresent = null
    }

    override fun onUpdate(context: Context, appWidgetManager: AppWidgetManager, appWidgetIds: IntArray) {
        LanflowControls.fullWidgetsPresent = appWidgetIds.isNotEmpty()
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
