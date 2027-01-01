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
import androidx.core.content.FileProvider
import com.plinthlab.ferry.PairedHost
import com.plinthlab.ferry.expand.TextExpandEngine
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import com.plinthlab.ferry.connect.ChatMessageEntry
import com.plinthlab.ferry.clipboard.ClipboardSyncStatus
import com.plinthlab.ferry.clipboard.ShizukuClipboardManager
import com.plinthlab.ferry.clipboard.ShizukuState
import com.plinthlab.ferry.connect.ClipboardEntry
import com.plinthlab.ferry.connect.parseChatMessagesArray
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
    val profileName: String = "",
    val isPrimarySub: Boolean = false,
)

data class ProxyGroupItem(
    val name: String,
    val type: String,
    val now: String,
    val resolvedNow: String = "",
    val selectable: Boolean,
    val isMain: Boolean = false,
    val nodes: List<ProxyNodeItem>,
)

data class LocalGroupSummary(
    val id: String,
    val name: String,
    val note: String = "",
    val isPersonal: Boolean = false,
    val clipboardEnabled: Boolean = false,
    val autoAcceptFiles: Boolean = false,
    val allowConfigSync: Boolean = false,
    val deviceCount: Int = 0,
    val onlineCount: Int = 0,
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

data class PinboardEntry(
    val id: String,
    val name: String,
    val color: String = "blue",
    val order: Int = 0,
    val sharedGroupId: String = "",
    val createdAt: Long = 0L,
)

data class QuickClipEntry(
    val id: String,
    val kind: String = "text", // "text" | "link" | "image" | "file"
    val title: String = "",
    val text: String = "",
    val keyword: String = "",
    val charCount: Int = 0,
    val imageId: String = "",
    val width: Int = 0,
    val height: Int = 0,
    val fileName: String = "",
    val fileSize: Long = 0L,
    val sourceApp: String = "",
    val sourceDevice: String = "",
    val pinboardId: String = "",
    val createdAt: Long = 0L,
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
    val defaultGroupName: String = "",
    val mainNow: String = "",
    val mainResolved: String = "",
    val allNodes: List<ProxyNodeItem> = emptyList(),
    val groups: List<ProxyGroupItem> = emptyList(),
    val selectedGroupName: String = "__ALL__",
    val localCaInstalled: Boolean = false,
    val testingGroup: String = "",
    val lastError: String = "",

    // Embedded Go LAN receiver (Android <-> Android & PC -> Android)
    val receiver: LocalReceiverState = LocalReceiverState(),
    val localPendingOffers: List<LocalPendingOffer> = emptyList(),
    val localReceivedFiles: List<LocalReceivedFile> = emptyList(),

    // Desktop pairing & multi-peer connect
    val localDeviceName: String = "",
    val pairedHosts: List<PairedHost> = emptyList(),
    val pairedHostOnlineMap: Map<String, Boolean> = emptyMap(),
    val activeHostId: String = "",
    val localGroups: List<LocalGroupSummary> = emptyList(),
    val activeChatGroupId: String = "personal",
    val chatMessages: List<ChatMessageEntry> = emptyList(),
    val groupLatestMessage: Map<String, ChatMessageEntry> = emptyMap(),
    val nearbyPeers: List<NearbyLanPeer> = emptyList(),
    val scanningNearby: Boolean = false,
    val paired: Boolean = false,
    val hostIp: String = "",
    val hostPort: Int = 19095,
    val hostName: String = "",
    val desktopOnline: Boolean = false,
    val desktopInfo: DesktopInfo? = null,
    val clipboardItems: List<ClipboardEntry> = emptyList(),
    val pinboards: List<PinboardEntry> = emptyList(),
    val quickPinned: List<QuickClipEntry> = emptyList(),
    val quickHistory: List<QuickClipEntry> = emptyList(),
    val sharedFiles: List<SharedFileEntry> = emptyList(),
    val syncingBundle: Boolean = false,
    val uploadProgress: Float? = null,
    val uploadLabel: String = "",

    // Per-app capture config
    val capturePerAppOnly: Boolean = true,
    val capturePackages: Set<String> = emptySet(),
    val autoStartOnBoot: Boolean = false,
    val clipboardSync: ClipboardSyncStatus = ClipboardSyncStatus(),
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
    @Volatile
    private var shizukuClipboard: ShizukuClipboardManager? = null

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
        initShizukuClipboard()
        registerWifiAutoHealCallback()
        scope.launch {
            ensureCoreInitialized(null)
            initLocalReceiver()
            refreshCoreState()
            refreshLocalCaStatus()
            if (prefs.isPaired()) {
                refreshDesktopAll()
                startSseLoop()
            }
            // Proactive LAN discovery + Wi-Fi IP drift self-healing for paired hosts
            scanNearbyPeers()
            refreshAllPairedHostsStatus()
            refreshChatMessages(_state.value.activeChatGroupId)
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
            val defaultGroup = grpObj.optString("default_group")
            val mainNow = grpObj.optString("main_now")
            val mainResolved = grpObj.optString("main_resolved")
            val allArr = grpObj.optJSONArray("all_nodes") ?: JSONArray()
            val allNodes = buildList {
                for (i in 0 until allArr.length()) {
                    val n = allArr.optJSONObject(i) ?: continue
                    add(
                        ProxyNodeItem(
                            name = n.optString("name"),
                            type = n.optString("type"),
                            delay = n.optInt("delay"),
                            profileName = n.optString("profile_name"),
                            isPrimarySub = n.optBoolean("is_primary_sub", false),
                        )
                    )
                }
            }
            val grpsArr = grpObj.optJSONArray("groups") ?: JSONArray()
            val grps = buildList {
                for (i in 0 until grpsArr.length()) {
                    val g = grpsArr.getJSONObject(i)
                    val nArr = g.optJSONArray("nodes") ?: JSONArray()
                    val nodes = buildList {
                        for (j in 0 until nArr.length()) {
                            val n = nArr.getJSONObject(j)
                            add(
                                ProxyNodeItem(
                                    name = n.optString("name"),
                                    type = n.optString("type"),
                                    delay = n.optInt("delay"),
                                    profileName = n.optString("profile_name"),
                                    isPrimarySub = n.optBoolean("is_primary_sub", false),
                                )
                            )
                        }
                    }
                    add(
                        ProxyGroupItem(
                            name = g.optString("name"),
                            type = g.optString("type"),
                            now = g.optString("now"),
                            resolvedNow = g.optString("resolved_now"),
                            selectable = g.optBoolean("selectable", true),
                            isMain = g.optBoolean("is_main", false),
                            nodes = nodes,
                        )
                    )
                }
            }

            _state.update { cur ->
                val activeGrp = when {
                    cur.selectedGroupName == "__ALL__" && allNodes.isNotEmpty() -> "__ALL__"
                    cur.selectedGroupName.isNotBlank() && grps.any { it.name == cur.selectedGroupName } -> cur.selectedGroupName
                    allNodes.isNotEmpty() -> "__ALL__"
                    else -> grps.firstOrNull { it.isMain }?.name
                        ?: grps.firstOrNull { it.name.contains("选择") || it.name.equals("PROXY", true) }?.name
                        ?: grps.firstOrNull()?.name.orEmpty()
                }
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
                    defaultGroupName = defaultGroup,
                    mainNow = mainNow,
                    mainResolved = mainResolved,
                    allNodes = allNodes,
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
            refreshQuickPanelState()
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
            refreshQuickPanelState()
            msg
        }
    }

    suspend fun restoreCloudSyncBackup(name: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.cloudSyncRestoreBackup(name)
            refreshCoreState()
            refreshQuickPanelState()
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
    suspend fun fetchSyncPreviewFromHost(host: PairedHost): Result<SyncPreviewInfo> = withContext(Dispatchers.IO) {
        _state.update { it.copy(syncingBundle = true) }
        try {
            ensureCoreInitialized(null)
            val bundle = connectClient.fetchSyncBundle(host.hostIp, host.hostPort, host.deviceToken)
            val prev = JSONObject(Ferrycore.previewDesktopSyncBundle(bundle))
            Result.success(
                SyncPreviewInfo(
                    rawBundle = bundle,
                    hostName = prev.optString("host_name", host.name),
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
        if (list.isNotEmpty()) {
            healPairedHostsWithNearbyPeers(list)
        }
        list
    }

    /**
     * Automatically heals Wi-Fi subnet IP drift for paired computers/devices:
     * matches discovered LAN peers by persistent peer ID OR by verifying our stored deviceToken via /m/api/info.
     */
    private suspend fun healPairedHostsWithNearbyPeers(peers: List<NearbyLanPeer>) {
        val currentHosts = prefs.loadPairedHosts().toMutableList()
        if (currentHosts.isEmpty()) return
        var anyChanged = false
        var activeHealed = false
        val onlineMap = _state.value.pairedHostOnlineMap.toMutableMap()

        for (i in currentHosts.indices) {
            val host = currentHosts[i]
            // Fast path: if LAN discovery already saw the EXACT same peer.id at a new IP/port,
            // probe that fresh LAN IP FIRST (<100ms) instead of waiting 6s for the stale subnet IP to time out!
            val directPeerMatch = peers.firstOrNull { p ->
                p.id.isNotBlank() && p.id == host.id && (p.ip != host.hostIp || p.port != host.hostPort)
            }
            if (directPeerMatch != null) {
                val freshInfo = runCatching {
                    connectClient.fetchInfo(directPeerMatch.ip, directPeerMatch.port, host.deviceToken)
                }.getOrNull()
                if (freshInfo != null) {
                    val migrated = host.copy(
                        id = freshInfo.hostId.ifBlank { directPeerMatch.id },
                        name = freshInfo.hostName.ifBlank { directPeerMatch.name },
                        hostIp = directPeerMatch.ip,
                        hostPort = directPeerMatch.port,
                        groupId = freshInfo.groupId,
                        groupName = freshInfo.groupName,
                        isPersonal = freshInfo.isPersonal,
                        clipboardEnabled = freshInfo.clipboardEnabled,
                        allowConfigSync = freshInfo.allowConfigSync,
                        groupIds = freshInfo.groupIds.ifEmpty { host.groupIds },
                        groupNames = freshInfo.groupNames.ifEmpty { host.groupNames },
                    )
                    val wasActive = (host.id == prefs.activeHostId || (host.hostIp == prefs.hostIp && host.hostPort == prefs.hostPort))
                    currentHosts[i] = migrated
                    onlineMap[migrated.id] = true
                    anyChanged = true
                    if (wasActive) {
                        prefs.syncActiveHostMirror(migrated)
                        activeHealed = true
                    }
                    continue
                }
            }

            // Otherwise check if current IP already responds
            val aliveNow = runCatching {
                connectClient.fetchInfo(host.hostIp, host.hostPort, host.deviceToken)
            }.getOrNull()
            if (aliveNow != null) {
                onlineMap[host.id] = true
                val newId = aliveNow.hostId.ifBlank { host.id }
                val updated = host.copy(
                    id = newId,
                    name = aliveNow.hostName.ifBlank { host.name },
                    groupId = aliveNow.groupId,
                    groupName = aliveNow.groupName,
                    isPersonal = aliveNow.isPersonal,
                    clipboardEnabled = aliveNow.clipboardEnabled,
                    allowConfigSync = aliveNow.allowConfigSync,
                    groupIds = aliveNow.groupIds.ifEmpty { host.groupIds },
                    groupNames = aliveNow.groupNames.ifEmpty { host.groupNames },
                )
                if (updated != host) {
                    if (host.id == prefs.activeHostId) {
                        prefs.activeHostId = updated.id
                        activeHealed = true
                    }
                    currentHosts[i] = updated
                    onlineMap[updated.id] = true
                    anyChanged = true
                }
                continue
            }

            // Current IP unreachable -> probe discovered LAN peers (prioritize ID or name match)
            onlineMap[host.id] = false
            val candidates = peers.sortedByDescending { p ->
                when {
                    p.id == host.id -> 3
                    host.name.contains(p.name, ignoreCase = true) || p.name.contains(host.name, ignoreCase = true) -> 2
                    else -> 1
                }
            }
            for (cand in candidates) {
                val info = runCatching {
                    connectClient.fetchInfo(cand.ip, cand.port, host.deviceToken)
                }.getOrNull() ?: continue
                val newId = info.hostId.ifBlank { cand.id.ifBlank { host.id } }
                val migrated = host.copy(
                    id = newId,
                    name = info.hostName.ifBlank { cand.name },
                    hostIp = cand.ip,
                    hostPort = cand.port,
                    groupId = info.groupId,
                    groupName = info.groupName,
                    isPersonal = info.isPersonal,
                    clipboardEnabled = info.clipboardEnabled,
                    allowConfigSync = info.allowConfigSync,
                    groupIds = info.groupIds.ifEmpty { host.groupIds },
                    groupNames = info.groupNames.ifEmpty { host.groupNames },
                )
                val wasActive = (host.id == prefs.activeHostId || (host.hostIp == prefs.hostIp && host.hostPort == prefs.hostPort))
                currentHosts[i] = migrated
                onlineMap[migrated.id] = true
                anyChanged = true
                if (wasActive) {
                    prefs.syncActiveHostMirror(migrated)
                    activeHealed = true
                }
                break
            }
        }

        if (anyChanged) {
            prefs.savePairedHosts(currentHosts)
            val active = currentHosts.firstOrNull { it.id == prefs.activeHostId } ?: currentHosts.firstOrNull()
            if (active != null && activeHealed) prefs.syncActiveHostMirror(active)
            _state.update {
                it.copy(
                    pairedHosts = currentHosts,
                    pairedHostOnlineMap = onlineMap,
                    activeHostId = active?.id ?: "",
                    hostIp = active?.hostIp ?: it.hostIp,
                    hostPort = active?.hostPort ?: it.hostPort,
                    hostName = active?.name ?: it.hostName,
                    desktopOnline = active?.let { h -> onlineMap[h.id] == true } ?: it.desktopOnline,
                )
            }
            if (activeHealed) {
                refreshDesktopAll()
                startSseLoop()
            }
        } else {
            _state.update { it.copy(pairedHostOnlineMap = onlineMap) }
        }
    }

    suspend fun refreshAllPairedHostsStatus() = withContext(Dispatchers.IO) {
        val hosts = prefs.loadPairedHosts()
        if (hosts.isEmpty()) return@withContext
        val onlineMap = _state.value.pairedHostOnlineMap.toMutableMap()
        val updatedHosts = hosts.toMutableList()
        var changed = false
        for (i in hosts.indices) {
            val h = hosts[i]
            val info = runCatching { connectClient.fetchInfo(h.hostIp, h.hostPort, h.deviceToken) }.getOrNull()
            onlineMap[h.id] = info != null
            if (info != null) {
                val u = h.copy(
                    id = info.hostId.ifBlank { h.id },
                    name = info.hostName.ifBlank { h.name },
                    groupId = info.groupId,
                    groupName = info.groupName,
                    isPersonal = info.isPersonal,
                    clipboardEnabled = info.clipboardEnabled,
                    allowConfigSync = info.allowConfigSync,
                    groupIds = info.groupIds.ifEmpty { h.groupIds },
                    groupNames = info.groupNames.ifEmpty { h.groupNames },
                )
                if (u != h) {
                    if (h.id == prefs.activeHostId) prefs.syncActiveHostMirror(u)
                    updatedHosts[i] = u
                    onlineMap[u.id] = true
                    changed = true
                }
            }
        }
        if (changed) prefs.savePairedHosts(updatedHosts)
        val activeId = prefs.activeHostId
        _state.update {
            it.copy(
                pairedHosts = updatedHosts,
                pairedHostOnlineMap = onlineMap,
                activeHostId = activeId.ifBlank { updatedHosts.firstOrNull()?.id.orEmpty() },
                desktopOnline = onlineMap[activeId] ?: it.desktopOnline,
            )
        }
    }

    private fun registerWifiAutoHealCallback() {
        runCatching {
            val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
            val req = NetworkRequest.Builder()
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
                .build()
            cm.registerNetworkCallback(req, object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    scope.launch {
                        delay(1500)
                        refreshLocalReceiverState()
                        scanNearbyPeers()
                        refreshAllPairedHostsStatus()
                    }
                }
            })
        }
    }

    suspend fun refreshLocalCaStatus(): Boolean = withContext(Dispatchers.IO) {
        ensureCoreInitialized(null)
        val pem = runCatching { Ferrycore.localMitmCACertPEM() }.getOrDefault("")
        val installed = AppInspector.isLocalCACertInstalled(pem)
        _state.update { it.copy(localCaInstalled = installed) }
        installed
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
                    handleLocalGoConnectEvent(eventJSON)
                    scope.launch { refreshLocalReceiverState() }
                }
            })
        }
        applyLocalReceiverConfig()
    }

    private fun handleLocalGoConnectEvent(eventJSON: String?) {
        if (eventJSON.isNullOrBlank()) return
        runCatching {
            val ev = JSONObject(eventJSON)
            if (ev.optString("type") == "clipboard") {
                val payload = ev.optJSONObject("payload") ?: return@runCatching
                val content = payload.optString("content")
                val fromId = payload.optString("from_device_id")
                if (content.isNotBlank() && prefs.bgClipboardSync) {
                    shizukuClipboard?.applyRemoteClipboard(
                        text = content,
                        fromDeviceId = fromId,
                        localDeviceIds = localDeviceIdentifiers(isLocalEngineEvent = true),
                    )
                }
            }
        }
    }

    fun ensureLocalReceiverActiveFromService() {
        scope.launch {
            ensureCoreInitialized(null)
            if (prefs.receiverEnabled && !_state.value.receiver.running) {
                applyLocalReceiverConfig()
            }
            if (prefs.bgClipboardSync) {
                shizukuClipboard?.reconcileMonitoring()
                if (prefs.isPaired() && sseCall == null) {
                    startSseLoop()
                }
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
        refreshQuickPanelState()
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
        val grpsArr = o.optJSONArray("groups") ?: JSONArray()
        val localGrps = buildList {
            for (i in 0 until grpsArr.length()) {
                val g = grpsArr.optJSONObject(i) ?: continue
                add(
                    LocalGroupSummary(
                        id = g.optString("id"),
                        name = g.optString("name"),
                        note = g.optString("note"),
                        isPersonal = g.optBoolean("is_personal", false),
                        clipboardEnabled = g.optBoolean("clipboard_enabled", false),
                        autoAcceptFiles = g.optBoolean("auto_accept_files", false),
                        allowConfigSync = g.optBoolean("allow_config_sync", false),
                        deviceCount = g.optInt("device_count", 0),
                        onlineCount = g.optInt("online_count", 0),
                    )
                )
            }
        }
        _state.update {
            it.copy(
                localGroups = localGrps,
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
                allowConfigSync = info?.allowConfigSync ?: (res.groupId == "personal"),
                groupIds = info?.groupIds?.ifEmpty { listOf(res.groupId) } ?: listOf(res.groupId),
                groupNames = info?.groupNames?.ifEmpty { listOf(res.groupName) } ?: listOf(res.groupName),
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
                    pairedHostOnlineMap = it.pairedHostOnlineMap + (prefs.activeHostId to true),
                    desktopInfo = info,
                    clipboardItems = clips,
                    sharedFiles = files,
                )
            }
        } catch (_: Exception) {
            _state.update { it.copy(desktopOnline = false, pairedHostOnlineMap = it.pairedHostOnlineMap + (prefs.activeHostId to false)) }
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

    private fun initShizukuClipboard() {
        val mgr = ShizukuClipboardManager(
            appContext = appContext,
            onLocalClipboardCaptured = { text -> pushLocalClipboardAuto(text) },
        )
        shizukuClipboard = mgr
        mgr.init(prefs.bgClipboardSync)
        scope.launch {
            mgr.status.collect { st ->
                _state.update { it.copy(clipboardSync = st) }
            }
        }
    }

    /**
     * Returns identifiers representing THIS Android device for anti-echo filtering.
     *
     * CRITICAL (P1-14):
     * - On local embedded Go engine events (`isLocalEngineEvent == true`), "host" is THIS Android device.
     * - On remote desktop SSE events (`isLocalEngineEvent == false`), "host" is the DESKTOP Mac!
     *   Including "host" there would drop every desktop-to-phone clipboard update.
     */
    private fun localDeviceIdentifiers(isLocalEngineEvent: Boolean): Set<String> {
        return buildSet {
            if (isLocalEngineEvent) {
                add("host")
            }
            val desktopAssignedId = _state.value.desktopInfo?.deviceId?.trim().orEmpty()
            if (desktopAssignedId.isNotEmpty()) add(desktopAssignedId)
            val fp = prefs.localFingerprint.trim()
            if (fp.isNotEmpty()) add(fp)
            val name = prefs.localDeviceName.trim()
            if (name.isNotEmpty()) add(name)
        }
    }

    private suspend fun pushLocalClipboardAuto(text: String): Result<Unit> = withContext(Dispatchers.IO) {
        val clean = text.trim()
        if (clean.isEmpty()) return@withContext Result.success(Unit)
        if (prefs.isPaired()) {
            return@withContext try {
                connectClient.pushClipboard(prefs.hostIp, prefs.hostPort, prefs.deviceToken, text)
                runCatching { refreshChatMessages() }
                Result.success(Unit)
            } catch (e: Exception) {
                // Best-effort local persistence without misreporting remote delivery success (P1-15)
                if (coreInitialized) {
                    runCatching { Ferrycore.connectSendMessage("personal", text, true) }
                    runCatching { refreshChatMessages() }
                }
                Result.failure(IllegalStateException("同步至电脑失败（已暂存本机）: ${e.message ?: "网络不可达"}", e))
            }
        }
        if (coreInitialized) {
            return@withContext runCatching {
                Ferrycore.connectSendMessage("personal", text, true)
                refreshChatMessages()
            }
        }
        Result.failure(IllegalStateException("未配对电脑或未开启剪贴板互通"))
    }

    fun setBgClipboardSync(enabled: Boolean) {
        prefs.bgClipboardSync = enabled
        if (enabled && !prefs.receiverKeepAlive) {
            setReceiverKeepAlive(true)
        }
        shizukuClipboard?.setEnabled(enabled)
        if (enabled && prefs.isPaired() && sseCall == null) {
            startSseLoop()
        }
        scope.launch { syncKeepAliveService() }
    }

    fun refreshShizukuStatus(): ShizukuState {
        return shizukuClipboard?.refreshShizukuState() ?: ShizukuState.NOT_INSTALLED
    }

    fun requestShizukuPermission(): Boolean {
        return shizukuClipboard?.requestShizukuPermission() ?: false
    }

    fun onAppWindowFocused() {
        shizukuClipboard?.onAppWindowFocused()
    }

    fun suppressClipboardForInternalWrite(text: String, durationMs: Long = 2_000L) {
        shizukuClipboard?.suppressInternalWrite(text, durationMs)
    }

    fun selectChatGroup(groupId: String) {
        _state.update { it.copy(activeChatGroupId = groupId) }
        scope.launch { refreshChatMessages(groupId) }
    }

    suspend fun refreshChatMessages(groupId: String = _state.value.activeChatGroupId) = withContext(Dispatchers.IO) {
        val rawList = mutableListOf<ChatMessageEntry>()
        // 1. Active remote host messages first (authoritative when paired & online, so clipboard tag wins)
        if (groupId != "nearby" && prefs.isPaired()) {
            runCatching {
                rawList.addAll(connectClient.fetchMessages(prefs.hostIp, prefs.hostPort, prefs.deviceToken, groupId))
            }
        }
        // 2. Local embedded Go receiver messages
        if (coreInitialized) {
            runCatching {
                val raw = Ferrycore.connectMessagesJSON(groupId)
                val arr = JSONObject(raw).optJSONArray("messages") ?: JSONArray()
                rawList.addAll(parseChatMessagesArray(arr, fromRemote = false))
            }
        }
        // Deduplicate by ID and by near-identical text within 5 seconds (prefers clipboard over plain text)
        val deduped = mutableListOf<ChatMessageEntry>()
        val seenIds = HashSet<String>()
        for (m in rawList.sortedWith(compareByDescending<ChatMessageEntry> { it.createdAt }.thenBy { if (it.kind == "clipboard") 0 else 1 })) {
            if (!seenIds.add(m.id)) continue
            if (m.kind != "file" && m.text.isNotBlank()) {
                val dup = deduped.any { prev ->
                    prev.kind != "file" &&
                        prev.text == m.text &&
                        kotlin.math.abs(prev.createdAt - m.createdAt) <= 5000L
                }
                if (dup) continue
            }
            deduped.add(m)
        }
        _state.update { cur ->
            val nextLatest = cur.groupLatestMessage.toMutableMap()
            val top = deduped.firstOrNull()
            if (top != null) nextLatest[groupId] = top else nextLatest.remove(groupId)
            cur.copy(chatMessages = deduped, groupLatestMessage = nextLatest)
        }
    }

    suspend fun refreshAllGroupLatestPreviews() = withContext(Dispatchers.IO) {
        val latest = _state.value.groupLatestMessage.toMutableMap()
        if (coreInitialized) {
            runCatching {
                val raw = Ferrycore.connectMessagesJSON("")
                val arr = JSONObject(raw).optJSONArray("messages") ?: JSONArray()
                for (m in parseChatMessagesArray(arr, fromRemote = false).sortedByDescending { it.createdAt }) {
                    val prev = latest[m.groupId]
                    if (prev == null || m.createdAt >= prev.createdAt) latest[m.groupId] = m
                }
            }
        }
        if (prefs.isPaired()) {
            runCatching {
                val remoteMsgs = connectClient.fetchMessages(prefs.hostIp, prefs.hostPort, prefs.deviceToken, "personal")
                remoteMsgs.maxByOrNull { it.createdAt }?.let { top ->
                    val prev = latest["personal"]
                    if (prev == null || top.createdAt >= prev.createdAt) latest["personal"] = top
                }
            }
        }
        _state.update { it.copy(groupLatestMessage = latest) }
    }

    suspend fun sendChatMessage(groupId: String, text: String, syncClipboard: Boolean): Result<Unit> = withContext(Dispatchers.IO) {
        val clean = text.trim()
        if (clean.isEmpty()) return@withContext Result.failure(IllegalArgumentException("消息不能为空"))
        var remoteOk = false
        var remoteErr: Exception? = null
        if (groupId != "nearby" && prefs.isPaired()) {
            try {
                connectClient.sendChatMessage(prefs.hostIp, prefs.hostPort, prefs.deviceToken, groupId, clean, syncClipboard)
                remoteOk = true
            } catch (e: Exception) {
                remoteErr = e
            }
        }
        // Single-source write: only write to local Go engine when NOT already written to remote host
        if (!remoteOk && coreInitialized) {
            runCatching { Ferrycore.connectSendMessage(groupId, clean, syncClipboard) }
        }
        refreshChatMessages(groupId)
        if (remoteOk || !prefs.isPaired() || groupId == "nearby") Result.success(Unit)
        else Result.failure(remoteErr ?: IllegalStateException("发送到远端失败（已存本地记录）"))
    }

    suspend fun clearChatMessages(groupId: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            if (coreInitialized) {
                Ferrycore.connectClearMessages(groupId)
            }
            refreshChatMessages(groupId)
        }
    }

    suspend fun createLocalGroup(name: String, note: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.connectCreateGroup(name.trim(), note.trim())
            refreshLocalReceiverState()
        }
    }

    suspend fun updateLocalGroup(
        id: String,
        name: String,
        note: String,
        clipEnabled: Boolean,
        autoAccept: Boolean,
        allowConfigSync: Boolean,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.connectUpdateGroup(id, name.trim(), note.trim(), clipEnabled, autoAccept, allowConfigSync)
            refreshLocalReceiverState()
        }
    }

    suspend fun deleteLocalGroup(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            Ferrycore.connectDeleteGroup(id)
            if (_state.value.activeChatGroupId == id) {
                _state.update { it.copy(activeChatGroupId = "personal") }
            }
            refreshLocalReceiverState()
            refreshChatMessages(_state.value.activeChatGroupId)
        }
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
            onEvent = { type, payload ->
                if (type == "clipboard" && payload != null && prefs.bgClipboardSync) {
                    val content = payload.optString("content")
                    val fromId = payload.optString("from_device_id")
                    if (content.isNotBlank()) {
                        shizukuClipboard?.applyRemoteClipboard(
                            text = content,
                            fromDeviceId = fromId,
                            localDeviceIds = localDeviceIdentifiers(isLocalEngineEvent = false),
                        )
                    }
                }
                if (type in setOf("clipboard", "clipboard_cleared", "message_added", "messages_cleared", "file_added", "file_deleted", "device_updated", "status_changed")) {
                    scope.launch { refreshChatMessages() }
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

    // =========================================================================
    // Pinboards & Text Expansion (OCR-free, synced via E2E Cloud Sync)
    // =========================================================================

    suspend fun ensureQuickPanelLoadedForExpand() = withContext(Dispatchers.IO) {
        ensureCoreInitialized(null)
        refreshQuickPanelState()
    }

    fun refreshQuickPanelState() {
        if (!coreInitialized) return
        runCatching {
            val root = JSONObject(Ferrycore.connectQuickStateJSON())
            val boardsArr = root.optJSONArray("boards")
            val boards = buildList {
                if (boardsArr != null) {
                    for (i in 0 until boardsArr.length()) {
                        val o = boardsArr.optJSONObject(i) ?: continue
                        add(
                            PinboardEntry(
                                id = o.optString("id"),
                                name = o.optString("name"),
                                color = o.optString("color", "blue"),
                                order = o.optInt("order", i),
                                sharedGroupId = o.optString("shared_group_id"),
                                createdAt = o.optLong("created_at"),
                            )
                        )
                    }
                }
            }.sortedBy { it.order }

            fun parseClips(arr: JSONArray?): List<QuickClipEntry> = buildList {
                if (arr == null) return@buildList
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    add(
                        QuickClipEntry(
                            id = o.optString("id"),
                            kind = o.optString("kind", "text"),
                            title = o.optString("title"),
                            text = o.optString("text"),
                            keyword = o.optString("keyword"),
                            charCount = o.optInt("char_count"),
                            imageId = o.optString("image_id"),
                            width = o.optInt("width"),
                            height = o.optInt("height"),
                            fileName = o.optString("file_name"),
                            fileSize = o.optLong("file_size"),
                            sourceApp = o.optString("source_app"),
                            sourceDevice = o.optString("source_device"),
                            pinboardId = o.optString("pinboard_id"),
                            createdAt = o.optLong("created_at"),
                        )
                    )
                }
            }

            val pinned = parseClips(root.optJSONArray("pinned"))
            val history = parseClips(root.optJSONArray("history"))
            _state.update {
                it.copy(
                    pinboards = boards,
                    quickPinned = pinned,
                    quickHistory = history,
                )
            }
            TextExpandEngine.updateFromClips(pinned)
        }
    }

    suspend fun createPinboard(name: String, color: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickCreateBoard(name.trim(), color.trim().ifBlank { "blue" })
            refreshQuickPanelState()
        }
    }

    suspend fun updatePinboard(id: String, name: String, color: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickUpdateBoard(id, name.trim(), color.trim())
            refreshQuickPanelState()
        }
    }

    suspend fun deletePinboard(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickDeleteBoard(id)
            refreshQuickPanelState()
        }
    }

    suspend fun addQuickSnippet(
        boardId: String,
        title: String,
        text: String,
        keyword: String,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickAddSnippet(boardId.trim(), title.trim(), text, keyword.trim())
            refreshQuickPanelState()
        }
    }

    suspend fun updateQuickClip(
        id: String,
        title: String,
        text: String,
        keyword: String,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickUpdateItem(id, title.trim(), text, keyword.trim())
            refreshQuickPanelState()
        }
    }

    suspend fun pinQuickClip(itemId: String, boardId: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickPinItem(itemId, boardId.trim())
            refreshQuickPanelState()
        }
    }

    suspend fun deleteQuickClip(id: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            ensureCoreInitialized(null)
            Ferrycore.connectQuickDeleteItem(id)
            refreshQuickPanelState()
        }
    }

    fun quickImagePath(imageId: String): String {
        if (!coreInitialized || imageId.isBlank()) return ""
        return runCatching { Ferrycore.connectQuickImagePath(imageId) }.getOrDefault("")
    }

    fun copyQuickImageToClipboard(imageId: String): Boolean {
        val path = quickImagePath(imageId)
        if (path.isBlank()) return false
        val file = File(path)
        if (!file.exists()) return false
        return runCatching {
            val uri = FileProvider.getUriForFile(appContext, "${appContext.packageName}.fileprovider", file)
            val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            cm.setPrimaryClip(ClipData.newUri(appContext.contentResolver, "Ferry Image", uri))
            true
        }.getOrDefault(false)
    }

}
