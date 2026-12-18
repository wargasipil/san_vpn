package com.wargasipil.sanvpn

import android.content.Context
import android.os.Handler
import android.os.Looper
import com.wargasipil.sanvpn.mobile.Callback
import com.wargasipil.sanvpn.mobile.Mobile
import org.json.JSONObject
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList

/**
 * The Go core (Mobile, from sanvpn.aar) as the app process shares it: the
 * activity's channels and the VPN service call the same static methods.
 * Core sets the one Callback and fans its events out to listeners on the
 * main thread (Flutter's event channel, the service's notification).
 */
object Core {
    fun interface Listener {
        fun onEvent(kind: String, data: String)
    }

    private val main = Handler(Looper.getMainLooper())
    private val listeners = CopyOnWriteArrayList<Listener>()
    @Volatile private var started = false

    /** The running tunnel's service, for protect(); null while down. */
    @Volatile var service: SanVpnService? = null

    fun init(context: Context) {
        if (started) return
        synchronized(this) {
            if (started) return
            Mobile.setCallback(CoreCallback)
            // Profile() also tells the core its data folder, which Status,
            // PingRelay and the settings use.
            runCatching { Mobile.profile(dataDir(context)) }
            started = true
        }
    }

    fun dataDir(context: Context): String =
        File(context.applicationContext.filesDir, "vpn").apply { mkdirs() }.absolutePath

    fun addListener(l: Listener) { listeners.add(l) }
    fun removeListener(l: Listener) { listeners.remove(l) }

    /** The profile JSON, or "" before joining. */
    fun profile(context: Context): String = Mobile.profile(dataDir(context))

    fun stateOf(statusJson: String): String =
        runCatching { JSONObject(statusJson).optString("state", "stopped") }.getOrDefault("stopped")

    internal fun dispatch(kind: String, data: String) {
        main.post { listeners.forEach { it.onEvent(kind, data) } }
    }
}

/** Go calls these on its own threads. */
object CoreCallback : Callback {
    override fun onEvent(kind: String, data: String) = Core.dispatch(kind, data)

    override fun protect(fd: Long): Boolean {
        // No tunnel (joining, a relay ping while down): nothing can loop
        // back into it, so every socket is fine as it is.
        val s = Core.service ?: return true
        return s.protect(fd.toInt())
    }
}
