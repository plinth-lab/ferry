package com.plinthlab.ferry.core

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.drawable.Drawable
import android.net.Uri
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.plinthlab.ferry.FerryPrefs
import com.plinthlab.ferry.PairedHost
import com.plinthlab.ferry.connect.ClipboardEntry
import com.plinthlab.ferry.connect.ConnectClient
import com.plinthlab.ferry.connect.DesktopInfo
import com.plinthlab.ferry.connect.FerryConnectService
import com.plinthlab.ferry.connect.LanDiscovery
import com.plinthlab.ferry.connect.NearbyLanPeer
import com.plinthlab.ferry.connect.OfferLocalItem
import com.plinthlab.ferry.connect.SharedFileEntry
import android.net.wifi.WifiManager
import ferrycore.ConnectEventListener
import ferrycore.Ferrycore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.Call
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

data class ProxyNodeItem(
    val name: String,
    val type: String,
    val delay: Int,
)

data class ProxyGroupItem(
    val name: String,
    val type: String,
    val now: String,
    val selectable: Boolean,
    val nodes: List<ProxyNodeItem>,
)

data class ProfileSummary(
    val id: String,
    val name: String,
    val type: String,
    val url: String,
    val prefix: String = "",
    val updatedAt: Long,
    val upload: Long,
    val download: Long,
    val total: Long,
    val enabled: Boolean,
    val isPrimary: Boolean = false,
)

data class LocalFlowSummary(
    val id: String,
    val seq: Long,
    val startedAt: Long,
    val durationMs: Long,
    val scheme: String,
    val method: String,
    val host: String,
    val path: String,
    val url: String,
    val statusCode: Int,
    val contentType: String,
    val decrypted: Boolean,
    val error: String,
    val reqSize: Int,
    val respSize: Int,
)

data class LocalFlowDetail(
    val id: String,
    val method: String,
    val scheme: String,
    val host: String,
    val path: String,
    val url: String,
    val statusCode: Int,
    val durationMs: Long,
    val contentType: String,
    val decrypted: Boolean,
    val error: String,
    val reqHeaders: Map<String, String>,
    val reqBody: String,
    val respHeaders: Map<String, String>,
    val respBody: String,
)

data class CloudSyncConfigState(
    val enabled: Boolean = false,
    val mode: String = "isolated",
    val provider: String = "webdav",
    val deviceId: String = "",
    val deviceName: String = "",
    val endpoint: String = "",
    val bucket: String = "",
    val region: String = "auto",
    val prefix: String = "ferry-sync",
    val accessKey: String = "",
    val secretKey: String = "",
    val username: String = "",
    val password: String = "",
    val passphrase: String = "",
    val syncSelectedNodes: Boolean = false,
    val lastSyncRev: Long = 0,
    val lastSyncAt: Long = 0,
    val lastSyncError: String = "",
)

data class CloudSyncEventItem(
    val rev: Long,
    val timestamp: Long,
    val deviceName: String,
    val summary: String,
)

data class CloudRemoteSource(
    val sourceId: String,
    val kind: String,
    val name: String,
    val platform: String,
    val mode: String,
    val isSelf: Boolean,
    val rev: Long,
    val updatedAt: Long,
    val profiles: Int,
    val rules: Int,
    val groups: Int,
    val summary: String,
    val events: List<CloudSyncEventItem>,
)

data class CloudPullPreview(
    val sourceId: String,
    val sourceName: String,
    val remoteProfiles: Int,
    val remoteRules: Int,
    val remoteGroups: Int,
    val remoteServices: Int,
    val localProfiles: Int,
    val localRules: Int,
    val localGroups: Int,
    val localOnlyProfiles: Int,
    val localOnlyRules: Int,
    val localOnlyGroups: Int,
)

data class CloudBackupItem(
    val name: String,
    val createdAt: Long,
    val size: Long,
    val profiles: Int,
    val rules: Int,
    val groups: Int,
)

data class CloudSyncStatusBundle(
    val config: CloudSyncConfigState,
    val sources: List<CloudRemoteSource>,
    val backups: List<CloudBackupItem>,
)

data class CustomGroupItem(
    val id: String,
    val name: String,
    val type: String,
    val enabled: Boolean,
    val filter: String,
    val exclude: String,
    val includeDirect: Boolean,
)

data class RouteRuleItem(
    val id: String,
    val enabled: Boolean,
    val type: String,
    val value: String,
    val target: String,
    val note: String,
)

data class ServicePresetItem(
    val id: String,
    val name: String,
    val category: String,
    val desc: String,
    val target: String,
)

data class SyncPreviewInfo(
    val rawBundle: String,
    val hostName: String,
    val remoteProfiles: Int,
    val remoteRules: Int,
    val remoteGroups: Int,
    val remoteServices: Int,
    val localProfiles: Int,
    val localRules: Int,
    val localGroups: Int,
    val localOnlyProfiles: Int,
    val localOnlyRules: Int,
    val localOnlyGroups: Int,
)

data class InstalledAppEntry(
    val packageName: String,
    val label: String,
    val icon: ImageBitmap?,
)

data class LocalOfferFile(
    val id: String,
    val name: String,
    val size: Long,
    val mimeType: String = "",
)

data class LocalPendingOffer(
    val id: String,
    val files: List<LocalOfferFile>,
    val totalSize: Long,
    val fromDeviceId: String,
    val fromDeviceName: String,
    val fromPlatform: String = "",
    val fromIp: String = "",
    val fromGroupName: String = "",
    val inGroup: Boolean = false,
    val firstContact: Boolean = false,
    val encrypted: Boolean = false,
    val createdAt: Long = 0L,
)

data class LocalReceivedFile(
    val id: String,
    val name: String,
    val size: Long,
    val mimeType: String = "",
    val storedPath: String = "",
    val fromDeviceName: String = "",
    val fromPublic: Boolean = false,
    val encrypted: Boolean = false,
    val createdAt: Long = 0L,
)

data class LocalReceiverState(
    val enabled: Boolean = true,
    val running: Boolean = false,
    val keepAlive: Boolean = true,
    val keepAliveRunning: Boolean = false,
    val selfId: String = "",
    val port: Int = 19095,
    val deviceName: String = "",
    val visibility: String = "nearby",
    val receiveMode: String = "confirm",
    val pairPin: String = "",
    val lanIps: List<String> = emptyList(),
    val pairedDeviceCount: Int = 0,
    val onlineDeviceCount: Int = 0,
    val lastError: String = "",
)

