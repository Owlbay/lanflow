package lanflow.internal.platform.tunnel.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.widget.RemoteViews

/**
 * 2x1 compact home screen widget providing a one-tap proxy toggle and status
 * readout with day/night adaptation.
 */
class LanflowCompactWidgetProvider : AppWidgetProvider() {
    companion object {
        const val ACTION_TOGGLE = "lanflow.widget.compact.TOGGLE"

        fun updateWidgets(
            context: Context,
            appWidgetManager: AppWidgetManager,
            appWidgetIds: IntArray,
            st: WidgetState,
        ) {
            val appearance = LanflowControls.widgetAppearance(st.appearance)
            val palette = LanflowControls.ThemePalette(context, appearance)
            for (id in appWidgetIds) {
                val rv = RemoteViews(context.packageName, R.layout.widget_lanflow_compact)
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
                rv.setInt(R.id.widget_compact_root, "setBackgroundResource", cardBg)
                palette.applyTextColor(rv, R.id.widget_compact_title, R.color.widget_text_primary)

                val title = st.title.ifEmpty { context.getString(R.string.lanflow_widget_default_title) }
                rv.setTextViewText(R.id.widget_compact_title, title)
                rv.setContentDescription(R.id.widget_compact_toggle, st.toggleLabel)

                val sub = if (st.state == "running") {
                    listOfNotNull(
                        st.modeLabel.takeIf { it.isNotEmpty() },
                        st.node.takeIf { it.isNotEmpty() && st.mode != "direct" },
                    ).joinToString(" · ").ifEmpty { st.statusLabel }
                } else {
                    st.statusLabel
                }
                rv.setTextViewText(R.id.widget_compact_sub, sub)

                val (dotRes, subColorRes, btnBgRes, activeBtn) = when (st.state) {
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
                        Quad(R.drawable.widget_dot_stopped, R.color.widget_text_secondary, idleBg, false)
                    }
                }
                rv.setImageViewResource(R.id.widget_compact_dot, dotRes)
                palette.applyImageTint(rv, R.id.widget_compact_dot, subColorRes)
                palette.applyTextColor(rv, R.id.widget_compact_sub, subColorRes)
                rv.setInt(R.id.widget_compact_toggle, "setBackgroundResource", btnBgRes)
                palette.applyImageTint(
                    rv,
                    R.id.widget_compact_toggle_icon,
                    if (activeBtn) R.color.widget_btn_active_icon else R.color.widget_btn_idle_icon,
                )

                LanflowControls.launchAppPendingIntent(context, 300)?.let { pi ->
                    rv.setOnClickPendingIntent(R.id.widget_compact_root, pi)
                }
                val toggleIntent = Intent(context, LanflowCompactWidgetProvider::class.java).setAction(ACTION_TOGGLE)
                val togglePi = PendingIntent.getBroadcast(
                    context,
                    301,
                    toggleIntent,
                    PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
                )
                rv.setOnClickPendingIntent(R.id.widget_compact_toggle, togglePi)

                appWidgetManager.updateAppWidget(id, rv)
            }
        }
    }

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == ACTION_TOGGLE) {
            LanflowControls.requestAction(context, "toggle")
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

    private data class Quad(val dot: Int, val subColor: Int, val btnBg: Int, val active: Boolean)
}
