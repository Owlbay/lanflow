package lanflow.internal.platform.tunnel.android

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import dev.mygo.Native
import dev.mygo.PluginHost
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import java.io.ByteArrayOutputStream
import kotlin.coroutines.resume

// The implementation of package android on Android: Lanflow's VpnService
// (LanflowVpnService), started and stopped for Go.

fun makeVPN(): VPN = AndroidVPN()

private class AndroidVPN : VPN {
    override suspend fun prepare(): Boolean = withContext(Dispatchers.Main) {
        val intent = android.net.VpnService.prepare(Native.context)
        val granted = if (intent == null) {
            true
        } else {
            suspendCancellableCoroutine { k ->
                PluginHost.startForResult(intent) { code, _ -> if (k.isActive) k.resume(code == Activity.RESULT_OK) }
            }
        }
        if (granted && Build.VERSION.SDK_INT >= 33) {
            // The foreground notice; the VPN runs without it, so the start
            // does not wait for the answer (the core's start has a deadline).
            PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) {}
        }
        granted
    }

    override suspend fun start(cfg: Config): Long {
        val pending = LanflowVpnService.request(cfg)
        val ctx = Native.context
        val intent = Intent(ctx, LanflowVpnService::class.java).setAction(LanflowVpnService.ACTION_START)
        withContext(Dispatchers.Main) {
            if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(intent) else ctx.startService(intent)
        }
        val pfd = try {
            withTimeout(15_000) { pending.await() }
        } catch (e: Throwable) {
            LanflowVpnService.cancel(pending)
            throw e
        }
        return pfd.detachFd().toLong()
    }

    override fun stop() {
        LanflowVpnService.stopAll()
    }

    override fun events(): Flow<String> = LanflowVpnService.events

    override fun nativeLibraryDir(): String = Native.context.applicationInfo.nativeLibraryDir

    override fun apkPath(): String = Native.context.applicationInfo.sourceDir

    override fun updateNotification(st: NotifyStats) {
        LanflowVpnService.updateNotification(st)
    }

    override fun setWakeLock(on: Boolean) {
        LanflowVpnService.setWakeLock(on)
    }

    override suspend fun installedApps(): List<AppInfo> = withContext(Dispatchers.IO) {
        val ctx = Native.context
        val pm = ctx.packageManager
        val self = ctx.packageName
        pm.getInstalledApplications(PackageManager.GET_META_DATA)
            .asSequence()
            .filter { it.packageName != self }
            .filter { ai ->
                pm.checkPermission(Manifest.permission.INTERNET, ai.packageName) == PackageManager.PERMISSION_GRANTED ||
                    pm.getLaunchIntentForPackage(ai.packageName) != null
            }
            .map { ai ->
                val isSystem = (ai.flags and ApplicationInfo.FLAG_SYSTEM) != 0 &&
                    (ai.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
                val label = runCatching { ai.loadLabel(pm).toString() }.getOrDefault("").ifBlank { ai.packageName }
                AppInfo(
                    `package` = ai.packageName,
                    label = label,
                    system = isSystem,
                )
            }
            .sortedWith(compareBy<AppInfo> { it.system }.thenBy { it.label.lowercase() })
            .toList()
    }

    override suspend fun appIcon(pkg: String): ByteArray = withContext(Dispatchers.IO) {
        if (pkg.isBlank()) return@withContext ByteArray(0)
        runCatching {
            val pm = Native.context.packageManager
            val drawable = pm.getApplicationIcon(pkg).mutate()
            val size = 96
            val bmp = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
            try {
                val canvas = Canvas(bmp)
                drawable.setBounds(0, 0, size, size)
                drawable.draw(canvas)
                val out = ByteArrayOutputStream()
                bmp.compress(Bitmap.CompressFormat.PNG, 100, out)
                out.toByteArray()
            } finally {
                bmp.recycle()
            }
        }.getOrDefault(ByteArray(0))
    }

    override suspend fun batteryInfo(): BatteryInfo = withContext(Dispatchers.Default) {
        val ctx = Native.context
        val pm = ctx.getSystemService(PowerManager::class.java)
        val ignoring = if (Build.VERSION.SDK_INT >= 23 && pm != null) {
            pm.isIgnoringBatteryOptimizations(ctx.packageName)
        } else {
            true
        }
        BatteryInfo(
            ignoringOptimizations = ignoring,
            powerSaveMode = pm?.isPowerSaveMode == true,
            screenOn = pm?.isInteractive != false,
            wakeLockActive = LanflowVpnService.isWakeLockActive(),
        )
    }

    @SuppressLint("BatteryLife")
    override suspend fun requestIgnoreBatteryOptimizations() = withContext(Dispatchers.Main) {
        val ctx = Native.context
        val direct = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
            data = Uri.parse("package:${ctx.packageName}")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        val ok = runCatching {
            ctx.startActivity(direct)
            true
        }.getOrDefault(false)
        if (!ok) {
            val fallback = Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            ctx.startActivity(fallback)
        }
    }

    override fun commands(): Flow<String> = LanflowControls.commands()

    override fun updateWidgetState(st: WidgetState) {
        LanflowControls.updateState(Native.context, st)
    }
}
