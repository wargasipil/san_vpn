package com.wargasipil.sanvpn

import android.content.Intent
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import com.wargasipil.sanvpn.mobile.Mobile
import java.util.concurrent.Executors

/**
 * The tunnel. Started by the app (Connect), or by Android itself with no UI
 * for Always-on VPN and at boot (action "android.net.VpnService"): either
 * way it builds the tunnel from the saved profile and hands its fd to Go.
 *
 * Split tunnel: the only route is the network's range (10.77.0.0/24); the
 * rest of the phone's traffic never enters the tunnel. Every socket the
 * core opens is protect()ed (CoreCallback), so the relay connection stays
 * outside it.
 */
class SanVpnService : VpnService() {
    companion object {
        const val ACTION_START = "com.wargasipil.sanvpn.START"
        const val ACTION_STOP = "com.wargasipil.sanvpn.STOP"
        const val ACTION_RESTART = "com.wargasipil.sanvpn.RESTART"
        private const val TAG = "SanVpnService"
    }

    // Go calls block (Down waits for the node); keep them off the main thread.
    private val worker = Executors.newSingleThreadExecutor()
    private var ip = ""
    private var state = "stopped"
    private var net: NetworkWatch? = null
    private val listener = Core.Listener { kind, data ->
        if (kind == "state") {
            state = Core.stateOf(data)
            if (Core.service === this) VpnNotification.update(this, VpnNotification.build(this, state, ip))
        }
    }

    override fun onCreate() {
        super.onCreate()
        Core.init(this)
        Core.addListener(listener)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> { stop(); return START_NOT_STICKY }
            ACTION_RESTART -> worker.execute { Mobile.down(); bringUp() }
            // ACTION_START, Always-on's "android.net.VpnService", or a
            // restart by the system (null intent): up from the profile.
            else -> worker.execute { bringUp() }
        }
        VpnNotification.startForeground(this, VpnNotification.build(this, "connecting", ip))
        return START_STICKY
    }

    private fun bringUp() {
        try {
            val profile = Core.profile(this)
            if (profile.isEmpty()) {
                Log.w(TAG, "not joined yet; nothing to bring up")
                Core.dispatch("state", """{"state":"stopped","error":"not joined yet: open the app and join"}""")
                stopOnMain()
                return
            }
            if (Core.stateOf(Mobile.status()) != "stopped") return // already up
            val spec = TunnelSpec.fromProfile(profile)
            ip = spec.address
            Core.service = this
            val watch = net ?: NetworkWatch(this).also { net = it; it.start() }
            Mobile.setUpstreamDNS(watch.upstreamDns())
            val b = Builder()
                .setSession("San VPN")
                .setMtu(spec.mtu)
                .addAddress(spec.address, spec.prefixLength)
                .addRoute(spec.routeAddress, spec.routePrefix)
            spec.dnsServer?.let { b.addDnsServer(it) }
            spec.searchDomain?.let { b.addSearchDomain(it) }
            watch.current?.let { b.setUnderlyingNetworks(arrayOf(it)) }
            b.setBlocking(false)
            val pfd = b.establish() ?: run {
                // Consent was revoked (another VPN took over): ask again in the app.
                Core.dispatch("state", """{"state":"stopped","error":"Android did not allow the VPN; connect from the app"}""")
                stopOnMain()
                return
            }
            Mobile.up(pfd.detachFd().toLong(), Core.dataDir(this), KeyVault.profileKey(this))
        } catch (e: Exception) {
            Log.e(TAG, "bring up", e)
            Mobile.down()
            val msg = org.json.JSONObject().put("state", "stopped").put("error", e.message ?: e.toString())
            Core.dispatch("state", msg.toString())
            stopOnMain()
        }
    }

    /** The phone's network changed: dial the relay again over the new one. */
    internal fun onUnderlyingChanged(network: Network?, dns: String, reconnect: Boolean = true) {
        worker.execute {
            runCatching { Mobile.setUpstreamDNS(dns) }
            setUnderlyingNetworks(network?.let { arrayOf(it) })
            if (reconnect) Mobile.reconnect()
        }
    }

    private fun stopOnMain() {
        Handler(mainLooper).post { stop() }
    }

    private fun stop() {
        net?.stop()
        net = null
        worker.execute {
            Mobile.down()
            if (Core.service === this) Core.service = null
        }
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onRevoke() {
        // Another VPN app took over, or the user switched it off in settings.
        stop()
    }

    override fun onDestroy() {
        Core.removeListener(listener)
        net?.stop()
        worker.execute {
            Mobile.down()
            if (Core.service === this) Core.service = null
        }
        worker.shutdown()
        super.onDestroy()
    }
}

/**
 * Follows the phone's real (non-VPN) network, the one Android would use for
 * the internet now. A switch (Wi-Fi to mobile data) makes the core redial
 * the relay at once instead of waiting for its keepalive to notice, and
 * gives it that network's DNS servers for the names it forwards.
 */
class NetworkWatch(private val service: SanVpnService) : ConnectivityManager.NetworkCallback() {
    private val cm = service.getSystemService(ConnectivityManager::class.java)
    @Volatile var current: Network? = null
        private set

    fun start() {
        // Before the tunnel exists, the active network is the real one.
        current = cm.activeNetwork?.takeIf { isUnderlying(it) }
        val req = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        // The single best network for "internet, not a VPN": what the
        // phone would use without us.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            cm.registerBestMatchingNetworkCallback(req, this, Handler(Looper.getMainLooper()))
        } else {
            cm.requestNetwork(req, this)
        }
    }

    fun stop() {
        runCatching { cm.unregisterNetworkCallback(this) }
    }

    fun upstreamDns(n: Network? = current): String {
        val lp: LinkProperties = n?.let { cm.getLinkProperties(it) } ?: return ""
        return lp.dnsServers.mapNotNull { it.hostAddress }.joinToString(",")
    }

    private fun isUnderlying(n: Network): Boolean {
        val c = cm.getNetworkCapabilities(n) ?: return false
        return c.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
            !c.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
    }

    override fun onAvailable(network: Network) {
        if (network == current) return
        val first = current == null
        current = network
        if (!first) service.onUnderlyingChanged(network, upstreamDns(network))
        else service.onUnderlyingChanged(network, upstreamDns(network), reconnect = false)
    }

    override fun onLost(network: Network) {
        if (network == current) current = null // the next best comes with onAvailable
    }

    override fun onLinkPropertiesChanged(network: Network, lp: LinkProperties) {
        if (network == current) runCatching { Mobile.setUpstreamDNS(upstreamDns(network)) }
    }
}
