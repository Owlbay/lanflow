package lanflow.internal.platform.tunnel.android

import android.content.Context
import android.content.res.Configuration
import android.content.res.Resources
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PorterDuff
import android.graphics.Shader
import kotlin.math.max

/**
 * Renders 60-second upload/download speed trend charts for the Android VPN
 * foreground notification, matching the overview speedCard algorithm
 * (internal/view/overview/tiles.go): right-aligned 60-sample window,
 * [1, 2, 3, 2, 1] weighted smoothing, 1024 B/s noise floor, horizontal-tangent
 * cubic Bezier curves, translucent area fills, and latest-sample dots.
 *
 * Uses a reusable scratch canvas per size and returns an immutable Bitmap copy
 * so RemoteViews receives a race-free snapshot without redundant parcel copies.
 */
internal object LanflowNotificationChart {
    private const val WINDOW = 60
    private const val NOISE_FLOOR = 1024f

    private const val COLLAPSED_W = 152
    private const val COLLAPSED_H = 56
    private const val EXPANDED_W = 480
    private const val EXPANDED_H = 96

    private val weights = floatArrayOf(1f, 2f, 3f, 2f, 1f)

    private val lock = Any()
    private var collapsedScratch: Bitmap? = null
    private var expandedScratch: Bitmap? = null

    private val downRaw = LongArray(WINDOW)
    private val upRaw = LongArray(WINDOW)
    private val downSmooth = FloatArray(WINDOW)
    private val upSmooth = FloatArray(WINDOW)

    private val linePath = Path()
    private val areaPath = Path()

