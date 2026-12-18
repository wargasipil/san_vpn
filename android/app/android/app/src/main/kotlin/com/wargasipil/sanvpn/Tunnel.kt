package com.wargasipil.sanvpn

import org.json.JSONObject

/**
 * What VpnService.Builder needs, read from the core's profile JSON
 * (Mobile.profile): the phone's address on the network, the one route of
 * the split tunnel (the overlay range only, never 0.0.0.0/0), the MTU, and
 * with names on the network's DNS server plus the `vpn` search domain.
 */
data class TunnelSpec(
    val address: String,
    val prefixLength: Int,
    val routeAddress: String,
    val routePrefix: Int,
    val mtu: Int,
    val dnsServer: String?,
    val searchDomain: String?,
) {
    companion object {
        fun fromProfile(json: String): TunnelSpec {
            val p = JSONObject(json)
            val (route, bits) = splitPrefix(p.getString("network"))
            val dns = p.optBoolean("dns", false)
            val server = p.optString("dns_server", "").takeIf { dns && it.isNotEmpty() }
            return TunnelSpec(
                address = p.getString("ip"),
                prefixLength = p.optInt("prefix_len", bits),
                routeAddress = route,
                routePrefix = bits,
                mtu = p.optInt("mtu", 1420),
                dnsServer = server,
                searchDomain = if (server != null) p.optString("domain", "vpn").ifEmpty { "vpn" } else null,
            )
        }

        /** "10.77.0.0/24" -> ("10.77.0.0", 24). */
        fun splitPrefix(cidr: String): Pair<String, Int> {
            val i = cidr.indexOf('/')
            require(i > 0) { "not a network: $cidr" }
            val bits = cidr.substring(i + 1).toInt()
            require(bits in 0..128) { "bad prefix length in $cidr" }
            return cidr.substring(0, i) to bits
        }
    }
}

/** Reads the round trip from one line of `ping -c 1` output, in ms. */
fun parsePingMillis(output: String): Int? {
    val m = Regex("""time[=<]\s*([0-9]+(?:\.[0-9]+)?)\s*ms""").find(output) ?: return null
    return Math.round(m.groupValues[1].toDouble()).toInt()
}

/**
 * Private DNS in "hostname" mode sends every lookup over TLS to that host,
 * past the VPN's DNS server, so the members' names (office.vpn) stop
 * resolving. "Automatic" (opportunistic) and off are fine.
 */
fun privateDnsBlocksNames(mode: String?, specifier: String?): Boolean =
    mode == "hostname" && !specifier.isNullOrBlank()
