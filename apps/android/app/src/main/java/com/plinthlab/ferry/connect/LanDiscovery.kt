package com.plinthlab.ferry.connect

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.NetworkInterface
import java.net.SocketTimeoutException

data class NearbyLanPeer(
    val id: String,
    val name: String,
    val platform: String,
    val ip: String,
    val port: Int,
    val visibility: String = "nearby",
)

object LanDiscovery {
    private const val DISCOVERY_PORT = 19096
    private const val MAGIC = "ferry-lan-v1"

    suspend fun scanNearby(timeoutMs: Int = 1400): List<NearbyLanPeer> = withContext(Dispatchers.IO) {
        val found = LinkedHashMap<String, NearbyLanPeer>()
        var sock: DatagramSocket? = null
        try {
            sock = DatagramSocket()
            sock.broadcast = true
            sock.soTimeout = 350

            val probeBytes = """{"magic":"$MAGIC","type":"probe"}""".toByteArray(Charsets.UTF_8)
            val targets = LinkedHashSet<InetAddress>()
            runCatching { targets.add(InetAddress.getByName("255.255.255.255")) }
            runCatching {
                val ifaces = NetworkInterface.getNetworkInterfaces()
                while (ifaces != null && ifaces.hasMoreElements()) {
                    val nif = ifaces.nextElement()
                    if (!nif.isUp || nif.isLoopback) continue
                    for (ia in nif.interfaceAddresses) {
                        val addr = ia.address
                        if (addr is Inet4Address) {
                            ia.broadcast?.let { targets.add(it) }
                        }
                    }
                }
            }

            // Send 2 rounds of probes for Wi-Fi reliability
            repeat(2) {
                for (dst in targets) {
                    runCatching {
                        sock.send(DatagramPacket(probeBytes, probeBytes.size, dst, DISCOVERY_PORT))
                    }
                }
                val deadline = System.currentTimeMillis() + (timeoutMs / 2)
                val buf = ByteArray(2048)
                while (System.currentTimeMillis() < deadline) {
                    try {
                        val pkt = DatagramPacket(buf, buf.size)
                        sock.receive(pkt)
                        val raw = String(pkt.data, pkt.offset, pkt.length, Charsets.UTF_8)
                        val obj = runCatching { JSONObject(raw) }.getOrNull() ?: continue
                        if (obj.optString("magic") != MAGIC || obj.optString("type") != "beacon") continue
                        val port = obj.optInt("port", 19095)
                        if (port !in 1..65535) continue
                        val ip = pkt.address?.hostAddress?.takeIf { it.isNotBlank() } ?: continue
                        val id = obj.optString("id").ifBlank { "lan-$ip" }
                        val name = obj.optString("name").ifBlank { ip }
                        val plat = obj.optString("platform").ifBlank { "Desktop" }
                        found[id] = NearbyLanPeer(
                            id = id,
                            name = name,
                            platform = plat,
                            ip = ip,
                            port = port,
                            visibility = obj.optString("visibility", "nearby"),
                        )
                    } catch (_: SocketTimeoutException) {
                        // continue until deadline
                    } catch (_: Exception) {
                        break
                    }
                }
            }
        } catch (_: Exception) {
            // ignore discovery failures gracefully
        } finally {
            runCatching { sock?.close() }
        }
        found.values.sortedBy { it.name.lowercase() }
    }
}