data class FerryUiState(
    val coreVersion: String = "",
    val vpnRunning: Boolean = false,
    val vpnMode: String = "",
    val vpnBusy: Boolean = false,
    val mode: String = "rule",
    val routingPreset: String = "cn_bypass",
    val adblockEnabled: Boolean = false,
    val autoRegionGroups: Boolean = false,
    val profiles: List<ProfileSummary> = emptyList(),
    val customGroups: List<CustomGroupItem> = emptyList(),
    val customRoutes: List<RouteRuleItem> = emptyList(),
    val servicePresets: List<ServicePresetItem> = emptyList(),
    val groups: List<ProxyGroupItem> = emptyList(),
    val selectedGroupName: String = "",
    val testingGroup: String = "",
    val lastError: String = "",

    // Embedded Go LAN receiver (Android <-> Android & PC -> Android)
    val receiver: LocalReceiverState = LocalReceiverState(),
    val localPendingOffers: List<LocalPendingOffer> = emptyList(),
    val localReceivedFiles: List<LocalReceivedFile> = emptyList(),

    // Desktop pairing & multi-peer connect
    val localDeviceName: String = "",
    val pairedHosts: List<PairedHost> = emptyList(),
    val activeHostId: String = "",
    val nearbyPeers: List<NearbyLanPeer> = emptyList(),
    val scanningNearby: Boolean = false,
    val paired: Boolean = false,
    val hostIp: String = "",
    val hostPort: Int = 19095,
    val hostName: String = "",
    val desktopOnline: Boolean = false,
    val desktopInfo: DesktopInfo? = null,
    val clipboardItems: List<ClipboardEntry> = emptyList(),
    val sharedFiles: List<SharedFileEntry> = emptyList(),
    val syncingBundle: Boolean = false,
    val uploadProgress: Float? = null,
    val uploadLabel: String = "",

    // Per-app capture config
    val capturePerAppOnly: Boolean = true,
    val capturePackages: Set<String> = emptySet(),
    val autoStartOnBoot: Boolean = false,
)

object FerryRepository {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var appContext: Context
    lateinit var prefs: FerryPrefs
        private set
    val connectClient = ConnectClient()

    private val _state = MutableStateFlow(FerryUiState())
    val state: StateFlow<FerryUiState> = _state.asStateFlow()

    private val _installedApps = MutableStateFlow<List<InstalledAppEntry>>(emptyList())
    val installedApps: StateFlow<List<InstalledAppEntry>> = _installedApps.asStateFlow()
    @Volatile
    private var appsLoaded = false

    @Volatile
    private var sseCall: Call? = null
    @Volatile
    private var coreInitialized = false
    @Volatile
    private var multicastLock: WifiManager.MulticastLock? = null
    @Volatile
    private var lastNotifiedOfferId: String = ""

    fun init(context: Context) {
        appContext = context.applicationContext
        prefs = FerryPrefs(appContext)
        val hosts = prefs.loadPairedHosts()
        val active = hosts.firstOrNull { it.id == prefs.activeHostId } ?: hosts.firstOrNull()
        if (active != null) prefs.syncActiveHostMirror(active)
        _state.update {
            it.copy(
                coreVersion = runCatching { Ferrycore.coreVersion() }.getOrDefault("Mihomo"),
                localDeviceName = prefs.localDeviceName,
                pairedHosts = hosts,
                activeHostId = active?.id ?: "",
                paired = active != null,
                hostIp = active?.hostIp ?: "",
                hostPort = active?.hostPort ?: 19095,
                hostName = active?.name ?: "",
                capturePerAppOnly = prefs.capturePerAppOnly,
                capturePackages = prefs.capturePackages,
                autoStartOnBoot = prefs.autoStartOnBoot,
            )
        }
        scope.launch {
            ensureCoreInitialized(null)
            initLocalReceiver()
            refreshCoreState()
            if (prefs.isPaired()) {
                refreshDesktopAll()
                startSseLoop()
            }
        }
    }

    @Synchronized
    fun ensureCoreInitialized(protector: ferrycore.SocketProtector?): Boolean {
        if (coreInitialized && protector == null) return true
        val dir = File(appContext.filesDir, "ferry_core").absolutePath
        return try {
            Ferrycore.init(dir, protector)
            coreInitialized = true
            true
        } catch (e: Exception) {
            _state.update { it.copy(lastError = e.message ?: "内核初始化失败") }
            false
        }
    }

    fun markVpnState(running: Boolean, mode: String, busy: Boolean = false, error: String = "") {
        _state.update {
            it.copy(
                vpnRunning = running,
                vpnMode = if (running) mode else "",
                vpnBusy = busy,
                lastError = error,
            )
        }
        scope.launch { refreshCoreState() }
    }

