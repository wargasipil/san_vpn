package id.getresolved.sanvpn

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import com.wargasipil.sanvpn.mobile.Mobile
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.EventChannel
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors

/**
 * The Flutter UI's door to the core and to Android: one method channel for
 * calls, one event channel for the core's events (state, members, traffic,
 * log). Slow calls (join, ping, Go's Down) run on a worker thread.
 */
class MainActivity : FlutterActivity() {
    companion object {
        const val METHODS = "id.getresolved.sanvpn/core"
        const val EVENTS = "id.getresolved.sanvpn/events"
        private const val REQ_VPN = 7701
        private const val REQ_NOTIFY = 7702
        private const val UI_PREFS = "sanvpn_ui"
    }

    private val worker = Executors.newCachedThreadPool()
    private var pendingConnect: MethodChannel.Result? = null
    private var sink: EventChannel.EventSink? = null
    private val listener = Core.Listener { kind, data -> sink?.success(mapOf("kind" to kind, "data" to data)) }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        Core.init(this)
        val messenger = flutterEngine.dartExecutor.binaryMessenger
        MethodChannel(messenger, METHODS).setMethodCallHandler(::onCall)
        EventChannel(messenger, EVENTS).setStreamHandler(object : EventChannel.StreamHandler {
            override fun onListen(arguments: Any?, events: EventChannel.EventSink) {
                sink = events
                Core.addListener(listener)
            }

            override fun onCancel(arguments: Any?) {
                Core.removeListener(listener)
                sink = null
            }
        })
    }

    override fun onDestroy() {
        Core.removeListener(listener)
        worker.shutdown()
        super.onDestroy()
    }

    private fun onCall(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "profile" -> background(result) { Core.profile(this) }
            "join" -> background(result) {
                Mobile.join(call.argument<String>("invite") ?: "", call.argument<String>("label") ?: "",
                    Core.dataDir(this), KeyVault.profileKey(this))
            }
            "connect" -> connect(result)
            "disconnect" -> { startService(service(SanVpnService.ACTION_STOP)); result.success(null) }
            "status" -> result.success(Mobile.status())
            "members" -> result.success(Mobile.members())
            "pingRelay" -> background(result) { runCatching { Mobile.pingRelay().toInt() }.getOrDefault(-1) }
            "pingMember" -> background(result) { ping(call.argument<String>("ip") ?: "") }
            "setIdle" -> background(result) { Mobile.setIdle((call.argument<Number>("seconds") ?: 0).toLong()); restartIfUp() }
            "setDns" -> background(result) { Mobile.setDNS(call.argument<Boolean>("on") ?: true); restartIfUp() }
            "leave" -> background(result) {
                runCatching { startService(service(SanVpnService.ACTION_STOP)) }
                Mobile.leave(Core.dataDir(this))
                KeyVault.forget(this)
                null
            }
            "info" -> result.success(info())
            "checks" -> result.success(checks())
            "pref" -> result.success(prefs().getString("pref_" + (call.argument<String>("key") ?: ""), "") ?: "")
            "setPref" -> {
                prefs().edit().putString("pref_" + (call.argument<String>("key") ?: ""), call.argument<String>("value") ?: "").apply()
                result.success(null)
            }
            "batteryHintDone" -> { prefs().edit().putBoolean("battery_hint_done", true).apply(); result.success(null) }
            "openVpnSettings" -> open(result, Intent(Settings.ACTION_VPN_SETTINGS))
            "openBatterySettings" -> open(result, Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
            "openUrl" -> open(result, Intent(Intent.ACTION_VIEW, Uri.parse(call.argument<String>("url") ?: "")))
            else -> result.notImplemented()
        }
    }

    private fun <T> background(result: MethodChannel.Result, f: () -> T) {
        worker.execute {
            val r = runCatching(f)
            runOnUiThread {
                r.fold({ result.success(if (it == Unit) null else it) }, { result.error("core", it.message ?: it.toString(), null) })
            }
        }
    }

    private fun service(action: String) = Intent(this, SanVpnService::class.java).setAction(action)

    private fun restartIfUp(): Any? {
        if (Core.stateOf(Mobile.status()) != "stopped") runOnUiThread { startService(service(SanVpnService.ACTION_RESTART)) }
        return null
    }

    /** VpnService.prepare: Android's own consent dialog, once per install. */
    private fun connect(result: MethodChannel.Result) {
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED &&
            !prefs().getBoolean("asked_notify", false)
        ) {
            prefs().edit().putBoolean("asked_notify", true).apply()
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFY)
        }
        val consent = VpnService.prepare(this)
        if (consent == null) {
            startService(service(SanVpnService.ACTION_START))
            result.success("ok")
            return
        }
        pendingConnect?.success("denied")
        pendingConnect = result
        @Suppress("DEPRECATION")
        startActivityForResult(consent, REQ_VPN)
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != REQ_VPN) return
        val r = pendingConnect ?: return
        pendingConnect = null
        if (resultCode == RESULT_OK) {
            startService(service(SanVpnService.ACTION_START))
            r.success("ok")
        } else {
            r.success("denied")
        }
    }

    private fun ping(ip: String): Int {
        if (!Regex("""^[0-9a-fA-F.:]+$""").matches(ip)) return -1
        val p = ProcessBuilder("/system/bin/ping", "-c", "1", "-W", "2", ip).redirectErrorStream(true).start()
        val out = p.inputStream.bufferedReader().readText()
        p.waitFor()
        return parsePingMillis(out) ?: -1
    }

    private fun info(): Map<String, Any> {
        val pi = packageManager.getPackageInfo(packageName, 0)
        @Suppress("DEPRECATION")
        val code = if (Build.VERSION.SDK_INT >= 28) pi.longVersionCode else pi.versionCode.toLong()
        return mapOf(
            "app_version" to (pi.versionName ?: ""),
            "build" to code,
            "core_version" to Mobile.version(),
            "package" to packageName,
            "sdk" to Build.VERSION.SDK_INT,
            "device" to (Build.MODEL ?: ""),
        )
    }

    private fun checks(): Map<String, Any?> {
        val cm = getSystemService(ConnectivityManager::class.java)
        var mode: String? = null
        var host: String? = null
        if (Build.VERSION.SDK_INT >= 28) {
            // Strict ("hostname") Private DNS shows as a server name on the
            // real network; read the setting too where Android allows it.
            val real = cm.allNetworks.firstOrNull {
                cm.getNetworkCapabilities(it)?.hasTransport(android.net.NetworkCapabilities.TRANSPORT_VPN) == false
            }
            host = real?.let { cm.getLinkProperties(it)?.privateDnsServerName }
            mode = runCatching { Settings.Global.getString(contentResolver, "private_dns_mode") }.getOrNull()
            if (host != null) mode = "hostname"
            if (host == null && mode == "hostname") {
                host = runCatching { Settings.Global.getString(contentResolver, "private_dns_specifier") }.getOrNull()
            }
        }
        val pm = getSystemService(PowerManager::class.java)
        return mapOf(
            "private_dns_mode" to (mode ?: ""),
            "private_dns_host" to (host ?: ""),
            "names_blocked" to privateDnsBlocksNames(mode, host),
            "battery_optimized" to !pm.isIgnoringBatteryOptimizations(packageName),
            "battery_hint_done" to prefs().getBoolean("battery_hint_done", false),
            "manufacturer" to (Build.MANUFACTURER ?: ""),
        )
    }

    private fun open(result: MethodChannel.Result, intent: Intent) {
        try {
            startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            result.success(true)
        } catch (e: Exception) {
            result.success(false)
        }
    }

    private fun prefs() = getSharedPreferences(UI_PREFS, Context.MODE_PRIVATE)
}
