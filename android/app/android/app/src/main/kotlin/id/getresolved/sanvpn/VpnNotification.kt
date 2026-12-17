package id.getresolved.sanvpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build

/** The ongoing notification while the tunnel is up: "San VPN · Connected · 10.77.0.5". */
object VpnNotification {
    const val ID = 1
    private const val CHANNEL = "vpn"

    fun build(context: Context, state: String, ip: String): Notification {
        val nm = context.getSystemService(NotificationManager::class.java)
        if (nm.getNotificationChannel(CHANNEL) == null) {
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL, "VPN connection", NotificationManager.IMPORTANCE_LOW).apply {
                    description = "Shown while San VPN is on"
                    setShowBadge(false)
                },
            )
        }
        val open = PendingIntent.getActivity(
            context, 0,
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        val stop = PendingIntent.getService(
            context, 1,
            Intent(context, SanVpnService::class.java).setAction(SanVpnService.ACTION_STOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        return Notification.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_vpn)
            .setContentTitle(title(state, ip))
            .setContentIntent(open)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setCategory(Notification.CATEGORY_SERVICE)
            .addAction(Notification.Action.Builder(null, "Disconnect", stop).build())
            .build()
    }

    fun title(state: String, ip: String): String {
        val word = when (state) {
            "connected" -> "Connected"
            "asleep" -> "On demand (asleep)"
            "disconnected" -> "Reconnecting"
            "stopped" -> "Off"
            else -> "Connecting"
        }
        return if (ip.isNotEmpty()) "san_vpn · $word · $ip" else "san_vpn · $word"
    }

    /** startForeground, as a VPN (systemExempted); a plain ongoing notification where refused. */
    fun startForeground(service: SanVpnService, n: Notification) {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                service.startForeground(ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED)
            } else {
                service.startForeground(ID, n)
            }
        } catch (e: RuntimeException) {
            service.getSystemService(NotificationManager::class.java).notify(ID, n)
        }
    }

    fun update(context: Context, n: Notification) {
        context.getSystemService(NotificationManager::class.java).notify(ID, n)
    }
}
