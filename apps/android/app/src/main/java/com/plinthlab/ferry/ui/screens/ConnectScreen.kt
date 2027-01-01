package com.plinthlab.ferry.ui.screens

import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Android
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Forum
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.rounded.LinkOff
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Radar
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.WifiTethering
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.PairedHost
import com.plinthlab.ferry.QuickChatActivity
import com.plinthlab.ferry.connect.ChatMessageEntry
import com.plinthlab.ferry.connect.NearbyLanPeer
import com.plinthlab.ferry.core.AppInspector
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.core.LocalGroupSummary
import com.plinthlab.ferry.ui.components.InsetDivider
import com.plinthlab.ferry.ui.components.InsetGroupedCard
import com.plinthlab.ferry.ui.components.SlidingSegmentedBar
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private data class ChatSessionSummary(
    val id: String,
    val name: String,
    val subtitle: String,
    val isPersonal: Boolean,
    val isNearby: Boolean,
    val badgeCount: Int = 0,
    val onlineLabel: String = "",
    val latestText: String = "",
    val latestTime: Long = 0L,
    val localGroup: LocalGroupSummary? = null,
)

@Composable
fun ConnectScreen(
    state: FerryUiState,
    onOpenScanTab: () -> Unit,
    onChatRoomActiveChange: (Boolean) -> Unit = {},
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var topTab by remember { mutableIntStateOf(0) } // 0 = 消息, 1 = 收藏板, 2 = 设备
    var pinboardsAddTrigger by remember { mutableIntStateOf(0) }
    var openChatGroupId by remember { mutableStateOf<String?>(null) }

    var renameSelfOpen by remember { mutableStateOf(false) }
    var selfNameDraft by remember(state.localDeviceName) { mutableStateOf(state.localDeviceName) }

    var createGroupOpen by remember { mutableStateOf(false) }
    var newGroupName by remember { mutableStateOf("") }
    var newGroupNote by remember { mutableStateOf("") }

    var pinDialogOpen by remember { mutableStateOf(false) }
    var manualIp by remember { mutableStateOf(state.hostIp.ifBlank { "192.168." }) }
    var manualPort by remember { mutableStateOf(state.hostPort.toString()) }
    var manualPin by remember { mutableStateOf("") }
    var pairing by remember { mutableStateOf(false) }

    // File picker & SendTargetSheet state
    var pendingPickedUris by remember { mutableStateOf<List<Uri>>(emptyList()) }
    var directPeerTarget by remember { mutableStateOf<NearbyLanPeer?>(null) }
    var directHostTarget by remember { mutableStateOf<PairedHost?>(null) }

    val filePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenMultipleDocuments()
    ) { uris ->
        if (uris.isNotEmpty()) {
            val host = directHostTarget
            val peer = directPeerTarget
            if (host != null) {
                directHostTarget = null
                scope.launch {
                    FerryRepository.sendUrisToPeer(
                        targetIp = host.hostIp,
                        targetPort = host.hostPort,
                        deviceToken = host.deviceToken,
                        uris = uris,
                    ).onSuccess { cnt ->
                        onToast("已发送 $cnt 个文件给 ${host.name}")
                    }.onFailure {
                        onToast("发送失败: ${it.message}")
                    }
                }
            } else if (peer != null) {
                directPeerTarget = null
                scope.launch {
                    FerryRepository.sendUrisToPeer(
                        targetIp = peer.ip,
                        targetPort = peer.port,
                        deviceToken = null,
                        uris = uris,
                    ).onSuccess { cnt ->
                        onToast("已发送 $cnt 个文件给 ${peer.name}")
                    }.onFailure {
                        onToast("发送失败: ${it.message}")
                    }
                }
            } else {
                pendingPickedUris = uris
            }
        } else {
            directHostTarget = null
            directPeerTarget = null
        }
    }

    LaunchedEffect(openChatGroupId) {
        onChatRoomActiveChange(openChatGroupId != null)
        openChatGroupId?.let { gid ->
            FerryRepository.selectChatGroup(gid)
        }
    }

    DisposableEffect(Unit) {
        onDispose { onChatRoomActiveChange(false) }
    }

    LaunchedEffect(Unit) {
        FerryRepository.refreshLocalReceiverState()
        FerryRepository.scanNearbyPeers()
        FerryRepository.refreshAllPairedHostsStatus()
        FerryRepository.refreshAllGroupLatestPreviews()
    }

    val unpairedNearby = remember(state.nearbyPeers, state.pairedHosts) {
        val pairedIds = state.pairedHosts.map { it.id }.toSet()
        val pairedAddrs = state.pairedHosts.map { "${it.hostIp}:${it.hostPort}" }.toSet()
        state.nearbyPeers.filterNot { it.id in pairedIds || "${it.ip}:${it.port}" in pairedAddrs }
    }

    // Build WeChat-style session list: 我的设备 (pinned) + custom groups + 附近临时
    val chatSessions = remember(state.localGroups, state.groupLatestMessage, state.pairedHosts, state.pairedHostOnlineMap, state.desktopOnline, state.localPendingOffers) {
        val onlineHostCount = state.pairedHosts.count { h ->
            state.pairedHostOnlineMap[h.id] ?: (h.id == state.activeHostId && state.desktopOnline)
        }
        val personalGrp = state.localGroups.firstOrNull { it.id == "personal" }
        val customGrps = state.localGroups.filterNot { it.id == "personal" || it.id == "nearby" }

        buildList {
            val pLatest = state.groupLatestMessage["personal"]
            add(
                ChatSessionSummary(
                    id = "personal",
                    name = personalGrp?.name?.ifBlank { "我的设备" } ?: "我的设备",
                    subtitle = personalGrp?.note?.ifBlank { null } ?: "主力设备剪切板互通与文件互传",
                    isPersonal = true,
                    isNearby = false,
                    onlineLabel = if (state.pairedHosts.isNotEmpty()) "$onlineHostCount/${state.pairedHosts.size} 在线" else "",
                    latestText = formatLatestPreview(pLatest),
                    latestTime = pLatest?.createdAt ?: 0L,
                    localGroup = personalGrp,
                )
            )
            customGrps.forEach { g ->
                val latest = state.groupLatestMessage[g.id]
                add(
                    ChatSessionSummary(
                        id = g.id,
                        name = g.name,
                        subtitle = g.note.ifBlank { "自定义互联分组" },
                        isPersonal = false,
                        isNearby = false,
                        onlineLabel = if (g.deviceCount > 0) "${g.onlineCount}/${g.deviceCount} 在线" else "",
                        latestText = formatLatestPreview(latest),
                        latestTime = latest?.createdAt ?: 0L,
                        localGroup = g,
                    )
                )
            }
            val nLatest = state.groupLatestMessage["nearby"]
            add(
                ChatSessionSummary(
                    id = "nearby",
                    name = "附近临时",
                    subtitle = "未配对设备的临时文件收发记录",
                    isPersonal = false,
                    isNearby = true,
                    badgeCount = state.localPendingOffers.size,
                    latestText = formatLatestPreview(nLatest),
                    latestTime = nLatest?.createdAt ?: 0L,
                )
            )
        }
    }

    // Level 2: Full-Screen Group Chat Room (hides bottom 5-tab bar)
    val activeRoomId = openChatGroupId
    if (activeRoomId != null) {
        val session = chatSessions.firstOrNull { it.id == activeRoomId }
            ?: ChatSessionSummary(
                id = activeRoomId,
                name = if (activeRoomId == "nearby") "附近临时" else "我的设备",
                subtitle = "",
                isPersonal = activeRoomId == "personal",
                isNearby = activeRoomId == "nearby",
            )
        BackHandler { openChatGroupId = null }
        ConnectChatRoomScreen(
            state = state,
            session = session,
            onBack = { openChatGroupId = null },
            onPickFiles = {
                directPeerTarget = null
                directHostTarget = null
                filePicker.launch(arrayOf("*/*"))
            },
            onDeletedGroup = { openChatGroupId = null },
            onToast = onToast,
        )
    } else {
        // Level 1: Top Segmented Switcher (消息 | 设备)
        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(MaterialTheme.colorScheme.background),
        ) {
            // Compact Top Header + Local Device Name + Quick Actions
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        modifier = Modifier.weight(1f),
                    ) {
                        Text("互联", style = MaterialTheme.typography.headlineSmall)
                        Surface(
                            shape = RoundedCornerShape(8.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            modifier = Modifier.clickable {
                                selfNameDraft = state.localDeviceName
                                renameSelfOpen = true
                            },
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Text(
                                    text = state.localDeviceName.ifBlank { "本机" },
                                    style = MaterialTheme.typography.labelSmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Icon(Icons.Rounded.Edit, "改名", modifier = Modifier.size(12.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }

                    Row(verticalAlignment = Alignment.CenterVertically) {
                        IconButton(
                            onClick = { context.startActivity(Intent(context, QuickChatActivity::class.java)) },
                            modifier = Modifier.size(36.dp),
                        ) {
                            Icon(Icons.Rounded.Forum, "快捷对话浮窗", tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                        }
                        if (topTab == 0) {
                            IconButton(
                                onClick = {
                                    newGroupName = ""
                                    newGroupNote = ""
                                    createGroupOpen = true
                                },
                                modifier = Modifier.size(36.dp),
                            ) {
                                Icon(Icons.Rounded.Add, "新建分组", tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(22.dp))
                            }
                        } else if (topTab == 1) {
                            IconButton(
                                onClick = { pinboardsAddTrigger++ },
                                modifier = Modifier.size(36.dp),
                            ) {
                                Icon(Icons.Rounded.Add, "新建收藏片段", tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(22.dp))
                            }
                        } else {
                            IconButton(
                                enabled = !state.scanningNearby,
                                onClick = {
                                    scope.launch {
                                        val peers = FerryRepository.scanNearbyPeers()
                                        FerryRepository.refreshAllPairedHostsStatus()
                                        onToast("扫描完成，发现 ${peers.size} 台设备")
                                    }
                                },
                                modifier = Modifier.size(36.dp),
                            ) {
                                if (state.scanningNearby) {
                                    CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                                } else {
                                    Icon(Icons.Rounded.Radar, "扫描附近", modifier = Modifier.size(20.dp))
                                }
                            }
                        }
                    }
                }

                SlidingSegmentedBar(
                    items = listOf(
                        "消息",
                        "收藏板",
                        "设备 (${state.pairedHosts.size})",
                    ),
                    selectedIndex = topTab,
                    onSelect = { topTab = it },
                )
            }

            if (topTab == 0) {
                // Tab 0: WeChat-style Group Conversation List
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    item {
                        InsetGroupedCard {
                            chatSessions.forEachIndexed { idx, sess ->
                                if (idx > 0) InsetDivider()
                                ChatSessionRow(
                                    session = sess,
                                    onClick = { openChatGroupId = sess.id },
                                )
                            }
                        }
                    }

                    item {
                        Text(
                            text = "点进任意分组查看完整消息与文件记录；右上角「+」可新建独立分组以隔离剪切板。",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 4.dp),
                        )
                    }

                    item { Spacer(Modifier.height(12.dp)) }
                }
            } else if (topTab == 1) {
                // Tab 1: Pinboards & Text Expansion Snippets (OCR-free)
                PinboardsTab(
                    state = state,
                    externalAddTrigger = pinboardsAddTrigger,
                    onToast = onToast,
                )
            } else {
                // Tab 2: Pure Devices & Pairing Management (3 clean cards)
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    // Card 1: Local Embedded LAN Receiver Status
                    item {
                        LocalReceiverCard(state = state, onToast = onToast)
                    }

                    // Card 2: Friend Devices (All Paired Hosts)
                    item {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(13.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = "好友设备 (${state.pairedHosts.size})",
                                        style = MaterialTheme.typography.titleSmall,
                                        fontWeight = FontWeight.Bold,
                                    )
                                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        FilledTonalButton(
                                            onClick = onOpenScanTab,
                                            shape = RoundedCornerShape(9.dp),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                        ) {
                                            Icon(Icons.Rounded.QrCodeScanner, null, modifier = Modifier.size(15.dp))
                                            Spacer(Modifier.width(4.dp))
                                            Text("扫码", style = MaterialTheme.typography.labelMedium, maxLines = 1, softWrap = false)
                                        }
                                        OutlinedButton(
                                            onClick = {
                                                manualIp = state.hostIp.ifBlank { "192.168." }
                                                manualPort = "19095"
                                                manualPin = ""
                                                pinDialogOpen = true
                                            },
                                            shape = RoundedCornerShape(9.dp),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                        ) {
                                            Text("输码配对", style = MaterialTheme.typography.labelMedium, maxLines = 1, softWrap = false)
                                        }
                                    }
                                }

                                if (state.pairedHosts.isEmpty()) {
                                    Text(
                                        text = "扫码或点击「输码配对」添加电脑/手机为好友，之后即可在「消息」中跨设备同步剪切板、发文件或拉取配置。",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                } else {
                                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        state.pairedHosts.forEach { host ->
                                            val online = state.pairedHostOnlineMap[host.id]
                                                ?: (host.id == state.activeHostId && state.desktopOnline)
                                            val isActive = host.id == state.activeHostId
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .clip(RoundedCornerShape(11.dp))
                                                    .background(
                                                        if (isActive) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.35f)
                                                        else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f)
                                                    )
                                                    .clickable { FerryRepository.selectPairedHost(host.id) }
                                                    .padding(horizontal = 11.dp, vertical = 9.dp),
                                                horizontalArrangement = Arrangement.SpaceBetween,
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Row(
                                                    modifier = Modifier.weight(1f),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(9.dp),
                                                ) {
                                                    Box(
                                                        modifier = Modifier
                                                            .size(34.dp)
                                                            .clip(RoundedCornerShape(9.dp))
                                                            .background(MaterialTheme.colorScheme.primaryContainer),
                                                        contentAlignment = Alignment.Center,
                                                    ) {
                                                        Icon(Icons.Rounded.LaptopMac, null, modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onPrimaryContainer)
                                                    }
                                                    Column(modifier = Modifier.weight(1f)) {
                                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                                            Text(
                                                                text = host.name,
                                                                style = MaterialTheme.typography.titleSmall,
                                                                maxLines = 1,
                                                                overflow = TextOverflow.Ellipsis,
                                                                modifier = Modifier.weight(1f, fill = false),
                                                            )
                                                            Box(
                                                                modifier = Modifier
                                                                    .size(7.dp)
                                                                    .clip(CircleShape)
                                                                    .background(if (online) FerryGreen else Color(0xFF94A3B8))
                                                            )
                                                            DetailPill(host.groupName, MaterialTheme.colorScheme.primary)
                                                        }
                                                        Text(
                                                            text = "${host.hostIp}:${host.hostPort} · ${if (online) "在线" else "离线"}",
                                                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                        )
                                                    }
                                                }
                                                Row(verticalAlignment = Alignment.CenterVertically) {
                                                    IconButton(
                                                        onClick = {
                                                            directHostTarget = host
                                                            directPeerTarget = null
                                                            filePicker.launch(arrayOf("*/*"))
                                                        },
                                                        modifier = Modifier.size(32.dp),
                                                    ) {
                                                        Icon(Icons.Rounded.AttachFile, "发文件", modifier = Modifier.size(17.dp), tint = MaterialTheme.colorScheme.primary)
                                                    }
                                                    IconButton(
                                                        onClick = {
                                                            FerryRepository.removePairedHost(host.id)
                                                            onToast("已移除 ${host.name}")
                                                        },
                                                        modifier = Modifier.size(32.dp),
                                                    ) {
                                                        Icon(Icons.Rounded.LinkOff, "移除", modifier = Modifier.size(17.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Card 3: Nearby Discovered Devices (Unpaired LAN Peers)
                    item {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(13.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        Icon(Icons.Rounded.Radar, null, modifier = Modifier.size(16.dp), tint = FerryAmberDeep)
                                        Text("附近设备 (${unpairedNearby.size})", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                                    }
                                    TextButton(
                                        enabled = !state.scanningNearby,
                                        onClick = {
                                            scope.launch {
                                                val peers = FerryRepository.scanNearbyPeers()
                                                onToast("发现 ${peers.size} 台局域网设备")
                                            }
                                        },
                                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
                                    ) {
                                        Text(if (state.scanningNearby) "扫描中..." else "扫描", style = MaterialTheme.typography.labelMedium)
                                    }
                                }
                                if (unpairedNearby.isEmpty()) {
                                    Text(
                                        text = "未发现同局域网下其他未配对的 Ferry 设备。",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                } else {
                                    unpairedNearby.forEach { peer ->
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(11.dp))
                                                .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f))
                                                .padding(horizontal = 10.dp, vertical = 8.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            Column(modifier = Modifier.weight(1f)) {
                                                Text(peer.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                                Text(
                                                    text = "${peer.platform} · ${peer.ip}",
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                )
                                            }
                                            FilledTonalButton(
                                                onClick = {
                                                    directPeerTarget = peer
                                                    directHostTarget = null
                                                    filePicker.launch(arrayOf("*/*"))
                                                },
                                                shape = RoundedCornerShape(9.dp),
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            ) {
                                                Text("传文件", style = MaterialTheme.typography.labelMedium, maxLines = 1, softWrap = false)
                                            }
                                            IconButton(
                                                onClick = {
                                                    manualIp = peer.ip
                                                    manualPort = peer.port.toString()
                                                    manualPin = ""
                                                    pinDialogOpen = true
                                                },
                                                modifier = Modifier.size(32.dp),
                                            ) {
                                                Icon(Icons.Rounded.PersonAdd, "加好友", modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Card 4: Locally received files (only when non-empty)
                    if (state.localReceivedFiles.isNotEmpty()) {
                        item {
                            Surface(
                                shape = RoundedCornerShape(16.dp),
                                color = MaterialTheme.colorScheme.surface,
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                            ) {
                                Column(
                                    modifier = Modifier.fillMaxWidth().padding(13.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Text("本机已接收文件 (${state.localReceivedFiles.size})", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                                    state.localReceivedFiles.take(10).forEach { rf ->
                                        val isApk = rf.name.endsWith(".apk", ignoreCase = true)
                                        val localFile = File(rf.storedPath)
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(10.dp))
                                                .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.4f))
                                                .padding(horizontal = 10.dp, vertical = 8.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            Icon(
                                                if (isApk) Icons.Rounded.Android else Icons.Rounded.Description,
                                                null,
                                                tint = if (isApk) FerryGreen else MaterialTheme.colorScheme.primary,
                                                modifier = Modifier.size(19.dp),
                                            )
                                            Column(modifier = Modifier.weight(1f)) {
                                                Text(rf.name, style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                                Text(
                                                    text = "${fmtBytes(rf.size)} · ${rf.fromDeviceName}",
                                                    style = MaterialTheme.typography.labelSmall,
                                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                            IconButton(
                                                onClick = {
                                                    if (!localFile.exists()) {
                                                        onToast("本地文件已被移除")
                                                    } else if (isApk) {
                                                        AppInspector.installApk(context, localFile)
                                                    } else {
                                                        runCatching { AppInspector.openFileWithSystem(context, localFile, rf.mimeType) }
                                                            .onFailure { onToast("打开失败: ${it.message}") }
                                                    }
                                                },
                                                modifier = Modifier.size(32.dp),
                                            ) {
                                                Icon(Icons.AutoMirrored.Rounded.OpenInNew, "打开", modifier = Modifier.size(16.dp), tint = MaterialTheme.colorScheme.primary)
                                            }
                                            IconButton(
                                                onClick = {
                                                    scope.launch {
                                                        FerryRepository.deleteLocalReceivedFile(rf.id)
                                                            .onSuccess { onToast("已删除 ${rf.name}") }
                                                    }
                                                },
                                                modifier = Modifier.size(32.dp),
                                            ) {
                                                Icon(Icons.Rounded.DeleteOutline, "删除", modifier = Modifier.size(16.dp), tint = FerryRed)
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    item { Spacer(Modifier.height(14.dp)) }
                }
            }
        }
    }

    // Create group dialog (name + note)
    if (createGroupOpen) {
        AlertDialog(
            onDismissRequest = { createGroupOpen = false },
            title = { Text("新建互联分组") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = newGroupName,
                        onValueChange = { newGroupName = it },
                        label = { Text("分组名称") },
                        placeholder = { Text("如：测试机 / 工作组") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = newGroupNote,
                        onValueChange = { newGroupNote = it },
                        label = { Text("备注（可选）") },
                        placeholder = { Text("如：仅传安装包，不同步剪切板") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = newGroupName.isNotBlank(),
                    onClick = {
                        val n = newGroupName
                        val nt = newGroupNote
                        scope.launch {
                            FerryRepository.createLocalGroup(n, nt)
                                .onSuccess {
                                    createGroupOpen = false
                                    onToast("已创建分组「$n」")
                                }
                                .onFailure { onToast(it.message ?: "创建失败") }
                        }
                    },
                ) { Text("创建") }
            },
            dismissButton = {
                TextButton(onClick = { createGroupOpen = false }) { Text("取消") }
            },
        )
    }

    // Rename local device dialog
    if (renameSelfOpen) {
        AlertDialog(
            onDismissRequest = { renameSelfOpen = false },
            title = { Text("设置本机互联名称") },
            text = {
                OutlinedTextField(
                    value = selfNameDraft,
                    onValueChange = { selfNameDraft = it },
                    placeholder = { Text("如：水舟的测试机") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
            },
            confirmButton = {
                TextButton(
                    enabled = selfNameDraft.isNotBlank(),
                    onClick = {
                        FerryRepository.setLocalDeviceName(selfNameDraft)
                        renameSelfOpen = false
                        onToast("本机名称已更新")
                    },
                ) { Text("保存") }
            },
            dismissButton = {
                TextButton(onClick = { renameSelfOpen = false }) { Text("取消") }
            },
        )
    }

    // Manual PIN pairing dialog ("输码配对")
    if (pinDialogOpen) {
        AlertDialog(
            onDismissRequest = { if (!pairing) pinDialogOpen = false },
            title = { Text("输码配对好友设备") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = manualIp,
                        onValueChange = { manualIp = it },
                        label = { Text("对方局域网 IP") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = manualPort,
                        onValueChange = { manualPort = it.filter { c -> c.isDigit() } },
                        label = { Text("端口") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = manualPin,
                        onValueChange = { manualPin = it.filter { c -> c.isDigit() }.take(6) },
                        label = { Text("6 位配对码") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !pairing && manualIp.isNotBlank() && manualPin.length == 6,
                    onClick = {
                        pairing = true
                        scope.launch {
                            FerryRepository.pairWithDesktop(
                                ip = manualIp.trim(),
                                port = manualPort.toIntOrNull() ?: 19095,
                                pin = manualPin.trim(),
                            ).onSuccess { label ->
                                pinDialogOpen = false
                                onToast("已加为好友：$label")
                                FerryRepository.refreshAllGroupLatestPreviews()
                            }.onFailure {
                                onToast(it.message ?: "配对失败")
                            }
                            pairing = false
                        }
                    },
                ) { Text(if (pairing) "配对中..." else "配对") }
            },
            dismissButton = {
                TextButton(enabled = !pairing, onClick = { pinDialogOpen = false }) { Text("取消") }
            },
        )
    }

    // Target Picker + Optional AES-256 Encryption Sheet for picked URIs
    if (pendingPickedUris.isNotEmpty()) {
        val uris = pendingPickedUris
        SendTargetSheet(
            title = if (uris.size == 1) "发送 1 个文件" else "发送 ${uris.size} 个文件",
            state = state,
            onDismiss = {
                pendingPickedUris = emptyList()
                directPeerTarget = null
            },
            onToast = onToast,
            onConfirm = { target, encrypted, passcode ->
                pendingPickedUris = emptyList()
                directPeerTarget = null
                scope.launch {
                    FerryRepository.sendUrisToPeer(
                        targetIp = target.ip,
                        targetPort = target.port,
                        deviceToken = target.deviceToken,
                        uris = uris,
                        encrypted = encrypted,
                        passcode = passcode,
                    ).onSuccess { cnt ->
                        onToast("已发送 $cnt 个文件给 ${target.name}")
                    }.onFailure {
                        onToast("发送失败: ${it.message}")
                    }
                }
            },
        )
    }
}

@Composable
private fun ChatSessionRow(
    session: ChatSessionSummary,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(
            modifier = Modifier
                .size(44.dp)
                .clip(RoundedCornerShape(13.dp))
                .background(
                    when {
                        session.isPersonal -> MaterialTheme.colorScheme.primaryContainer
                        session.isNearby -> FerryAmberDeep.copy(alpha = 0.14f)
                        else -> FerryGreen.copy(alpha = 0.14f)
                    }
                ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = when {
                    session.isPersonal -> Icons.Rounded.Devices
                    session.isNearby -> Icons.Rounded.Radar
                    else -> Icons.Rounded.Groups
                },
                contentDescription = null,
                tint = when {
                    session.isPersonal -> MaterialTheme.colorScheme.primary
                    session.isNearby -> FerryAmberDeep
                    else -> FerryGreen
                },
                modifier = Modifier.size(22.dp),
            )
        }

        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier.weight(1f),
                ) {
                    Text(
                        text = session.name,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (session.onlineLabel.isNotBlank()) {
                        DetailPill(session.onlineLabel, FerryGreen)
                    }
                }
                if (session.latestTime > 0L) {
                    Text(
                        text = fmtChatTime(session.latestTime),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = session.latestText.ifBlank { session.subtitle },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (session.badgeCount > 0) {
                    Spacer(Modifier.width(6.dp))
                    Badge { Text("${session.badgeCount}") }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConnectChatRoomScreen(
    state: FerryUiState,
    session: ChatSessionSummary,
    onBack: () -> Unit,
    onPickFiles: () -> Unit,
    onDeletedGroup: () -> Unit,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var draft by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var settingsOpen by remember { mutableStateOf(false) }

    val selfId = state.receiver.selfId
    val localName = state.localDeviceName
    val listState = rememberLazyListState()

    LaunchedEffect(session.id) {
        FerryRepository.refreshChatMessages(session.id)
    }

    val newestMsgId = state.chatMessages.firstOrNull()?.id
    LaunchedEffect(newestMsgId) {
        if (newestMsgId != null && listState.firstVisibleItemIndex <= 2) {
            listState.animateScrollToItem(0)
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .imePadding(),
    ) {
        // 1. WeChat-style Top Navigation Bar
        Surface(
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 0.dp,
            shadowElevation = 0.5.dp,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 6.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                IconButton(onClick = onBack, modifier = Modifier.size(40.dp)) {
                    Icon(Icons.AutoMirrored.Rounded.ArrowBack, "返回")
                }
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = session.name,
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    val sub = buildList {
                        if (session.onlineLabel.isNotBlank()) add(session.onlineLabel)
                        if (session.subtitle.isNotBlank()) add(session.subtitle)
                    }.joinToString(" · ")
                    if (sub.isNotBlank()) {
                        Text(
                            text = sub,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                IconButton(
                    onClick = { scope.launch { FerryRepository.refreshChatMessages(session.id) } },
                    modifier = Modifier.size(38.dp),
                ) {
                    Icon(Icons.Rounded.Refresh, "刷新", modifier = Modifier.size(19.dp))
                }
                IconButton(onClick = { settingsOpen = true }, modifier = Modifier.size(40.dp)) {
                    Icon(Icons.Rounded.MoreHoriz, "分组设置")
                }
            }
        }

        // 2. Full Scrollable Message Stream (reverseLayout = true -> newest at bottom, natural chat feel)
        LazyColumn(
            state = listState,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            reverseLayout = true,
            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (state.chatMessages.isEmpty()) {
                item {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 48.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = if (session.isNearby)
                                "暂无临时文件记录，点左下角「+」即可发给附近设备"
                            else
                                "暂无消息记录，在下方输入文字或点「+」发送文件",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            } else {
                items(state.chatMessages, key = { it.id }) { msg ->
                    val isMe = (selfId.isNotBlank() && msg.senderId == selfId) ||
                        (!msg.fromRemoteHost && msg.senderName == localName) ||
                        (msg.fromRemoteHost && msg.senderId != "host" && msg.senderName == localName)
                    ChatRoomBubble(
                        msg = msg,
                        isMe = isMe,
                        onCopy = {
                            FerryRepository.copyToAndroidClipboard(it)
                            onToast("已复制")
                        },
                        onOpenFile = { path, mime ->
                            val f = File(path)
                            if (!f.exists()) {
                                onToast("本地文件已清理")
                            } else if (f.name.endsWith(".apk", ignoreCase = true)) {
                                AppInspector.installApk(context, f)
                            } else {
                                runCatching { AppInspector.openFileWithSystem(context, f, mime) }
                                    .onFailure { onToast("打开失败: ${it.message}") }
                            }
                        },
                    )
                }
            }
        }

        // Upload progress strip when sending files
        if (state.uploadProgress != null) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(MaterialTheme.colorScheme.surface)
                    .padding(horizontal = 14.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                LinearProgressIndicator(
                    progress = { state.uploadProgress },
                    modifier = Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)),
                )
                Text(
                    text = "${state.uploadLabel} (${(state.uploadProgress * 100).toInt()}%)",
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }

        // 3. Compact WeChat-Style Bottom Input Bar (~40dp height, zero redundant buttons)
        HorizontalDivider(thickness = 0.6.dp, color = MaterialTheme.colorScheme.outlineVariant)
        Surface(
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 0.dp,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .padding(horizontal = 10.dp, vertical = 7.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Surface(
                    shape = CircleShape,
                    color = MaterialTheme.colorScheme.surfaceVariant,
                    modifier = Modifier
                        .size(36.dp)
                        .clickable { onPickFiles() },
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(Icons.Rounded.Add, "发文件", tint = MaterialTheme.colorScheme.onSurface, modifier = Modifier.size(20.dp))
                    }
                }

                // Compact rounded BasicTextField (~38dp single-line, grows cleanly up to 4 lines)
                Surface(
                    shape = RoundedCornerShape(19.dp),
                    color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.68f),
                    border = BorderStroke(0.6.dp, MaterialTheme.colorScheme.outlineVariant),
                    modifier = Modifier
                        .weight(1f)
                        .heightIn(min = 38.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 14.dp, vertical = 9.dp),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        if (draft.isEmpty()) {
                            Text(
                                text = "输入消息...",
                                style = MaterialTheme.typography.bodyMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                maxLines = 1,
                            )
                        }
                        BasicTextField(
                            value = draft,
                            onValueChange = { draft = it },
                            maxLines = 4,
                            textStyle = MaterialTheme.typography.bodyMedium.copy(color = MaterialTheme.colorScheme.onSurface),
                            cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                val canSend = !sending && draft.isNotBlank()
                Surface(
                    shape = RoundedCornerShape(18.dp),
                    color = if (canSend) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant,
                    modifier = Modifier
                        .height(36.dp)
                        .clickable(enabled = canSend) {
                            val txt = draft
                            sending = true
                            scope.launch {
                                FerryRepository.sendChatMessage(session.id, txt, syncClipboard = !session.isNearby)
                                    .onSuccess { draft = "" }
                                    .onFailure { onToast(it.message ?: "发送失败") }
                                sending = false
                            }
                        },
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 14.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = "发送",
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            color = if (canSend) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }

    // Group Settings Bottom Sheet (Edit Name/Note, Policy Switches, Clear History, Leave/Delete Group)
    if (settingsOpen) {
        val lg = session.localGroup
        var editName by remember(lg?.name, session.name) { mutableStateOf(lg?.name ?: session.name) }
        var editNote by remember(lg?.note) { mutableStateOf(lg?.note ?: "") }
        var clipEnabled by remember(lg?.clipboardEnabled) { mutableStateOf(lg?.clipboardEnabled ?: session.isPersonal) }
        var autoAccept by remember(lg?.autoAcceptFiles) { mutableStateOf(lg?.autoAcceptFiles ?: false) }
        var allowSync by remember(lg?.allowConfigSync) { mutableStateOf(lg?.allowConfigSync ?: session.isPersonal) }
        var saving by remember { mutableStateOf(false) }

        ModalBottomSheet(
            onDismissRequest = { settingsOpen = false },
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
            shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
            containerColor = MaterialTheme.colorScheme.surface,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .padding(horizontal = 20.dp)
                    .padding(bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text("分组设置 · ${session.name}", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)

                if (!session.isNearby) {
                    OutlinedTextField(
                        value = editName,
                        onValueChange = { editName = it },
                        label = { Text("分组名称") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = editNote,
                        onValueChange = { editNote = it },
                        label = { Text("备注") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("组内剪切板互通", style = MaterialTheme.typography.bodyMedium)
                            Text("开启后本组消息自动写入剪切板", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Switch(checked = clipEnabled, onCheckedChange = { clipEnabled = it })
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("免确认静默收文件", style = MaterialTheme.typography.bodyMedium)
                            Text("组内设备发来文件直接接收保存", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Switch(checked = autoAccept, onCheckedChange = { autoAccept = it })
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("允许配置同步", style = MaterialTheme.typography.bodyMedium)
                            Text("允许组内设备互拉代理订阅与规则", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Switch(checked = allowSync, onCheckedChange = { allowSync = it })
                    }

                    Button(
                        enabled = !saving && editName.isNotBlank(),
                        onClick = {
                            saving = true
                            scope.launch {
                                FerryRepository.updateLocalGroup(
                                    id = session.id,
                                    name = editName,
                                    note = editNote,
                                    clipEnabled = clipEnabled,
                                    autoAccept = autoAccept,
                                    allowConfigSync = allowSync,
                                ).onSuccess {
                                    settingsOpen = false
                                    onToast("分组设置已保存")
                                }.onFailure {
                                    onToast(it.message ?: "保存失败")
                                }
                                saving = false
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(if (saving) "保存中..." else "保存设置")
                    }
                }

                HorizontalDivider(thickness = 0.6.dp, color = MaterialTheme.colorScheme.outlineVariant)

                OutlinedButton(
                    onClick = {
                        scope.launch {
                            FerryRepository.clearChatMessages(session.id)
                            settingsOpen = false
                            onToast("已清空本组聊天记录")
                        }
                    },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("清空本组本地记录")
                }

                if (!session.isPersonal && !session.isNearby) {
                    OutlinedButton(
                        onClick = {
                            scope.launch {
                                FerryRepository.deleteLocalGroup(session.id)
                                    .onSuccess {
                                        settingsOpen = false
                                        onDeletedGroup()
                                        onToast("已退出并删除本地分组「${session.name}」")
                                    }
                                    .onFailure { onToast(it.message ?: "退出失败") }
                            }
                        },
                        border = BorderStroke(1.dp, FerryRed.copy(alpha = 0.6f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text("退出 / 删除本地分组", color = FerryRed)
                    }
                }
            }
        }
    }
}

@Composable
private fun ChatRoomBubble(
    msg: ChatMessageEntry,
    isMe: Boolean,
    onCopy: (String) -> Unit,
    onOpenFile: (path: String, mime: String) -> Unit,
) {
    val firstFile = msg.fileBatch?.files?.firstOrNull()
    val bubbleBg = if (isMe) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface
    val textColor = if (isMe) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface
    val metaColor = MaterialTheme.colorScheme.onSurfaceVariant

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = if (isMe) Alignment.End else Alignment.Start,
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.padding(horizontal = 4.dp),
        ) {
            if (!isMe) {
                Text(msg.senderName, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.Medium, color = metaColor)
            }
            Text(fmtChatTime(msg.createdAt), style = MaterialTheme.typography.labelSmall, color = metaColor.copy(alpha = 0.78f))
            if (msg.kind == "clipboard") {
                Text("已同步剪切板", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary.copy(alpha = 0.85f))
            }
        }

        if (msg.kind == "file" && msg.fileBatch != null) {
            val statusText = when (msg.fileBatch.status) {
                "downloaded" -> if (firstFile != null && firstFile.localPath.isNotBlank() && !firstFile.existsOnDisk) "本地已清理" else "已落盘"
                "rejected" -> "已拒绝"
                "expired" -> "临时分享已结束"
                else -> "临时分享"
            }
            Surface(
                shape = RoundedCornerShape(14.dp),
                color = MaterialTheme.colorScheme.surface,
                border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
                modifier = Modifier
                    .widthIn(min = 180.dp, max = 280.dp)
                    .clickable(enabled = firstFile != null && firstFile.localPath.isNotBlank()) {
                        firstFile?.let { onOpenFile(it.localPath, it.mimeType.ifBlank { "*/*" }) }
                    },
            ) {
                Row(
                    modifier = Modifier.padding(11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(9.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(34.dp)
                            .clip(RoundedCornerShape(9.dp))
                            .background(FerryGreen.copy(alpha = 0.14f)),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Rounded.Description, null, tint = FerryGreen, modifier = Modifier.size(18.dp))
                    }
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = firstFile?.name ?: "文件卡片",
                            style = MaterialTheme.typography.bodySmall,
                            fontWeight = FontWeight.Medium,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = "${fmtBytes(firstFile?.size ?: 0L)} · $statusText",
                            style = MaterialTheme.typography.labelSmall,
                            color = metaColor,
                        )
                    }
                }
            }
        } else {
            Surface(
                shape = RoundedCornerShape(
                    topStart = 16.dp,
                    topEnd = 16.dp,
                    bottomStart = if (isMe) 16.dp else 4.dp,
                    bottomEnd = if (isMe) 4.dp else 16.dp,
                ),
                color = bubbleBg,
                border = if (isMe) null else BorderStroke(0.6.dp, MaterialTheme.colorScheme.outlineVariant),
                modifier = Modifier
                    .widthIn(max = 290.dp)
                    .clickable(enabled = msg.text.isNotBlank()) { onCopy(msg.text) },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 9.dp),
                    verticalAlignment = Alignment.Bottom,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = msg.text,
                        style = MaterialTheme.typography.bodyMedium,
                        color = textColor,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    Icon(
                        Icons.Rounded.ContentCopy,
                        "复制",
                        modifier = Modifier.size(13.dp),
                        tint = if (isMe) textColor.copy(alpha = 0.72f) else MaterialTheme.colorScheme.primary,
                    )
                }
            }
        }
    }
}

@Composable
private fun LocalReceiverCard(
    state: FerryUiState,
    onToast: (String) -> Unit,
) {
    val rx = state.receiver
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, if (rx.running) MaterialTheme.colorScheme.primary.copy(alpha = 0.45f) else MaterialTheme.colorScheme.outline),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(13.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    modifier = Modifier.weight(1f),
                ) {
                    Icon(
                        Icons.Rounded.WifiTethering,
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                        tint = if (rx.running) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Column {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text("允许本机接收", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                            if (rx.running && rx.pairPin.isNotBlank()) {
                                Surface(
                                    shape = RoundedCornerShape(6.dp),
                                    color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.7f),
                                    modifier = Modifier.clickable {
                                        FerryRepository.copyToAndroidClipboard(rx.pairPin)
                                        onToast("已复制本机配对码：${rx.pairPin}")
                                    },
                                ) {
                                    Text(
                                        text = "码 ${rx.pairPin}",
                                        style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace, fontWeight = FontWeight.Bold),
                                        color = MaterialTheme.colorScheme.primary,
                                        maxLines = 1,
                                        softWrap = false,
                                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                    )
                                }
                            }
                            if (rx.enabled) {
                                Surface(
                                    shape = RoundedCornerShape(6.dp),
                                    color = if (rx.keepAlive) FerryGreen.copy(alpha = 0.14f) else MaterialTheme.colorScheme.surfaceVariant,
                                    modifier = Modifier.clickable {
                                        val next = !rx.keepAlive
                                        FerryRepository.setReceiverKeepAlive(next)
                                        onToast(if (next) "已开启后台静默保活" else "已关闭后台保活")
                                    },
                                ) {
                                    Text(
                                        text = if (rx.keepAlive) "保活" else "未保活",
                                        style = MaterialTheme.typography.labelSmall,
                                        fontWeight = FontWeight.Medium,
                                        color = if (rx.keepAlive) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                        softWrap = false,
                                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                    )
                                }
                            }
                        }
                        Text(
                            text = if (rx.running) {
                                val ipStr = rx.lanIps.firstOrNull() ?: "局域网"
                                "$ipStr:${rx.port} · 待命接收"
                            } else {
                                rx.lastError.ifBlank { "已关闭接收监听" }
                            },
                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                Switch(
                    checked = rx.enabled,
                    onCheckedChange = { FerryRepository.setReceiverEnabled(it) },
                )
            }

            if (rx.enabled) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(9.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.7f))
                        .padding(3.dp),
                    horizontalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    listOf("nearby" to "附近可见", "groups" to "仅组内", "hidden" to "隐身").forEach { (id, lbl) ->
                        val active = rx.visibility == id
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(7.dp))
                                .background(if (active) MaterialTheme.colorScheme.surface else Color.Transparent)
                                .clickable { FerryRepository.setReceiverVisibility(id) }
                                .padding(vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = lbl,
                                style = MaterialTheme.typography.labelSmall,
                                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(9.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.7f))
                        .padding(3.dp),
                    horizontalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    listOf("confirm" to "弹窗确认", "auto_trusted" to "信任静默", "auto_all" to "全部静默").forEach { (id, lbl) ->
                        val active = rx.receiveMode == id
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(7.dp))
                                .background(if (active) MaterialTheme.colorScheme.surface else Color.Transparent)
                                .clickable { FerryRepository.setReceiverMode(id) }
                                .padding(vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = lbl,
                                style = MaterialTheme.typography.labelSmall,
                                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun formatLatestPreview(msg: ChatMessageEntry?): String {
    if (msg == null) return ""
    return if (msg.kind == "file") {
        val fname = msg.fileBatch?.files?.firstOrNull()?.name ?: "文件"
        "[文件] $fname"
    } else {
        "${msg.senderName}: ${msg.text.replace("\n", " ")}"
    }
}

private fun fmtBytes(n: Long): String {
    if (n <= 0) return "0 B"
    val units = arrayOf("B", "KB", "MB", "GB")
    var v = n.toDouble()
    var i = 0
    while (v >= 1024 && i < units.lastIndex) {
        v /= 1024
        i++
    }
    return String.format(Locale.US, if (v >= 100 || i == 0) "%.0f %s" else "%.1f %s", v, units[i])
}

private fun fmtChatTime(ms: Long): String {
    if (ms <= 0) return ""
    val ts = if (ms < 1_000_000_000_000L) ms * 1000L else ms
    return SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(ts))
}
