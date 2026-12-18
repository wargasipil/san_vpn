package com.wargasipil.sanvpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelTest {
    // As Mobile.profile gives it (mobile/profile.go view()).
    private val profile = """{"name":"pixel","fqdn":"pixel.vpn","ip":"10.77.0.5","prefix_len":24,
        "network":"10.77.0.0/24","relay":"https://relay.example","public_key":"x","domain":"vpn",
        "dns":true,"dns_server":"10.77.0.254","idle_seconds":0,"mtu":1420,"joined":"2026-12-17T00:00:00Z"}"""

    @Test
    fun splitTunnelRoutesOnlyTheNetwork() {
        val t = TunnelSpec.fromProfile(profile)
        assertEquals("10.77.0.5", t.address)
        assertEquals(24, t.prefixLength)
        assertEquals("10.77.0.0", t.routeAddress)
        assertEquals(24, t.routePrefix)
        assertEquals(1420, t.mtu)
        assertEquals("10.77.0.254", t.dnsServer)
        assertEquals("vpn", t.searchDomain)
    }

    @Test
    fun namesOffAddsNoDns() {
        val t = TunnelSpec.fromProfile(profile.replace("\"dns\":true", "\"dns\":false").replace(",\"dns_server\":\"10.77.0.254\"", ""))
        assertNull(t.dnsServer)
        assertNull(t.searchDomain)
        assertEquals("10.77.0.0", t.routeAddress)
    }

    @Test(expected = IllegalArgumentException::class)
    fun aNetworkWithoutPrefixIsRefused() {
        TunnelSpec.splitPrefix("10.77.0.0")
    }

    @Test
    fun pingTime() {
        val out = """PING 10.77.0.1 (10.77.0.1) 56(84) bytes of data.
64 bytes from 10.77.0.1: icmp_seq=1 ttl=64 time=12.6 ms

--- 10.77.0.1 ping statistics ---"""
        assertEquals(13, parsePingMillis(out))
        assertEquals(0, parsePingMillis("64 bytes from 10.77.0.2: icmp_seq=1 ttl=64 time<0.4 ms"))
        assertNull(parsePingMillis("1 packets transmitted, 0 received, 100% packet loss"))
    }

    @Test
    fun privateDnsHostnameBlocksNames() {
        assertTrue(privateDnsBlocksNames("hostname", "dns.google"))
        assertFalse(privateDnsBlocksNames("opportunistic", null))
        assertFalse(privateDnsBlocksNames("off", ""))
        assertFalse(privateDnsBlocksNames(null, null))
    }

    @Test
    fun notificationTitle() {
        assertEquals("san_vpn · Connected · 10.77.0.5", VpnNotification.title("connected", "10.77.0.5"))
        assertEquals("san_vpn · Connecting", VpnNotification.title("connecting", ""))
    }
}