    suspend fun refreshCoreState(): Unit = withContext(Dispatchers.IO) {
        runCatching {
            val stObj = JSONObject(Ferrycore.statusJSON())
            val activeId = stObj.optString("active_profile_id")
            val enabledIds = mutableSetOf<String>()
            stObj.optJSONArray("enabled_profile_ids")?.let { arr ->
                for (i in 0 until arr.length()) enabledIds.add(arr.optString(i))
            }
            if (enabledIds.isEmpty() && activeId.isNotBlank()) enabledIds.add(activeId)

            val profsArr = stObj.optJSONArray("profiles") ?: JSONArray()
            val profs = buildList {
                for (i in 0 until profsArr.length()) {
                    val o = profsArr.getJSONObject(i)
                    val id = o.optString("id")
                    add(
                        ProfileSummary(
                            id = id,
                            name = o.optString("name"),
                            type = o.optString("type", "remote"),
                            url = o.optString("url"),
                            prefix = o.optString("prefix"),
                            updatedAt = o.optLong("updated_at"),
                            upload = o.optLong("upload"),
                            download = o.optLong("download"),
                            total = o.optLong("total"),
                            enabled = id in enabledIds,
                            isPrimary = id == activeId,
                        )
                    )
                }
            }

            val cGroupsArr = stObj.optJSONArray("custom_groups") ?: JSONArray()
            val cGroups = buildList {
                for (i in 0 until cGroupsArr.length()) {
                    val o = cGroupsArr.getJSONObject(i)
                    add(
                        CustomGroupItem(
                            id = o.optString("id"),
                            name = o.optString("name"),
                            type = o.optString("type", "select"),
                            enabled = o.optBoolean("enabled", true),
                            filter = o.optString("filter"),
                            exclude = o.optString("exclude"),
                            includeDirect = o.optBoolean("include_direct", false),
                        )
                    )
                }
            }

            val cRoutesArr = stObj.optJSONArray("custom_routes") ?: JSONArray()
            val cRoutes = buildList {
                for (i in 0 until cRoutesArr.length()) {
                    val o = cRoutesArr.getJSONObject(i)
                    add(
                        RouteRuleItem(
                            id = o.optString("id"),
                            enabled = o.optBoolean("enabled", true),
                            type = o.optString("type", "DOMAIN-SUFFIX"),
                            value = o.optString("value"),
                            target = o.optString("target", "PROXY"),
                            note = o.optString("note"),
                        )
                    )
                }
            }

            val svcObj = JSONObject(Ferrycore.servicePresetsJSON())
            val svcMap = svcObj.optJSONObject("service_routes") ?: JSONObject()
            val svcArr = svcObj.optJSONArray("presets") ?: JSONArray()
            val svcs = buildList {
                for (i in 0 until svcArr.length()) {
                    val o = svcArr.getJSONObject(i)
                    val id = o.optString("id")
                    add(
                        ServicePresetItem(
                            id = id,
                            name = o.optString("name"),
                            category = o.optString("category"),
                            desc = o.optString("desc"),
                            target = svcMap.optString(id, ""),
                        )
                    )
                }
            }

            val grpObj = JSONObject(Ferrycore.groupsJSON())
            val grpsArr = grpObj.optJSONArray("groups") ?: JSONArray()
            val grps = buildList {
                for (i in 0 until grpsArr.length()) {
                    val g = grpsArr.getJSONObject(i)
                    val nArr = g.optJSONArray("nodes") ?: JSONArray()
                    val nodes = buildList {
                        for (j in 0 until nArr.length()) {
                            val n = nArr.getJSONObject(j)
                            add(ProxyNodeItem(n.optString("name"), n.optString("type"), n.optInt("delay")))
                        }
                    }
                    add(
                        ProxyGroupItem(
                            name = g.optString("name"),
                            type = g.optString("type"),
                            now = g.optString("now"),
                            selectable = g.optBoolean("selectable", true),
                            nodes = nodes,
                        )
                    )
                }
            }

            _state.update { cur ->
                val activeGrp = cur.selectedGroupName.takeIf { sel -> grps.any { it.name == sel } }
                    ?: grps.firstOrNull { it.name.contains("选择") || it.name.equals("PROXY", true) }?.name
                    ?: grps.firstOrNull()?.name.orEmpty()
                cur.copy(
                    coreVersion = stObj.optString("core_version", cur.coreVersion),
                    vpnRunning = stObj.optBoolean("running", cur.vpnRunning),
                    vpnMode = stObj.optString("running_mode", cur.vpnMode),
                    mode = stObj.optString("mode", cur.mode),
                    routingPreset = stObj.optString("routing_preset", cur.routingPreset),
                    adblockEnabled = stObj.optBoolean("adblock_enabled", cur.adblockEnabled),
                    autoRegionGroups = stObj.optBoolean("auto_region_groups", cur.autoRegionGroups),
                    profiles = profs,
                    customGroups = cGroups,
                    customRoutes = cRoutes,
                    servicePresets = svcs,
                    groups = grps,
                    selectedGroupName = activeGrp,
                )
            }
        }
        Unit
    }

    fun selectGroupTab(name: String) {
        _state.update { it.copy(selectedGroupName = name) }
    }

