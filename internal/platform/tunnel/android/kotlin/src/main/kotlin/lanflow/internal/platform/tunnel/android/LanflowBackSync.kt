package lanflow.internal.platform.tunnel.android

import android.app.Activity
import android.app.Application
import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.ViewTreeObserver
import dev.mygo.HostImpl
import dev.mygo.MyGoActivity
import dev.mygo.SurfaceWindow
import java.util.WeakHashMap
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Keeps MyGo's OnBackPressedCallback in sync across MyGoActivity creation,
 * recreation (while LanflowVpnService/widgets/tiles keep the process alive),
 * stop->resume transitions (system VPN permission dialog, file pickers, home
 * screen round-trips), decorView attach/focus changes, and deferred
 * Navigation.arrange() visibility updates.
 *
 * On mygo v0.11.1, HostImpl.updateBack() checks HostImpl.front(), which
 * filters windows by View.isShown. During onCreate(), early onResume(), and
 * before Navigation.arrange()'s posted runnable runs, isShown is false, leaving
 * backCallback.isEnabled = false. With predictive back enabled on Android,
 * that causes edge back swipes to exit straight to the home screen.
 */
internal object LanflowBackSync {
    private val installed = AtomicBoolean(false)
    private val mainHandler = Handler(Looper.getMainLooper())
    private val hookedActivities = WeakHashMap<MyGoActivity, Boolean>()
    private var rootHooked = false

    fun install(context: Context) {
        if (!installed.compareAndSet(false, true)) return
        val app = context.applicationContext as? Application ?: return
        app.registerActivityLifecycleCallbacks(object : Application.ActivityLifecycleCallbacks {
            override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) {
                if (activity !is MyGoActivity) return
                // MyGoActivity.onCreate calls super.onCreate() before HostImpl.attach(this)
                // and before HostImpl.backCallback is assigned, so defer root/back sync.
                hookDecorView(activity)
                activity.window?.decorView?.post {
                    ensureRootHooked()
                    syncBack()
                }
            }

            override fun onActivityStarted(activity: Activity) {
                if (activity !is MyGoActivity) return
                hookDecorView(activity)
                ensureRootHooked()
                syncBack()
                activity.window?.decorView?.post { syncBack() }
            }

            override fun onActivityResumed(activity: Activity) {
                if (activity !is MyGoActivity) return
                hookDecorView(activity)
                ensureRootHooked()
                syncBack()
                activity.window?.decorView?.post { syncBack() }
            }

            override fun onActivityPaused(activity: Activity) {}
            override fun onActivityStopped(activity: Activity) {}
            override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) {}
            override fun onActivityDestroyed(activity: Activity) {
                if (activity is MyGoActivity) {
                    hookedActivities.remove(activity)
                }
            }
        })
        mainHandler.post {
            val a = HostImpl.activity as? MyGoActivity ?: return@post
            hookDecorView(a)
            ensureRootHooked()
            syncBack()
        }
    }

    private fun hookDecorView(activity: MyGoActivity) {
        val decor = activity.window?.decorView ?: return
        if (hookedActivities.put(activity, true) != null) return
        val focusListener = ViewTreeObserver.OnWindowFocusChangeListener {
            syncBack()
            mainHandler.post { syncBack() }
        }
        var registeredObserver: ViewTreeObserver? = null
        fun attachObserver(v: View) {
            val vto = v.viewTreeObserver
            if (vto.isAlive && registeredObserver !== vto) {
                registeredObserver?.takeIf { it.isAlive }?.removeOnWindowFocusChangeListener(focusListener)
                vto.addOnWindowFocusChangeListener(focusListener)
                registeredObserver = vto
            }
        }
        fun detachObserver(v: View) {
            registeredObserver?.takeIf { it.isAlive }?.removeOnWindowFocusChangeListener(focusListener)
            registeredObserver = null
            if (v.viewTreeObserver.isAlive) {
                v.viewTreeObserver.removeOnWindowFocusChangeListener(focusListener)
            }
        }
        if (decor.isAttachedToWindow) {
            attachObserver(decor)
        }
        decor.addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
            override fun onViewAttachedToWindow(v: View) {
                attachObserver(v)
                ensureRootHooked()
                syncBack()
                v.post { syncBack() }
            }

            override fun onViewDetachedFromWindow(v: View) {
                detachObserver(v)
            }
        })
    }

    private fun ensureRootHooked() {
        if (rootHooked || HostImpl.activity == null) return
        val root = runCatching { HostImpl.root }.getOrNull() ?: return
        rootHooked = true
        root.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
            syncBack()
            mainHandler.post { syncBack() }
        }
    }

    fun syncBack() {
        if (Looper.myLooper() != Looper.getMainLooper()) {
            mainHandler.post { syncBack() }
            return
        }
        if (HostImpl.activity == null) return
        HostImpl.updateBack()
        val cb = HostImpl.backCallback ?: return
        if (!cb.isEnabled && HostImpl.front() == null) {
            val hasBack = HostImpl.windows.values.any { w ->
                w.view.visibility == View.VISIBLE &&
                    (w as? SurfaceWindow)?.backAvailable == true
            }
            if (hasBack) {
                cb.isEnabled = true
            }
        }
    }
}

/**
 * Installs LanflowBackSync before the first MyGoActivity.onCreate() runs,
 * even when the process is started for LanflowVpnService, widgets, or tiles.
 */
class LanflowInitProvider : ContentProvider() {
    override fun onCreate(): Boolean {
        context?.let { LanflowBackSync.install(it) }
        return true
    }

    override fun query(
        uri: Uri,
        projection: Array<out String>?,
        selection: String?,
        selectionArgs: Array<out String>?,
        sortOrder: String?,
    ): Cursor? = null

    override fun getType(uri: Uri): String? = null
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = 0
    override fun update(
        uri: Uri,
        values: ContentValues?,
        selection: String?,
        selectionArgs: Array<out String>?,
    ): Int = 0
}
