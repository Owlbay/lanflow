package lanflow.internal.platform.tunnel.android

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.core.content.FileProvider
import androidx.core.content.pm.PackageInfoCompat
import dev.mygo.Native
import dev.mygo.PluginHost
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import java.io.ByteArrayOutputStream
import java.io.File
import java.security.MessageDigest
import kotlin.coroutines.resume

// The implementation of package android on Android: Lanflow's VpnService
// (LanflowVpnService), started and stopped for Go.

fun makeVPN(): VPN {
    LanflowBackSync.install(Native.context)
    return AndroidVPN()
}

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

    override suspend fun installAPK(path: String) {
        val ctx = Native.context
        val pm = ctx.packageManager
        val apkFile = File(path)
        withContext(Dispatchers.IO) {
            if (!apkFile.isFile || !apkFile.canRead()) {
                throw IllegalStateException("ERR_INVALID_APK")
            }
            val apkInfo = archivePackageInfo(pm, apkFile.absolutePath)
                ?: throw IllegalStateException("ERR_INVALID_APK")
            if (apkInfo.packageName != ctx.packageName) {
                throw IllegalStateException("ERR_PACKAGE_MISMATCH")
            }
            val installedInfo = installedPackageInfo(pm, ctx.packageName)
            if (PackageInfoCompat.getLongVersionCode(apkInfo) < PackageInfoCompat.getLongVersionCode(installedInfo)) {
                throw IllegalStateException("ERR_DOWNGRADE")
            }
            val installedDigests = signingDigests(installedInfo)
            val apkDigests = signingDigests(apkInfo)
            if (installedDigests.isEmpty() || apkDigests.isEmpty() || installedDigests.intersect(apkDigests).isEmpty()) {
                throw IllegalStateException("ERR_SIGNATURE_MISMATCH")
            }
        }

        withContext(Dispatchers.Main) {
            if (Build.VERSION.SDK_INT >= 26 && !pm.canRequestPackageInstalls()) {
                val permIntent = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES).apply {
                    data = Uri.parse("package:${ctx.packageName}")
                }
                if (PluginHost.activity != null) {
                    suspendCancellableCoroutine<Unit> { k ->
                        try {
                            PluginHost.startForResult(permIntent) { _, _ ->
                                if (k.isActive) k.resume(Unit)
                            }
                        } catch (_: Throwable) {
                            if (k.isActive) k.resume(Unit)
                        }
                    }
                } else {
                    permIntent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    runCatching { ctx.startActivity(permIntent) }
                }
                if (!pm.canRequestPackageInstalls()) {
                    throw IllegalStateException("ERR_PERMISSION_DENIED")
                }
            }

            val uri = FileProvider.getUriForFile(ctx, "${ctx.packageName}.mygo.files", apkFile)
            val installIntent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            (PluginHost.activity ?: ctx).startActivity(installIntent)
        }
    }

    override suspend fun notify(title: String, body: String, onClick: () -> Unit) {
        LanflowNotices.post(title, body, onClick)
    }

    private fun archivePackageInfo(pm: PackageManager, path: String): PackageInfo? {
        return when {
            Build.VERSION.SDK_INT >= 33 -> pm.getPackageArchiveInfo(
                path,
                PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES.toLong()),
            )
            Build.VERSION.SDK_INT >= 28 -> {
                @Suppress("DEPRECATION")
                pm.getPackageArchiveInfo(path, PackageManager.GET_SIGNING_CERTIFICATES)
            }
            else -> {
                @Suppress("DEPRECATION")
                pm.getPackageArchiveInfo(path, PackageManager.GET_SIGNATURES)
            }
        }
    }

    private fun installedPackageInfo(pm: PackageManager, pkg: String): PackageInfo {
        return when {
            Build.VERSION.SDK_INT >= 33 -> pm.getPackageInfo(
                pkg,
                PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES.toLong()),
            )
            Build.VERSION.SDK_INT >= 28 -> {
                @Suppress("DEPRECATION")
                pm.getPackageInfo(pkg, PackageManager.GET_SIGNING_CERTIFICATES)
            }
            else -> {
                @Suppress("DEPRECATION")
                pm.getPackageInfo(pkg, PackageManager.GET_SIGNATURES)
            }
        }
    }

    private fun signingDigests(info: PackageInfo): Set<String> {
        val sigs = if (Build.VERSION.SDK_INT >= 28) {
            val si = info.signingInfo ?: return emptySet()
            if (si.hasMultipleSigners()) si.apkContentsSigners else si.signingCertificateHistory
        } else {
            @Suppress("DEPRECATION")
            info.signatures
        }
        if (sigs.isNullOrEmpty()) return emptySet()
        val md = MessageDigest.getInstance("SHA-256")
        return sigs.map { sig ->
            md.digest(sig.toByteArray()).joinToString("") { "%02x".format(it) }
        }.toSet()
    }
}
