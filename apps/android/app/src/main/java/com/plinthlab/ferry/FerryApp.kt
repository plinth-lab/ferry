package com.plinthlab.ferry

import android.app.Application
import android.content.Context
import android.content.SharedPreferences
import android.os.Build
import com.plinthlab.ferry.core.FerryRepository
import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

data class PairedHost(
    val id: String,
    val name: String,
    val hostIp: String,
    val hostPort: Int,
    val deviceToken: String,
    val groupId: String = "personal",
    val groupName: String = "我的设备",
    val isPersonal: Boolean = true,
    val clipboardEnabled: Boolean = false,
    val allowConfigSync: Boolean = true,
    val groupIds: List<String> = listOf("personal"),
    val groupNames: List<String> = listOf("我的设备"),
)

class FerryApp : Application() {
    override fun onCreate() {
        super.onCreate()
        instance = this
        FerryRepository.init(this)
    }

    companion object {
        lateinit var instance: FerryApp
            private set
    }
}

class FerryPrefs(context: Context) {
    private val sp: SharedPreferences =
        context.getSharedPreferences("ferry_prefs", Context.MODE_PRIVATE)

    var localDeviceName: String
        get() {
            val saved = sp.getString("local_device_name", "")?.trim().orEmpty()
            if (saved.isNotEmpty()) return saved
            val m = Build.MODEL?.trim().orEmpty()
            val b = Build.BRAND?.trim().orEmpty()
            return when {
                m.isBlank() -> "Android 手机"
                b.isNotBlank() && !m.startsWith(b, ignoreCase = true) -> "$b $m"
                else -> m
            }
        }
        set(v) = sp.edit().putString("local_device_name", v.trim()).apply()

    val localFingerprint: String
        get() {
            val existing = sp.getString("local_fingerprint", "")?.trim().orEmpty()
            if (existing.isNotEmpty()) return existing
            val gen = "and-" + UUID.randomUUID().toString().replace("-", "").take(12)
            sp.edit().putString("local_fingerprint", gen).apply()
            return gen
        }

    var activeHostId: String
        get() = sp.getString("active_host_id", "") ?: ""
        set(v) = sp.edit().putString("active_host_id", v.trim()).apply()

    var hostIp: String
        get() = sp.getString("host_ip", "") ?: ""
        set(v) = sp.edit().putString("host_ip", v.trim()).apply()

    var hostPort: Int
        get() = sp.getInt("host_port", 19095)
        set(v) = sp.edit().putInt("host_port", v).apply()

    var hostName: String
        get() = sp.getString("host_name", "") ?: ""
        set(v) = sp.edit().putString("host_name", v).apply()

    var deviceToken: String
        get() = sp.getString("device_token", "") ?: ""
        set(v) = sp.edit().putString("device_token", v).apply()

    var mitmPort: Int
        get() = sp.getInt("mitm_port", 18888)
        set(v) = sp.edit().putInt("mitm_port", v).apply()

    var proxyPort: Int
        get() = sp.getInt("proxy_port", 54121)
        set(v) = sp.edit().putInt("proxy_port", v).apply()

    var capturePerAppOnly: Boolean
        get() = sp.getBoolean("capture_per_app_only", true)
        set(v) = sp.edit().putBoolean("capture_per_app_only", v).apply()

    var receiverEnabled: Boolean
        get() = sp.getBoolean("receiver_enabled", true)
        set(v) = sp.edit().putBoolean("receiver_enabled", v).apply()

    var receiverKeepAlive: Boolean
        get() = sp.getBoolean("receiver_keep_alive", true)
        set(v) = sp.edit().putBoolean("receiver_keep_alive", v).apply()

    var bgClipboardSync: Boolean
        get() = sp.getBoolean("bg_clipboard_sync", false)
        set(v) = sp.edit().putBoolean("bg_clipboard_sync", v).apply()

        var receiverVisibility: String
        get() = sp.getString("receiver_visibility", "nearby") ?: "nearby"
        set(v) = sp.edit().putString("receiver_visibility", v.trim()).apply()

    var receiverMode: String
        get() = sp.getString("receiver_mode", "confirm") ?: "confirm"
        set(v) = sp.edit().putString("receiver_mode", v.trim()).apply()