    suspend fun setMode(mode: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.setMode(mode); refreshCoreState() }
    }

    suspend fun setRoutingPreset(preset: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.setRoutingPreset(preset); refreshCoreState() }
    }

    suspend fun setAdBlock(enabled: Boolean): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.setAdBlock(enabled); refreshCoreState() }
    }

    suspend fun setAutoRegionGroups(enabled: Boolean): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.setAutoRegionGroups(enabled); refreshCoreState() }
    }

    suspend fun selectNode(group: String, node: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.selectNode(group, node); refreshCoreState() }
    }

    suspend fun testGroupDelay(group: String): Result<Int> = withContext(Dispatchers.IO) {
        _state.update { it.copy(testingGroup = group) }
        try {
            val raw = Ferrycore.testGroupDelay(group, 4500)
            val obj = JSONObject(raw)
            refreshCoreState()
            Result.success(obj.length())
        } catch (e: Exception) {
            Result.failure(e)
        } finally {
            _state.update { it.copy(testingGroup = "") }
        }
    }

    // --- Subscriptions ---
    suspend fun addRemoteSubscription(name: String, url: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.addRemoteSubscription(name.ifBlank { "手机订阅" }, url.trim()); refreshCoreState() }
    }

    suspend fun importProfileYAML(name: String, yaml: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.importProfileYAML(name.ifBlank { "本地配置" }, yaml); refreshCoreState() }
    }

    suspend fun toggleProfileEnabled(id: String, enabled: Boolean): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.toggleProfileEnabled(id, enabled); refreshCoreState() }
    }

    suspend fun updateRemoteProfile(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.updateRemoteProfile(id); refreshCoreState() }
    }

    suspend fun deleteProfile(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.deleteProfile(id); refreshCoreState() }
    }

    suspend fun setActiveProfile(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.setActiveProfile(id); refreshCoreState() }
    }

    suspend fun updateProfileMeta(id: String, name: String, prefix: String, url: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.updateProfileMeta(id, name, prefix, url); refreshCoreState() }
    }

    // --- Local On-Device MITM Self-Capture ---
    suspend fun fetchLocalMitmStatus(): JSONObject = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            JSONObject(Ferrycore.localMitmStatusJSON())
        }.getOrElse { JSONObject() }
    }

    suspend fun fetchLocalMitmFlows(filter: String = ""): List<LocalFlowSummary> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            val obj = JSONObject(Ferrycore.localMitmFlowsJSON(filter))
            val arr = obj.optJSONArray("flows") ?: JSONArray()
            buildList {
                for (i in 0 until arr.length()) {
                    val o = arr.getJSONObject(i)
                    add(
                        LocalFlowSummary(
                            id = o.optString("id"),
                            seq = o.optLong("seq"),
                            startedAt = o.optLong("started_at"),
                            durationMs = o.optLong("duration_ms"),
                            scheme = o.optString("scheme", "http"),
                            method = o.optString("method", "GET"),
                            host = o.optString("host"),
                            path = o.optString("path", "/"),
                            url = o.optString("url"),
                            statusCode = o.optInt("status_code"),
                            contentType = o.optString("content_type"),
                            decrypted = o.optBoolean("decrypted"),
                            error = o.optString("error"),
                            reqSize = o.optInt("req_size"),
                            respSize = o.optInt("resp_size"),
                        )
                    )
                }
            }
        }.getOrDefault(emptyList())
    }

    suspend fun fetchLocalMitmFlowDetail(id: String): Result<LocalFlowDetail> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            val o = JSONObject(Ferrycore.localMitmFlowDetailJSON(id))
            fun jsonToMap(jo: JSONObject?): Map<String, String> {
                if (jo == null) return emptyMap()
                val m = linkedMapOf<String, String>()
                val it = jo.keys()
                while (it.hasNext()) {
                    val k = it.next()
                    m[k] = jo.optString(k)
                }
                return m
            }
            LocalFlowDetail(
                id = o.optString("id"),
                method = o.optString("method"),
                scheme = o.optString("scheme"),
                host = o.optString("host"),
                path = o.optString("path"),
                url = o.optString("url"),
                statusCode = o.optInt("status_code"),
                durationMs = o.optLong("duration_ms"),
                contentType = o.optString("content_type"),
                decrypted = o.optBoolean("decrypted"),
                error = o.optString("error"),
                reqHeaders = jsonToMap(o.optJSONObject("req_headers")),
                reqBody = o.optString("req_body"),
                respHeaders = jsonToMap(o.optJSONObject("resp_headers")),
                respBody = o.optString("resp_body"),
            )
        }
    }

    suspend fun clearLocalMitmFlows() = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.localMitmClearFlows() }
    }

    suspend fun setLocalMitmDecryptMode(mode: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.localMitmSetDecryptMode(mode) }
    }

    suspend fun getLocalMitmCACertPEM(): String = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.localMitmCACertPEM()
        }.getOrDefault("")
    }

    // --- Dual-Mode Cloud Sync (Unified + Isolated, WebDAV + S3/R2) ---
    private fun parseCloudSources(arr: JSONArray?): List<CloudRemoteSource> {
        if (arr == null) return emptyList()
        return buildList {
            for (i in 0 until arr.length()) {
                val o = arr.getJSONObject(i)
                val evArr = o.optJSONArray("events")
                val evs = buildList {
                    if (evArr != null) {
                        for (j in 0 until evArr.length()) {
                            val eo = evArr.getJSONObject(j)
                            add(
                                CloudSyncEventItem(
                                    rev = eo.optLong("rev"),
                                    timestamp = eo.optLong("timestamp"),
                                    deviceName = eo.optString("device_name"),
                                    summary = eo.optString("summary"),
                                )
                            )
                        }
                    }
                }
                add(
                    CloudRemoteSource(
                        sourceId = o.optString("source_id"),
                        kind = o.optString("kind", "device"),
                        name = o.optString("name"),
                        platform = o.optString("platform"),
                        mode = o.optString("mode"),
                        isSelf = o.optBoolean("is_self"),
                        rev = o.optLong("rev"),
                        updatedAt = o.optLong("updated_at"),
                        profiles = o.optInt("profiles"),
                        rules = o.optInt("rules"),
                        groups = o.optInt("groups"),
                        summary = o.optString("summary"),
                        events = evs,
                    )
                )
            }
        }
    }

    suspend fun loadCloudSyncStatus(): Result<CloudSyncStatusBundle> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            val root = JSONObject(Ferrycore.cloudSyncStatusJSON())
            val c = root.optJSONObject("config") ?: JSONObject()
            val cfg = CloudSyncConfigState(
                enabled = c.optBoolean("enabled"),
                mode = c.optString("mode", "isolated"),
                provider = c.optString("provider", "webdav"),
                deviceId = c.optString("device_id"),
                deviceName = c.optString("device_name").ifBlank { android.os.Build.MODEL ?: "Android" },
                endpoint = c.optString("endpoint"),
                bucket = c.optString("bucket"),
                region = c.optString("region", "auto"),
                prefix = c.optString("prefix", "ferry-sync"),
                accessKey = c.optString("access_key"),
                secretKey = c.optString("secret_key"),
                username = c.optString("username"),
                password = c.optString("password"),
                passphrase = c.optString("passphrase"),
                syncSelectedNodes = c.optBoolean("sync_selected_nodes"),
                lastSyncRev = c.optLong("last_sync_rev"),
                lastSyncAt = c.optLong("last_sync_at"),
                lastSyncError = c.optString("last_sync_error"),
            )
            val bArr = root.optJSONArray("backups") ?: JSONArray()
            val backups = buildList {
                for (i in 0 until bArr.length()) {
                    val bo = bArr.getJSONObject(i)
                    add(
                        CloudBackupItem(
                            name = bo.optString("name"),
                            createdAt = bo.optLong("created_at"),
                            size = bo.optLong("size"),
                            profiles = bo.optInt("profiles"),
                            rules = bo.optInt("rules"),
                            groups = bo.optInt("groups"),
                        )
                    )
                }
            }
            CloudSyncStatusBundle(cfg, parseCloudSources(root.optJSONArray("sources")), backups)
        }
    }

    suspend fun saveCloudSyncConfig(cfg: CloudSyncConfigState): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            val jo = JSONObject().apply {
                put("enabled", cfg.enabled)
                put("mode", cfg.mode)
                put("provider", cfg.provider)
                put("device_id", cfg.deviceId)
                put("device_name", cfg.deviceName)
                put("endpoint", cfg.endpoint.trim())
                put("bucket", cfg.bucket.trim())
                put("region", cfg.region.trim().ifBlank { "auto" })
                put("prefix", cfg.prefix.trim().ifBlank { "ferry-sync" })
                put("access_key", cfg.accessKey.trim())
                put("secret_key", cfg.secretKey.trim())
                put("username", cfg.username.trim())
                put("password", cfg.password)
                put("passphrase", cfg.passphrase)
                put("sync_selected_nodes", cfg.syncSelectedNodes)
            }
            Ferrycore.cloudSyncUpdateConfig(jo.toString())
            Unit
        }
    }

    suspend fun testCloudSync(): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.cloudSyncTest() }
    }

    suspend fun runCloudSyncNow(): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val summary = Ferrycore.cloudSyncNow()
            refreshCoreState()
            summary
        }
    }

    suspend fun refreshCloudSyncSources(): Result<List<CloudRemoteSource>> = withContext(Dispatchers.IO) {
        runCatching {
            val obj = JSONObject(Ferrycore.cloudSyncSourcesJSON())
            parseCloudSources(obj.optJSONArray("sources"))
        }
    }

    suspend fun previewCloudSyncPull(sourceId: String): Result<CloudPullPreview> = withContext(Dispatchers.IO) {
        runCatching {
            val o = JSONObject(Ferrycore.cloudSyncPreviewPull(sourceId))
            CloudPullPreview(
                sourceId = o.optString("source_id", sourceId),
                sourceName = o.optString("source_name", sourceId),
                remoteProfiles = o.optInt("remote_profiles"),
                remoteRules = o.optInt("remote_rules"),
                remoteGroups = o.optInt("remote_groups"),
                remoteServices = o.optInt("remote_services"),
                localProfiles = o.optInt("local_profiles"),
                localRules = o.optInt("local_rules"),
                localGroups = o.optInt("local_groups"),
                localOnlyProfiles = o.optInt("local_only_profs"),
                localOnlyRules = o.optInt("local_only_rules"),
                localOnlyGroups = o.optInt("local_only_groups"),
            )
        }
    }

    suspend fun applyCloudSyncPull(sourceId: String, strategy: String): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val msg = Ferrycore.cloudSyncPullApply(sourceId, strategy)
            refreshCoreState()
            msg
        }
    }

    suspend fun restoreCloudSyncBackup(name: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.cloudSyncRestoreBackup(name)
            refreshCoreState()
        }
    }

    // --- Custom Groups ---
    suspend fun upsertCustomGroup(
        id: String = "",
        name: String,
        type: String,
        filter: String,
        exclude: String = "",
        includeDirect: Boolean = false,
        enabled: Boolean = true,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val json = JSONObject().apply {
                if (id.isNotBlank()) put("id", id)
                put("name", name.trim())
                put("type", type)
                put("enabled", enabled)
                put("filter", filter.trim())
                put("exclude", exclude.trim())
                put("include_direct", includeDirect)
            }.toString()
            Ferrycore.upsertCustomGroup(json)
            refreshCoreState()
        }
    }

    suspend fun deleteCustomGroup(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.deleteCustomGroup(id); refreshCoreState() }
    }

    // --- Custom Route Rules & Service Presets ---
    suspend fun upsertRouteRule(
        id: String = "",
        type: String,
        value: String,
        target: String,
        note: String = "",
        enabled: Boolean = true,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val json = JSONObject().apply {
                if (id.isNotBlank()) put("id", id)
                put("enabled", enabled)
                put("type", type)
                put("value", value.trim())
                put("target", target.trim())
                put("note", note.trim())
            }.toString()
            Ferrycore.upsertRouteRule(json)
            refreshCoreState()
        }
    }

    suspend fun toggleRouteRule(id: String, enabled: Boolean): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.toggleRouteRule(id, enabled); refreshCoreState() }
    }

    suspend fun deleteRouteRule(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.deleteRouteRule(id); refreshCoreState() }
    }

    suspend fun setServiceRoute(serviceId: String, target: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching { Ferrycore.setServiceRoute(serviceId, target); refreshCoreState() }
    }

    // --- Desktop Sync (Preview + Merge/Overwrite) ---
    suspend fun fetchSyncPreview(): Result<SyncPreviewInfo> = withContext(Dispatchers.IO) {
        if (!prefs.isPaired()) return@withContext Result.failure(IllegalStateException("请先扫码配对电脑端 Ferry"))
        _state.update { it.copy(syncingBundle = true) }
        try {
            ensureCoreInitialized(null)
            val bundle = connectClient.fetchSyncBundle(prefs.hostIp, prefs.hostPort, prefs.deviceToken)
            val prev = JSONObject(Ferrycore.previewDesktopSyncBundle(bundle))
            Result.success(
                SyncPreviewInfo(
                    rawBundle = bundle,
                    hostName = prev.optString("host_name", prefs.hostName),
                    remoteProfiles = prev.optInt("remote_profiles"),
                    remoteRules = prev.optInt("remote_rules"),
                    remoteGroups = prev.optInt("remote_groups"),
                    remoteServices = prev.optInt("remote_services"),
                    localProfiles = prev.optInt("local_profiles"),
                    localRules = prev.optInt("local_rules"),
                    localGroups = prev.optInt("local_groups"),
                    localOnlyProfiles = prev.optInt("local_only_profs"),
                    localOnlyRules = prev.optInt("local_only_rules"),
                    localOnlyGroups = prev.optInt("local_only_groups"),
                )
            )
        } catch (e: Exception) {
            Result.failure(e)
        } finally {
            _state.update { it.copy(syncingBundle = false) }
        }
    }

    suspend fun applySyncBundle(rawBundle: String, strategy: String = "merge"): Result<String> = withContext(Dispatchers.IO) {
        _state.update { it.copy(syncingBundle = true) }
        try {
            ensureCoreInitialized(null)
            val summary = Ferrycore.applyDesktopSyncBundle(rawBundle, strategy)
            refreshCoreState()
            Result.success(summary)
        } catch (e: Exception) {
            Result.failure(e)
        } finally {
            _state.update { it.copy(syncingBundle = false) }
        }
    }

    suspend fun syncDesktopConfigBundle(strategy: String = "merge"): Result<String> = withContext(Dispatchers.IO) {
        if (!prefs.isPaired()) return@withContext Result.failure(IllegalStateException("请先扫码配对电脑端 Ferry"))
        _state.update { it.copy(syncingBundle = true) }
        try {
            ensureCoreInitialized(null)
            val bundle = connectClient.fetchSyncBundle(prefs.hostIp, prefs.hostPort, prefs.deviceToken)
            val summary = Ferrycore.applyDesktopSyncBundle(bundle, strategy)
            refreshCoreState()
            Result.success(summary)
        } catch (e: Exception) {
            Result.failure(e)
        } finally {
            _state.update { it.copy(syncingBundle = false) }
        }
    }

    // --- Desktop Pairing & Multi-Peer Interconnect ---
    fun setLocalDeviceName(name: String) {
        val clean = name.trim()
        if (clean.isEmpty()) return
        prefs.localDeviceName = clean
        _state.update { it.copy(localDeviceName = clean) }
        scope.launch { applyLocalReceiverConfig() }
    }

    suspend fun scanNearbyPeers(): List<NearbyLanPeer> = withContext(Dispatchers.IO) {
        _state.update { it.copy(scanningNearby = true) }
        val merged = LinkedHashMap<String, NearbyLanPeer>()
        val selfId = _state.value.receiver.selfId
        val selfIps = _state.value.receiver.lanIps.toSet()

        // 1. Prefer Go embedded discovery (shares UDP :19096 socket cleanly)
        if (_state.value.receiver.running) {
            runCatching {
                val arr = JSONArray(Ferrycore.connectDiscoverJSON())
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    val id = o.optString("id")
                    val ip = o.optString("ip")
                    val port = o.optInt("port", 19095)
                    if (ip.isBlank() || (selfId.isNotBlank() && id == selfId) || ip in selfIps) continue
                    merged[id.ifBlank { "$ip:$port" }] = NearbyLanPeer(
                        id = id.ifBlank { "lan-$ip" },
                        name = o.optString("name").ifBlank { ip },
                        platform = o.optString("platform").ifBlank { "Ferry" },
                        ip = ip,
                        port = port,
                        visibility = o.optString("visibility", "nearby"),
                    )
                }
            }
        }
        // 2. Supplement with Kotlin ephemeral UDP probe (especially when receiver is off)
        runCatching {
            for (p in LanDiscovery.scanNearby()) {
                if ((selfId.isNotBlank() && p.id == selfId) || p.ip in selfIps) continue
                merged.putIfAbsent(p.id, p)
            }
        }
        val list = merged.values.sortedBy { it.name.lowercase() }
        _state.update { it.copy(nearbyPeers = list, scanningNearby = false) }
        list
    }

    // --- Embedded Go LAN Receiver (Android <-> Android & PC -> Android) ---
    private fun localReceiveSaveDir(): String {
        val dir = File(appContext.filesDir, "received_files")
        dir.mkdirs()
        return dir.absolutePath
    }

    private fun updateMulticastLock(acquire: Boolean) {
        runCatching {
            if (acquire) {
                if (multicastLock == null) {
                    val wm = appContext.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
                    multicastLock = wm?.createMulticastLock("ferry_lan_discovery")?.apply {
                        setReferenceCounted(false)
                    }
                }
                if (multicastLock?.isHeld == false) multicastLock?.acquire()
            } else {
                if (multicastLock?.isHeld == true) multicastLock?.release()
            }
        }
    }

    private fun initLocalReceiver() {
        runCatching {
            Ferrycore.setConnectEventListener(object : ConnectEventListener {
                override fun onConnectEvent(eventJSON: String?) {
                    scope.launch { refreshLocalReceiverState() }
                }
            })
        }
        applyLocalReceiverConfig()
    }

    fun ensureLocalReceiverActiveFromService() {
        scope.launch {
            ensureCoreInitialized(null)
            if (prefs.receiverEnabled && !_state.value.receiver.running) {
                applyLocalReceiverConfig()
            }
        }
    }

    fun markKeepAliveRunning(running: Boolean) {
        _state.update { it.copy(receiver = it.receiver.copy(keepAliveRunning = running)) }
    }

    fun setReceiverKeepAlive(enabled: Boolean) {
        prefs.receiverKeepAlive = enabled
        _state.update { it.copy(receiver = it.receiver.copy(keepAlive = enabled)) }
        scope.launch { syncKeepAliveService() }
    }

    private fun syncKeepAliveService() {
        val rx = _state.value.receiver
        if (prefs.receiverEnabled && prefs.receiverKeepAlive && rx.running) {
            FerryConnectService.start(
                context = appContext,
                ip = rx.lanIps.firstOrNull().orEmpty(),
                port = rx.port,
                vis = rx.visibility,
                pin = rx.pairPin,
            )
        } else {
            FerryConnectService.stop(appContext)
        }
    }

    fun applyLocalReceiverConfig() {
        if (!coreInitialized) return
        val enabled = prefs.receiverEnabled
        val vis = prefs.receiverVisibility
        // Acquire MulticastLock ONLY when nearby UDP discovery is actually enabled (saves Wi-Fi wakes)
        updateMulticastLock(enabled && vis == "nearby")
        runCatching {
            val raw = Ferrycore.configureConnect(
                enabled,
                prefs.localDeviceName,
                vis,
                prefs.receiverMode,
                localReceiveSaveDir(),
                19095,
            )
            parseAndApplyReceiverStatus(raw)
        }.onFailure { err ->
            _state.update { it.copy(receiver = it.receiver.copy(running = false, lastError = err.message ?: "启动接收端失败")) }
        }
        refreshLocalReceiverState()
        syncKeepAliveService()
    }

    fun setReceiverEnabled(enabled: Boolean) {
        prefs.receiverEnabled = enabled
        scope.launch { applyLocalReceiverConfig() }
    }

    fun setReceiverVisibility(vis: String) {
        prefs.receiverVisibility = vis
        scope.launch { applyLocalReceiverConfig() }
    }

    fun setReceiverMode(mode: String) {
        prefs.receiverMode = mode
        scope.launch { applyLocalReceiverConfig() }
    }

    suspend fun rotateReceiverPin(): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val raw = Ferrycore.connectRotatePIN()
            parseAndApplyReceiverStatus(raw)
            _state.value.receiver.pairPin
        }
    }

    fun refreshLocalReceiverState() {
        if (!coreInitialized) return
        runCatching { parseAndApplyReceiverStatus(Ferrycore.connectStatusJSON()) }
        runCatching {
            val arr = JSONArray(Ferrycore.connectPendingOffersJSON())
            val offers = buildList {
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    val fArr = o.optJSONArray("files") ?: JSONArray()
                    val files = buildList {
                        for (j in 0 until fArr.length()) {
                            val fo = fArr.optJSONObject(j) ?: continue
                            add(
                                LocalOfferFile(
                                    id = fo.optString("id"),
                                    name = fo.optString("name"),
                                    size = fo.optLong("size"),
                                    mimeType = fo.optString("mime_type"),
                                )
                            )
                        }
                    }
                    add(
                        LocalPendingOffer(
                            id = o.optString("id"),
                            files = files,
                            totalSize = o.optLong("total_size"),
                            fromDeviceId = o.optString("from_device_id"),
                            fromDeviceName = o.optString("from_device_name", "附近设备"),
                            fromPlatform = o.optString("from_platform"),
                            fromIp = o.optString("from_ip"),
                            fromGroupName = o.optString("from_group_name"),
                            inGroup = o.optBoolean("in_group", false),
                            firstContact = o.optBoolean("first_contact", false),
                            encrypted = o.optBoolean("encrypted", false),
                            createdAt = o.optLong("created_at"),
                        )
                    )
                }
            }
            _state.update { it.copy(localPendingOffers = offers) }
            val top = offers.firstOrNull()
            if (top == null) {
                lastNotifiedOfferId = ""
                FerryConnectService.cancelOfferAlert(appContext)
            } else if (top.id != lastNotifiedOfferId) {
                lastNotifiedOfferId = top.id
                FerryConnectService.notifyPendingOffer(appContext, top, offers.size)
            }
        }
        runCatching {
            val arr = JSONArray(Ferrycore.connectFilesJSON())
            val files = buildList {
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    add(
                        LocalReceivedFile(
                            id = o.optString("id"),
                            name = o.optString("name"),
                            size = o.optLong("size"),
                            mimeType = o.optString("mime_type"),
                            storedPath = o.optString("stored_path"),
                            fromDeviceName = o.optString("from_device_name", "设备"),
                            fromPublic = o.optBoolean("from_public", false),
                            encrypted = o.optBoolean("encrypted", false),
                            createdAt = o.optLong("created_at"),
                        )
                    )
                }
            }
            _state.update { it.copy(localReceivedFiles = files) }
        }
    }

    private fun parseAndApplyReceiverStatus(raw: String) {
        val o = runCatching { JSONObject(raw) }.getOrNull() ?: return
        val ipsArr = o.optJSONArray("lan_ips") ?: JSONArray()
        val ips = buildList {
            for (i in 0 until ipsArr.length()) {
                val ip = ipsArr.optString(i)
                if (ip.isNotBlank()) add(ip)
            }
        }
        val devsArr = o.optJSONArray("devices") ?: JSONArray()
        _state.update {
            it.copy(
                receiver = LocalReceiverState(
                    enabled = o.optBoolean("enabled", prefs.receiverEnabled),
                    running = o.optBoolean("running", false),
                    keepAlive = prefs.receiverKeepAlive,
                    keepAliveRunning = it.receiver.keepAliveRunning,
                    selfId = o.optString("self_id"),
                    port = o.optInt("port", 19095),
                    deviceName = o.optString("device_name", prefs.localDeviceName),
                    visibility = o.optString("visibility", prefs.receiverVisibility),
                    receiveMode = o.optString("receive_mode", prefs.receiverMode),
                    pairPin = o.optString("pair_pin"),
                    lanIps = ips,
                    pairedDeviceCount = devsArr.length(),
                    onlineDeviceCount = o.optInt("online_count", 0),
                    lastError = o.optString("last_error"),
                )
            )
        }
    }

    suspend fun acceptLocalOffer(
        offerId: String,
        passcode: String = "",
        trustDevice: Boolean = false,
        trustGroup: Boolean = false,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.connectAcceptOffer(offerId, passcode.trim(), trustDevice, trustGroup)
            refreshLocalReceiverState()
        }
    }

    suspend fun rejectLocalOffer(offerId: String, ignoreSender: Boolean = false): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.connectRejectOffer(offerId, ignoreSender)
            refreshLocalReceiverState()
        }
    }

    suspend fun deleteLocalReceivedFile(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.connectDeleteFile(id, true)
            refreshLocalReceiverState()
        }
    }

    suspend fun pairWithDesktop(ip: String, port: Int, pin: String = "", token: String = ""): Result<String> {
        return try {
            val res = connectClient.pair(
                ip = ip,
                port = port,
                pin = pin,
                token = token,
                customName = prefs.localDeviceName,
                fingerprint = prefs.localFingerprint,
            )
            val info = runCatching { connectClient.fetchInfo(res.hostIp, res.hostPort, res.deviceToken) }.getOrNull()
            val entry = PairedHost(
                id = res.hostId,
                name = info?.hostName?.ifBlank { null } ?: res.hostName.ifBlank { res.hostIp },
                hostIp = res.hostIp,
                hostPort = res.hostPort,
                deviceToken = res.deviceToken,
                groupId = info?.groupId ?: res.groupId,
                groupName = info?.groupName ?: res.groupName,
                isPersonal = info?.isPersonal ?: (res.groupId == "personal"),
                clipboardEnabled = info?.clipboardEnabled ?: res.clipboardEnabled,
            )
            val updated = prefs.loadPairedHosts()
                .filterNot { it.id == entry.id || (it.hostIp == entry.hostIp && it.hostPort == entry.hostPort) }
                .toMutableList()
            updated.add(0, entry)
            prefs.savePairedHosts(updated)
            prefs.syncActiveHostMirror(entry)
            if (info != null) {
                prefs.mitmPort = info.mitmPort
                prefs.proxyPort = info.proxyPort
            }
            _state.update {
                it.copy(
                    pairedHosts = updated,
                    activeHostId = entry.id,
                    paired = true,
                    hostIp = entry.hostIp,
                    hostPort = entry.hostPort,
                    hostName = entry.name,
                    desktopOnline = info != null,
                    desktopInfo = info,
                )
            }
            refreshDesktopAll()
            startSseLoop()
            Result.success("${entry.name} (${entry.groupName})")
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    fun selectPairedHost(hostId: String) {
        val hosts = prefs.loadPairedHosts()
        val hit = hosts.firstOrNull { it.id == hostId } ?: return
        stopSse()
        prefs.syncActiveHostMirror(hit)
        _state.update {
            it.copy(
                activeHostId = hit.id,
                paired = true,
                hostIp = hit.hostIp,
                hostPort = hit.hostPort,
                hostName = hit.name,
                desktopOnline = false,
                desktopInfo = null,
                clipboardItems = emptyList(),
                sharedFiles = emptyList(),
            )
        }
        scope.launch {
            refreshDesktopAll()
            startSseLoop()
        }
    }

    fun removePairedHost(hostId: String) {
        val remaining = prefs.loadPairedHosts().filterNot { it.id == hostId }
        prefs.savePairedHosts(remaining)
        val next = remaining.firstOrNull()
        stopSse()
        prefs.syncActiveHostMirror(next)
        _state.update {
            it.copy(
                pairedHosts = remaining,
                activeHostId = next?.id ?: "",
                paired = next != null,
                hostIp = next?.hostIp ?: "",
                hostPort = next?.hostPort ?: 19095,
                hostName = next?.name ?: "",
                desktopOnline = false,
                desktopInfo = null,
                clipboardItems = emptyList(),
                sharedFiles = emptyList(),
            )
        }
        if (next != null) {
            scope.launch {
                refreshDesktopAll()
                startSseLoop()
            }
        }
    }

    fun unpairDesktop() {
        val curId = _state.value.activeHostId
        if (curId.isNotBlank()) {
            removePairedHost(curId)
            return
        }
        stopSse()
        prefs.clearPairing()
        _state.update {
            it.copy(
                paired = false,
                hostIp = "",
                hostName = "",
                desktopOnline = false,
                desktopInfo = null,
                clipboardItems = emptyList(),
                sharedFiles = emptyList(),
            )
        }
    }

    suspend fun refreshDesktopAll() {
        if (!prefs.isPaired()) return
        val ip = prefs.hostIp
        val port = prefs.hostPort
        val tok = prefs.deviceToken
        try {
            val info = connectClient.fetchInfo(ip, port, tok)
            prefs.hostName = info.hostName
            prefs.mitmPort = info.mitmPort
            prefs.proxyPort = info.proxyPort
            // Sync latest group/clipboard flags back to pairedHosts list
            val hosts = prefs.loadPairedHosts().map { h ->
                if (h.id == prefs.activeHostId || (h.hostIp == ip && h.hostPort == port)) {
                    h.copy(
                        name = info.hostName,
                        groupId = info.groupId,
                        groupName = info.groupName,
                        isPersonal = info.isPersonal,
                        clipboardEnabled = info.clipboardEnabled,
                    )
                } else h
            }
            prefs.savePairedHosts(hosts)

            val clips = if (info.clipboardEnabled) {
                runCatching { connectClient.fetchClipboard(ip, port, tok) }.getOrDefault(emptyList())
            } else emptyList()
            val files = runCatching { connectClient.fetchFiles(ip, port, tok) }.getOrDefault(emptyList())
            _state.update {
                it.copy(
                    pairedHosts = hosts,
                    paired = true,
                    hostName = info.hostName,
                    desktopOnline = true,
                    desktopInfo = info,
                    clipboardItems = clips,
                    sharedFiles = files,
                )
            }
        } catch (_: Exception) {
            _state.update { it.copy(desktopOnline = false) }
        }
    }

    suspend fun pushClipboardToDesktop(content: String): Result<Unit> {
        if (!prefs.isPaired()) return Result.failure(IllegalStateException("请先配对设备"))
        return runCatching {
            connectClient.pushClipboard(prefs.hostIp, prefs.hostPort, prefs.deviceToken, content)
            refreshDesktopAll()
        }
    }

    /**
     * Two-phase Offer/Accept batch transfer to ANY target (paired computer OR nearby LAN peer),
     * with optional FRY1 AES-256-GCM encryption + passcode.
     */
    suspend fun sendUrisToPeer(
        targetIp: String,
        targetPort: Int,
        deviceToken: String?,
        uris: List<Uri>,
        encrypted: Boolean = false,
        passcode: String = "",
    ): Result<Int> {
        val resolver = appContext.contentResolver
        val items = uris.map { uri ->
            var name = "file_${System.currentTimeMillis()}"
            var size = -1L
            resolver.query(uri, null, null, null, null)?.use { c ->
                val ni = c.getColumnIndex(android.provider.OpenableColumns.DISPLAY_NAME)
                val si = c.getColumnIndex(android.provider.OpenableColumns.SIZE)
                if (c.moveToFirst()) {
                    if (ni >= 0) c.getString(ni)?.takeIf { it.isNotBlank() }?.let { name = it }
                    if (si >= 0) size = c.getLong(si)
                }
            }
            val mime = resolver.getType(uri) ?: "application/octet-stream"
            OfferLocalItem(
                name = name,
                size = size,
                mimeType = mime,
                openStream = { resolver.openInputStream(uri) ?: throw java.io.IOException("无法读取 $name") },
            )
        }
        return sendItemsToPeer(targetIp, targetPort, deviceToken, items, encrypted, passcode).map { items.size }
    }

    suspend fun sendLocalFileToPeer(
        targetIp: String,
        targetPort: Int,
        deviceToken: String?,
        file: File,
        displayName: String = file.name,
        mimeType: String = "application/vnd.android.package-archive",
        encrypted: Boolean = false,
        passcode: String = "",
    ): Result<Unit> {
        val item = OfferLocalItem(
            name = displayName,
            size = file.length(),
            mimeType = mimeType,
            openStream = { file.inputStream() },
        )
        return sendItemsToPeer(targetIp, targetPort, deviceToken, listOf(item), encrypted, passcode)
    }

    private suspend fun sendItemsToPeer(
        targetIp: String,
        targetPort: Int,
        deviceToken: String?,
        items: List<OfferLocalItem>,
        encrypted: Boolean,
        passcode: String,
    ): Result<Unit> {
        return try {
            _state.update { it.copy(uploadProgress = 0f, uploadLabel = "正在请求确认...") }
            connectClient.sendBatchOffer(
                ip = targetIp,
                port = targetPort,
                deviceToken = deviceToken,
                senderId = prefs.localFingerprint,
                senderName = prefs.localDeviceName,
                items = items,
                encrypted = encrypted,
                passcode = passcode,
                onStatus = { st -> _state.update { it.copy(uploadLabel = st) } },
                onProgress = { p -> _state.update { it.copy(uploadProgress = p) } },
            )
            if (prefs.isPaired() && targetIp == prefs.hostIp && targetPort == prefs.hostPort) {
                refreshDesktopAll()
            }
            Result.success(Unit)
        } catch (e: Exception) {
            Result.failure(e)
        } finally {
            _state.update { it.copy(uploadProgress = null, uploadLabel = "") }
        }
    }

    suspend fun uploadUrisToDesktop(uris: List<Uri>): Result<Int> {
        if (!prefs.isPaired()) return Result.failure(IllegalStateException("请先配对电脑"))
        return sendUrisToPeer(prefs.hostIp, prefs.hostPort, prefs.deviceToken, uris)
    }

    suspend fun uploadFileToDesktop(
        file: File,
        displayName: String = file.name,
        mimeType: String = "application/vnd.android.package-archive",
    ): Result<Unit> {
        if (!prefs.isPaired()) return Result.failure(IllegalStateException("请先在「互联」页配对电脑"))
        return sendLocalFileToPeer(prefs.hostIp, prefs.hostPort, prefs.deviceToken, file, displayName, mimeType)
    }

    fun setAutoStartOnBoot(enabled: Boolean) {
        prefs.autoStartOnBoot = enabled
        _state.update { it.copy(autoStartOnBoot = enabled) }
    }

    fun ensureInstalledAppsLoaded() {
        if (appsLoaded) return
        appsLoaded = true
        scope.launch {
            val loaded = runCatching {
                val pm = appContext.packageManager
                val myPkg = appContext.packageName
                @Suppress("DEPRECATION")
                pm.getInstalledApplications(PackageManager.GET_META_DATA)
                    .filter { app ->
                        app.packageName != myPkg &&
                            ((app.flags and ApplicationInfo.FLAG_SYSTEM) == 0 ||
                                pm.getLaunchIntentForPackage(app.packageName) != null)
                    }
                    .map { app ->
                        val lbl = runCatching { pm.getApplicationLabel(app).toString() }.getOrDefault(app.packageName)
                        val bmp = runCatching { drawableToBitmap(pm.getApplicationIcon(app)) }.getOrNull()
                        InstalledAppEntry(app.packageName, lbl, bmp)
                    }
                    .sortedBy { it.label.lowercase() }
            }.getOrDefault(emptyList())
            _installedApps.value = loaded
            if (loaded.isEmpty()) appsLoaded = false
        }
    }

    private fun drawableToBitmap(drawable: Drawable): ImageBitmap {
        val w = drawable.intrinsicWidth.coerceIn(48, 84)
        val h = drawable.intrinsicHeight.coerceIn(48, 84)
        val bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bmp)
        drawable.setBounds(0, 0, canvas.width, canvas.height)
        drawable.draw(canvas)
        return bmp.asImageBitmap()
    }

    fun setCapturePerAppOnly(perApp: Boolean) {
        prefs.capturePerAppOnly = perApp
        _state.update { it.copy(capturePerAppOnly = perApp) }
    }

    fun toggleCapturePackage(pkg: String) {
        val next = prefs.capturePackages.toMutableSet()
        if (!next.add(pkg)) next.remove(pkg)
        prefs.capturePackages = next
        _state.update { it.copy(capturePackages = next) }
    }

    fun copyToAndroidClipboard(text: String) {
        val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return
        cm.setPrimaryClip(ClipData.newPlainText("Ferry", text))
    }

    fun readAndroidClipboard(): String {
        val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return ""
        val item = cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0) ?: return ""
        return item.coerceToText(appContext)?.toString().orEmpty()
    }

    private fun startSseLoop() {
        stopSse()
        if (!prefs.isPaired()) return
        val ip = prefs.hostIp
        val port = prefs.hostPort
        val tok = prefs.deviceToken
        sseCall = connectClient.openEventStream(
            ip = ip,
            port = port,
            token = tok,
            onEvent = { type ->
                if (type in setOf("clipboard", "clipboard_cleared", "file_added", "file_deleted", "device_updated", "status_changed")) {
                    scope.launch { refreshDesktopAll() }
                }
            },
            onClosed = {
                scope.launch {
                    delay(5000)
                    if (prefs.isPaired() && sseCall == null) {
                        startSseLoop()
                    }
                }
            },
        )
    }

    private fun stopSse() {
        sseCall?.cancel()
        sseCall = null
    }
}