    private val strokePaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeCap = Paint.Cap.ROUND
        strokeJoin = Paint.Join.ROUND
    }
    private val fillPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.FILL
    }
    private val gridPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeWidth = 1f
    }
    private val dotPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.FILL
    }

    /** True when the system notification shade is currently in dark mode. */
    fun systemDark(): Boolean {
        val night = Resources.getSystem().configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
        return night == Configuration.UI_MODE_NIGHT_YES
    }

    /** Context carrying the system notification shade's night mode (ignoring app-local overrides). */
    fun shadeContext(ctx: Context): Context {
        return LanflowControls.themedContext(ctx, if (systemDark()) "dark" else "light")
    }

    fun renderCollapsed(ctx: Context, up: List<Long>, down: List<Long>): Bitmap = synchronized(lock) {
        val bmp = ensureScratch(collapsedScratch, COLLAPSED_W, COLLAPSED_H).also { collapsedScratch = it }
        drawChart(ctx, bmp, up, down, compact = true)
        bmp.copy(Bitmap.Config.ARGB_8888, false)
    }

    fun renderExpanded(ctx: Context, up: List<Long>, down: List<Long>): Bitmap = synchronized(lock) {
        val bmp = ensureScratch(expandedScratch, EXPANDED_W, EXPANDED_H).also { expandedScratch = it }
        drawChart(ctx, bmp, up, down, compact = false)
        bmp.copy(Bitmap.Config.ARGB_8888, false)
    }

    private fun ensureScratch(existing: Bitmap?, w: Int, h: Int): Bitmap {
        if (existing != null && !existing.isRecycled && existing.width == w && existing.height == h) {
            return existing
        }
        return Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
    }

    private fun fillRightAligned(src: List<Long>, dst: LongArray) {
        dst.fill(0L)
        if (src.isEmpty()) return
        val take = minOf(src.size, WINDOW)
        val srcStart = src.size - take
        val dstStart = WINDOW - take
        for (i in 0 until take) {
            val v = src[srcStart + i]
            dst[dstStart + i] = if (v > 0L) v else 0L
        }
    }

    private fun smooth(src: LongArray, dst: FloatArray): Float {
        var peak = 0f
        for (i in 0 until WINDOW) {
            var sum = 0f
            var weightSum = 0f
            for (j in weights.indices) {
                val at = i + j - 2
                if (at in 0 until WINDOW) {
                    val w = weights[j]
                    sum += w * src[at].toFloat()
                    weightSum += w
                }
            }
            val value = if (weightSum > 0f) sum / weightSum else 0f
            dst[i] = value
            if (value > peak) peak = value
        }
        return peak
    }

    private fun drawChart(
        ctx: Context,
        bmp: Bitmap,
        upHist: List<Long>,
        downHist: List<Long>,
        compact: Boolean,
    ) {
        val canvas = Canvas(bmp)
        canvas.drawColor(Color.TRANSPARENT, PorterDuff.Mode.CLEAR)

        val dark = systemDark()
        val resCtx = LanflowControls.themedContext(ctx, if (dark) "dark" else "light")
        val downColor = resCtx.getColor(R.color.widget_speed_down)
        val upColor = resCtx.getColor(R.color.widget_speed_up)
        val gridColor = if (dark) Color.argb(36, 255, 255, 255) else Color.argb(24, 15, 23, 42)

        fillRightAligned(downHist, downRaw)
        fillRightAligned(upHist, upRaw)
        val peakDown = smooth(downRaw, downSmooth)
        val peakUp = smooth(upRaw, upSmooth)
        val top = max(NOISE_FLOOR, max(peakDown, peakUp))

        val w = bmp.width.toFloat()
        val h = bmp.height.toFloat()
        val padTop = if (compact) 4f else 6f
        val padBottom = if (compact) 3f else 4f
        val padEnd = if (compact) 4f else 6f
        val usableW = w - padEnd
        val usableH = h - padTop - padBottom
        val baselineY = h - padBottom

        // Subtle baseline (and mid-line in expanded chart).
        gridPaint.color = gridColor
        gridPaint.strokeWidth = if (compact) 1f else 1.25f
        canvas.drawLine(0f, baselineY, w, baselineY, gridPaint)
        if (!compact) {
            val midY = padTop + usableH * 0.5f
            gridPaint.color = if (dark) Color.argb(20, 255, 255, 255) else Color.argb(14, 15, 23, 42)
            canvas.drawLine(0f, midY, w, midY, gridPaint)
        }

        // Draw upload first (secondary layer), then download on top (primary layer).
        val upStroke = if (compact) 2.2f else 3.0f
        val downStroke = if (compact) 2.8f else 3.8f
        drawSeries(
            canvas = canvas,
            values = upSmooth,
            top = top,
            usableW = usableW,
            usableH = usableH,
            baselineY = baselineY,
            color = upColor,
            strokeWidth = upStroke,
            topAlpha = if (compact) 44 else 52,
            dotRadius = if (compact) 3.0f else 4.2f,
            drawDot = peakUp > 0f && upRaw[WINDOW - 1] > 0L,
        )
        drawSeries(
            canvas = canvas,
            values = downSmooth,
            top = top,
            usableW = usableW,
            usableH = usableH,
            baselineY = baselineY,
            color = downColor,
            strokeWidth = downStroke,
            topAlpha = if (compact) 58 else 72,
            dotRadius = if (compact) 3.4f else 4.8f,
            drawDot = peakDown > 0f && downRaw[WINDOW - 1] > 0L,
        )
    }

    private fun drawSeries(
        canvas: Canvas,
        values: FloatArray,
        top: Float,
        usableW: Float,
        usableH: Float,
        baselineY: Float,
        color: Int,
        strokeWidth: Float,
        topAlpha: Int,
        dotRadius: Float,
        drawDot: Boolean,
    ) {
        val stepX = usableW / (WINDOW - 1).toFloat()
        linePath.reset()
        areaPath.reset()

        var x0 = 0f
        var y0 = baselineY - usableH * (values[0] / top).coerceIn(0f, 1f)
        linePath.moveTo(x0, y0)
        areaPath.moveTo(x0, baselineY)
        areaPath.lineTo(x0, y0)

        for (i in 1 until WINDOW) {
            val x = i * stepX
            val y = baselineY - usableH * (values[i] / top).coerceIn(0f, 1f)
            val mid = (x0 + x) * 0.5f
            linePath.cubicTo(mid, y0, mid, y, x, y)
            areaPath.cubicTo(mid, y0, mid, y, x, y)
            x0 = x
            y0 = y
        }
        areaPath.lineTo(x0, baselineY)
        areaPath.close()

        val r = Color.red(color)
        val g = Color.green(color)
        val b = Color.blue(color)
        fillPaint.shader = LinearGradient(
            0f,
            baselineY - usableH,
            0f,
            baselineY,
            Color.argb(topAlpha, r, g, b),
            Color.argb(0, r, g, b),
            Shader.TileMode.CLAMP,
        )
        canvas.drawPath(areaPath, fillPaint)
        fillPaint.shader = null

        strokePaint.color = color
        strokePaint.strokeWidth = strokeWidth
        canvas.drawPath(linePath, strokePaint)

        if (drawDot) {
            dotPaint.color = Color.argb(72, r, g, b)
            canvas.drawCircle(x0, y0, dotRadius * 1.9f, dotPaint)
            dotPaint.color = color
            canvas.drawCircle(x0, y0, dotRadius, dotPaint)
        }
    }
}