        var autoStartOnBoot: Boolean
        get() = sp.getBoolean("auto_start_on_boot", false)
        set(v) = sp.edit().putBoolean("auto_start_on_boot", v).apply()

    var lastVpnActive: Boolean
        get() = sp.getBoolean("last_vpn_active", false)
        set(v) = sp.edit().putBoolean("last_vpn_active", v).apply()

    var capturePackages: Set<String>
        get() = sp.getStringSet("capture_packages", emptySet())?.toSet() ?: emptySet()
        set(v) = sp.edit().putStringSet("capture_packages", v).apply()

    fun loadPairedHosts(): List<PairedHost> {
        val raw = sp.getString("paired_hosts_json", "")?.trim().orEmpty()
        val list = mutableListOf<PairedHost>()
        if (raw.isNotEmpty()) {
            runCatching {
                val arr = JSONArray(raw)
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    val ip = o.optString("host_ip")
                    val tok = o.optString("device_token")
                    if (ip.isBlank() || tok.isBlank()) continue
                    list.add(
                        PairedHost(
                            id = o.optString("id").ifBlank { "$ip:${o.optInt("host_port", 19095)}" },
                            name = o.optString("name").ifBlank { ip },
                            hostIp = ip,
                            hostPort = o.optInt("host_port", 19095),
                            deviceToken = tok,
                            groupId = o.optString("group_id", "personal"),
                            groupName = o.optString("group_name", "我的设备"),
                            isPersonal = o.optBoolean("is_personal", true),
                            clipboardEnabled = o.optBoolean("clipboard_enabled", false),
                            allowConfigSync = o.optBoolean("allow_config_sync", o.optBoolean("is_personal", true)),
                            groupIds = buildList {
                                val ga = o.optJSONArray("group_ids")
                                if (ga != null) {
                                    for (j in 0 until ga.length()) {
                                        val v = ga.optString(j)
                                        if (v.isNotBlank()) add(v)
                                    }
                                }
                                if (isEmpty()) add(o.optString("group_id", "personal"))
                            },
                            groupNames = buildList {
                                val ga = o.optJSONArray("group_names")
                                if (ga != null) {
                                    for (j in 0 until ga.length()) {
                                        val v = ga.optString(j)
                                        if (v.isNotBlank()) add(v)
                                    }
                                }
                                if (isEmpty()) add(o.optString("group_name", "我的设备"))
                            },
                        )
                    )
                }
            }
        }
        // Seamless migration from single-host prefs
        if (list.isEmpty() && hostIp.isNotBlank() && deviceToken.isNotBlank()) {
            val migrated = PairedHost(
                id = "$hostIp:$hostPort",
                name = hostName.ifBlank { hostIp },
                hostIp = hostIp,
                hostPort = hostPort,
                deviceToken = deviceToken,
            )
            list.add(migrated)
            savePairedHosts(list)
            activeHostId = migrated.id
        }
        return list
    }

    fun savePairedHosts(hosts: List<PairedHost>) {
        val arr = JSONArray()
        for (h in hosts) {
            arr.put(
                JSONObject().apply {
                    put("id", h.id)
                    put("name", h.name)
                    put("host_ip", h.hostIp)
                    put("host_port", h.hostPort)
                    put("device_token", h.deviceToken)
                    put("group_id", h.groupId)
                    put("group_name", h.groupName)
                    put("is_personal", h.isPersonal)
                    put("clipboard_enabled", h.clipboardEnabled)
                    put("allow_config_sync", h.allowConfigSync)
                    put("group_ids", JSONArray(h.groupIds))
                    put("group_names", JSONArray(h.groupNames))
                }
            )
        }
        sp.edit().putString("paired_hosts_json", arr.toString()).apply()
    }

    fun syncActiveHostMirror(host: PairedHost?) {
        if (host == null) {
            clearPairing()
            return
        }
        activeHostId = host.id
        hostIp = host.hostIp
        hostPort = host.hostPort
        hostName = host.name
        deviceToken = host.deviceToken
    }

    fun isPaired(): Boolean = hostIp.isNotBlank() && deviceToken.isNotBlank()

    fun clearPairing() {
        sp.edit()
            .remove("active_host_id")
            .remove("host_ip")
            .remove("host_name")
            .remove("device_token")
            .apply()
    }
}
