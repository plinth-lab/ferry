package com.plinthlab.ferry.ui.screens

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Android
import androidx.compose.material.icons.rounded.Apps
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CloudUpload
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.ContentPasteGo
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.FolderZip
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.rounded.LinkOff
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.Pin
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Radar
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import com.plinthlab.ferry.ui.theme.FerryRed
import androidx.compose.material.icons.rounded.WifiTethering
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material3.Switch
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.connect.NearbyLanPeer
import com.plinthlab.ferry.connect.SharedFileEntry
import com.plinthlab.ferry.core.AppInspector
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private data class FileKindMeta(val label: String, val icon: ImageVector, val color: Color)

private fun classifyFile(file: SharedFileEntry, defaultColor: Color): FileKindMeta {
    val ext = file.name.substringAfterLast('.', "").lowercase(Locale.US)
    return when {
        ext in setOf("apk", "apks", "xapk", "apkm") -> FileKindMeta(ext.uppercase(Locale.US), Icons.Rounded.Android, FerryGreen)
        file.mimeType.startsWith("image/") || ext in setOf("png", "jpg", "jpeg", "webp", "gif") ->
            FileKindMeta("图片", Icons.Rounded.Image, Color(0xFF0284C7))
        ext in setOf("zip", "tar", "gz", "tgz", "7z", "rar") ->
            FileKindMeta("压缩包", Icons.Rounded.FolderZip, FerryAmberDeep)
        file.mimeType.startsWith("video/") || ext in setOf("mp4", "mov", "mkv", "webm") ->
            FileKindMeta("视频", Icons.Rounded.Movie, Color(0xFF7C3AED))
        else -> FileKindMeta(if (ext.isNotBlank()) ext.uppercase(Locale.US).take(5) else "文件", Icons.Rounded.Description, defaultColor)
    }
}

@Composable
fun ConnectScreen(
    state: FerryUiState,
    onOpenScanTab: () -> Unit,
    onOpenToolsApps: () -> Unit,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var subTab by remember { mutableIntStateOf(0) } // 0 = 传文件, 1 = 分组剪切板
    var clipDraft by remember { mutableStateOf("") }
    var sendingClip by remember { mutableStateOf(false) }

    var fileQuery by remember { mutableStateOf("") }
    var downloadingId by remember { mutableStateOf("") }
    var downloadProgress by remember { mutableFloatStateOf(0f) }

    var renameSelfOpen by remember { mutableStateOf(false) }
    var selfNameDraft by remember(state.localDeviceName) { mutableStateOf(state.localDeviceName) }

    var pinDialogOpen by remember { mutableStateOf(false) }
    var manualIp by remember { mutableStateOf(state.hostIp.ifBlank { "192.168." }) }
    var manualPort by remember { mutableStateOf(state.hostPort.toString()) }
    var manualPin by remember { mutableStateOf("") }
    var pairing by remember { mutableStateOf(false) }

    // Pending picked URIs for SendTargetSheet (supports multi-host + nearby + AES-256)
    var pendingPickedUris by remember { mutableStateOf<List<Uri>>(emptyList()) }
    var directPeerTarget by remember { mutableStateOf<NearbyLanPeer?>(null) }

    val filePicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenMultipleDocuments()
    ) { uris ->
        if (uris.isNotEmpty()) {
            pendingPickedUris = uris
        }
    }

    LaunchedEffect(Unit) {
        if (state.nearbyPeers.isEmpty()) {
            FerryRepository.scanNearbyPeers()
        }
    }

    val unpairedNearby = remember(state.nearbyPeers, state.pairedHosts) {
        val pairedSet = state.pairedHosts.map { "${it.hostIp}:${it.hostPort}" }.toSet()
        state.nearbyPeers.filterNot { "${it.ip}:${it.port}" in pairedSet }
    }

    val filteredFiles = remember(state.sharedFiles, fileQuery) {
        val kw = fileQuery.trim().lowercase(Locale.US)
        if (kw.isEmpty()) state.sharedFiles
        else state.sharedFiles.filter {
            it.name.lowercase(Locale.US).contains(kw) || it.fromDeviceName.lowercase(Locale.US).contains(kw)
        }
    }

    val activeHost = state.pairedHosts.firstOrNull { it.id == state.activeHostId }
    val groupClipEnabled = state.desktopInfo?.clipboardEnabled ?: activeHost?.clipboardEnabled ?: false

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // 1. Compact Header + Local Device Naming Pill
        item {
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
                    Text("设备互联", style = MaterialTheme.typography.headlineSmall)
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
                Row {
                    IconButton(
                        enabled = !state.scanningNearby,
                        onClick = {
                            scope.launch {
                                val peers = FerryRepository.scanNearbyPeers()
                                onToast("附近扫描完成，发现 ${peers.size} 台设备")
                            }
                        },
                    ) {
                        if (state.scanningNearby) {
                            CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                        } else {
                            Icon(Icons.Rounded.Radar, "扫描附近")
                        }
                    }
                    if (state.paired) {
                        IconButton(onClick = { scope.launch { FerryRepository.refreshDesktopAll() } }) {
                            Icon(Icons.Rounded.Refresh, "刷新")
                        }
                    }
                }
            }
        }

        // 1.5 Embedded LAN Receiver Card (Android <-> Android & PC -> Android)
        item {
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
                                                onToast("已复制本机验证码：${rx.pairPin}")
                                            },
                                        ) {
                                            Text(
                                                text = "码 ${rx.pairPin}",
                                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace, fontWeight = FontWeight.Bold),
                                                color = MaterialTheme.colorScheme.primary,
                                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                            )
                                        }
                                    }
                                }
                                Text(
                                    text = if (rx.running) {
                                        val ipStr = rx.lanIps.firstOrNull() ?: "局域网"
                                        "$ipStr:${rx.port} · 可接收其他手机与电脑文件"
                                    } else {
                                        rx.lastError.ifBlank { "已关闭，其他设备无法向本机发文件" }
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
                            modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            FilterChipPill(
                                label = if (rx.keepAliveRunning) "后台保活中" else "后台保活",
                                selected = rx.keepAlive,
                                onClick = {
                                    val next = !rx.keepAlive
                                    FerryRepository.setReceiverKeepAlive(next)
                                    onToast(if (next) "已开启前台静默保活，切后台也可接收文件" else "已关闭后台保活")
                                },
                            )
                            listOf("nearby" to "附近可见", "groups" to "仅组内", "hidden" to "隐身").forEach { (id, lbl) ->
                                FilterChipPill(
                                    label = lbl,
                                    selected = rx.visibility == id,
                                    onClick = { FerryRepository.setReceiverVisibility(id) },
                                )
                            }
                            listOf("confirm" to "弹窗确认", "auto_trusted" to "信任静默", "auto_all" to "全部静默").forEach { (id, lbl) ->
                                FilterChipPill(
                                    label = lbl,
                                    selected = rx.receiveMode == id,
                                    onClick = { FerryRepository.setReceiverMode(id) },
                                )
                            }
                        }
                    }
                }
            }
        }

        // 1.6 Locally Received Files (from other Android phones or PC)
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
                        Text(
                            text = "本机已接收 (${state.localReceivedFiles.size})",
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.Bold,
                        )
                        state.localReceivedFiles.take(12).forEach { lf ->
                            val isApk = lf.name.endsWith(".apk", ignoreCase = true)
                            val diskFile = File(lf.storedPath)
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(11.dp))
                                    .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f))
                                    .padding(horizontal = 10.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    Text(lf.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    Row(horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
                                        if (lf.encrypted) DetailPill("已解密", MaterialTheme.colorScheme.primary)
                                        if (lf.fromPublic) DetailPill("非组内", FerryAmberDeep)
                                        Text(
                                            text = "${fmtBytes(lf.size)} · ${lf.fromDeviceName}",
                                            style = MaterialTheme.typography.labelSmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                                FilledTonalButton(
                                    onClick = {
                                        if (!diskFile.exists()) {
                                            onToast("文件已不存在")
                                            return@FilledTonalButton
                                        }
                                        if (isApk) {
                                            runCatching { AppInspector.installApk(context, diskFile) }
                                                .onFailure { onToast("安装失败: ${it.message}") }
                                        } else {
                                            scope.launch {
                                                runCatching {
                                                    val saved = saveToDownloads(context, diskFile, lf.name, lf.mimeType.ifBlank { "application/octet-stream" })
                                                    onToast("已保存到 $saved")
                                                }.onFailure {
                                                    runCatching { AppInspector.openFileWithSystem(context, diskFile, lf.mimeType.ifBlank { "*/*" }) }
                                                        .onFailure { e -> onToast("打开失败: ${e.message}") }
                                                }
                                            }
                                        }
                                    },
                                    shape = RoundedCornerShape(9.dp),
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                ) {
                                    Text(if (isApk) "安装" else "存下载", style = MaterialTheme.typography.labelMedium)
                                }
                                IconButton(
                                    onClick = {
                                        scope.launch {
                                            FerryRepository.deleteLocalReceivedFile(lf.id)
                                            onToast("已删除 ${lf.name}")
                                        }
                                    },
                                    modifier = Modifier.size(30.dp),
                                ) {
                                    Icon(Icons.Rounded.DeleteOutline, "删除", modifier = Modifier.size(17.dp), tint = FerryRed)
                                }
                            }
                        }
                    }
                }
            }
        }

        // 2. Paired Devices (Multi-Host) Card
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
                            text = "已授权设备 (${state.pairedHosts.size})",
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
                                Text("扫码", style = MaterialTheme.typography.labelMedium)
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
                                Icon(Icons.Rounded.Add, null, modifier = Modifier.size(15.dp))
                                Spacer(Modifier.width(3.dp))
                                Text("验证码", style = MaterialTheme.typography.labelMedium)
                            }
                        }
                    }

                    if (state.pairedHosts.isEmpty()) {
                        Text(
                            text = "扫码或输入电脑端群验证码加入，也可直接在下方给附近设备传文件。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else {
                        // Horizontal pills if multiple paired hosts
                        if (state.pairedHosts.size > 1) {
                            Row(
                                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                state.pairedHosts.forEach { h ->
                                    val selected = h.id == state.activeHostId
                                    FilterChipPill(
                                        label = "${h.name} · ${h.groupName}",
                                        selected = selected,
                                        onClick = { FerryRepository.selectPairedHost(h.id) },
                                    )
                                }
                            }
                        }

                        // Active host status strip
                        if (activeHost != null) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(11.dp))
                                    .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f))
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
                                    Column {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            Text(activeHost.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                            Box(
                                                modifier = Modifier
                                                    .size(7.dp)
                                                    .clip(CircleShape)
                                                    .background(if (state.desktopOnline) FerryGreen else Color(0xFF94A3B8))
                                            )
                                            DetailPill(activeHost.groupName, MaterialTheme.colorScheme.primary)
                                        }
                                        Text(
                                            text = "${activeHost.hostIp}:${activeHost.hostPort} · ${if (state.desktopOnline) "在线" else "离线"}",
                                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                }
                                IconButton(
                                    onClick = {
                                        FerryRepository.removePairedHost(activeHost.id)
                                        onToast("已移除 ${activeHost.name}")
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

        // 3. Nearby Discovered Devices (Unpaired LAN Peers)
        if (unpairedNearby.isNotEmpty()) {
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
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Icon(Icons.Rounded.Radar, null, modifier = Modifier.size(16.dp), tint = FerryAmberDeep)
                            Text("附近设备 (${unpairedNearby.size})", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                        }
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
                                        text = "${peer.platform} · ${peer.ip}:${peer.port}",
                                        style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                FilledTonalButton(
                                    onClick = {
                                        directPeerTarget = peer
                                        filePicker.launch(arrayOf("*/*"))
                                    },
                                    shape = RoundedCornerShape(9.dp),
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                ) {
                                    Text("传文件", style = MaterialTheme.typography.labelMedium)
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
                                    Icon(Icons.Rounded.PersonAdd, "输验证码入组", modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
                                }
                            }
                        }
                    }
                }
            }
        }

        // 4. Quick File Send Strip (works for paired OR nearby peers!)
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
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Button(
                            onClick = {
                                directPeerTarget = null
                                filePicker.launch(arrayOf("*/*"))
                            },
                            enabled = state.uploadProgress == null,
                            shape = RoundedCornerShape(11.dp),
                            modifier = Modifier.weight(1.2f),
                        ) {
                            Icon(Icons.Rounded.CloudUpload, null, modifier = Modifier.size(17.dp))
                            Spacer(Modifier.width(5.dp))
                            Text("互联发文件", maxLines = 1)
                        }
                        FilledTonalButton(
                            onClick = onOpenToolsApps,
                            shape = RoundedCornerShape(11.dp),
                            modifier = Modifier.weight(1f),
                        ) {
                            Icon(Icons.Rounded.Apps, null, modifier = Modifier.size(17.dp))
                            Spacer(Modifier.width(5.dp))
                            Text("发已装应用", maxLines = 1)
                        }
                    }
                    if (state.uploadProgress != null) {
                        LinearProgressIndicator(
                            progress = { state.uploadProgress },
                            modifier = Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(4.dp)),
                        )
                        Text(
                            text = "${state.uploadLabel} (${(state.uploadProgress * 100).toInt()}%)",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        }

        // 5. Sub-Tabs for Active Paired Host (Files & Per-Group Clipboard)
        if (state.paired) {
            item {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant)
                        .padding(4.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    listOf(
                        0 to "互传文件 (${state.sharedFiles.size})",
                        1 to "组剪切板 (${state.clipboardItems.size})",
                    ).forEach { (idx, label) ->
                        val active = subTab == idx
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(9.dp))
                                .background(if (active) MaterialTheme.colorScheme.surface else Color.Transparent)
                                .clickable { subTab = idx }
                                .padding(vertical = 8.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = label,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                                color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }

            if (subTab == 0) {
                if (state.sharedFiles.size > 3) {
                    item {
                        OutlinedTextField(
                            value = fileQuery,
                            onValueChange = { fileQuery = it },
                            placeholder = { Text("搜索文件名...", maxLines = 1) },
                            leadingIcon = { Icon(Icons.Rounded.Search, null, modifier = Modifier.size(17.dp)) },
                            trailingIcon = {
                                if (fileQuery.isNotEmpty()) {
                                    IconButton(onClick = { fileQuery = "" }) {
                                        Icon(Icons.Rounded.Close, "清空", modifier = Modifier.size(16.dp))
                                    }
                                }
                            },
                            singleLine = true,
                            shape = RoundedCornerShape(11.dp),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                if (filteredFiles.isEmpty()) {
                    item { EmptyHintCard("暂无互传文件记录。") }
                } else {
                    items(filteredFiles, key = { it.id }) { file ->
                        val isApk = file.name.endsWith(".apk", ignoreCase = true)
                        val busy = downloadingId == file.id
                        val kind = classifyFile(file, MaterialTheme.colorScheme.onSurfaceVariant)
                        val cachedLocal = File(File(context.cacheDir, "downloads"), file.name)
                        val alreadyCached = cachedLocal.exists() && cachedLocal.length() == file.size && file.size > 0

                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(12.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(36.dp)
                                            .clip(RoundedCornerShape(10.dp))
                                            .background(kind.color.copy(alpha = 0.13f)),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Icon(kind.icon, null, tint = kind.color, modifier = Modifier.size(19.dp))
                                    }
                                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                        Text(file.name, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            DetailPill(kind.label, kind.color)
                                            Text(
                                                text = "${fmtBytes(file.size)} · ${file.fromDeviceName}",
                                                style = MaterialTheme.typography.labelSmall,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                                        if (!isApk && alreadyCached && !busy) {
                                            IconButton(
                                                onClick = {
                                                    runCatching { AppInspector.openFileWithSystem(context, cachedLocal, file.mimeType) }
                                                        .onFailure { onToast("打开失败: ${it.message}") }
                                                },
                                                modifier = Modifier.size(32.dp),
                                            ) {
                                                Icon(Icons.AutoMirrored.Rounded.OpenInNew, "打开", modifier = Modifier.size(17.dp), tint = MaterialTheme.colorScheme.primary)
                                            }
                                        }
                                        FilledTonalButton(
                                            enabled = downloadingId.isEmpty(),
                                            onClick = {
                                                downloadingId = file.id
                                                downloadProgress = 0f
                                                scope.launch {
                                                    handleDownloadOrInstall(
                                                        context = context,
                                                        state = state,
                                                        file = file,
                                                        isApk = isApk,
                                                        onProgress = { p -> downloadProgress = p },
                                                        onToast = onToast,
                                                    )
                                                    downloadingId = ""
                                                    downloadProgress = 0f
                                                }
                                            },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 5.dp),
                                            shape = RoundedCornerShape(9.dp),
                                        ) {
                                            if (busy) {
                                                Text("${(downloadProgress * 100).toInt()}%", style = MaterialTheme.typography.labelMedium)
                                            } else {
                                                Icon(if (isApk) Icons.Rounded.Android else Icons.Rounded.Download, null, modifier = Modifier.size(15.dp))
                                                Spacer(Modifier.width(4.dp))
                                                Text(if (isApk) "安装" else "保存", style = MaterialTheme.typography.labelMedium)
                                            }
                                        }
                                    }
                                }
                                if (busy) {
                                    LinearProgressIndicator(
                                        progress = { downloadProgress },
                                        modifier = Modifier.fillMaxWidth().height(5.dp).clip(RoundedCornerShape(3.dp)),
                                    )
                                }
                            }
                        }
                    }
                }
            } else {
                // Group-isolated Clipboard Tab
                if (!groupClipEnabled) {
                    item {
                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(20.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(Icons.Rounded.Lock, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp))
                                Text("当前分组未开启剪切板分享", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "如需共享剪切板，请在电脑端「${activeHost?.groupName ?: "对应分组"}」开启。",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                } else {
                    item {
                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    OutlinedTextField(
                                        value = clipDraft,
                                        onValueChange = { clipDraft = it },
                                        placeholder = { Text("发往 ${activeHost?.groupName ?: "当前组"}...", maxLines = 1) },
                                        maxLines = 3,
                                        shape = RoundedCornerShape(11.dp),
                                        modifier = Modifier.weight(1f),
                                    )
                                    FilledTonalButton(
                                        enabled = !sendingClip && clipDraft.isNotBlank(),
                                        onClick = {
                                            val txt = clipDraft
                                            sendingClip = true
                                            scope.launch {
                                                FerryRepository.pushClipboardToDesktop(txt)
                                                    .onSuccess {
                                                        clipDraft = ""
                                                        onToast("已发送")
                                                    }
                                                    .onFailure { onToast("发送失败: ${it.message}") }
                                                sendingClip = false
                                            }
                                        },
                                        contentPadding = PaddingValues(11.dp),
                                        shape = RoundedCornerShape(11.dp),
                                    ) {
                                        Icon(Icons.AutoMirrored.Rounded.Send, "发送", modifier = Modifier.size(18.dp))
                                    }
                                }
                                OutlinedButton(
                                    onClick = {
                                        val txt = FerryRepository.readAndroidClipboard()
                                        if (txt.isBlank()) {
                                            onToast("手机剪切板为空")
                                        } else {
                                            sendingClip = true
                                            scope.launch {
                                                FerryRepository.pushClipboardToDesktop(txt)
                                                    .onSuccess { onToast("已推送手机剪切板") }
                                                    .onFailure { onToast("发送失败: ${it.message}") }
                                                sendingClip = false
                                            }
                                        }
                                    },
                                    enabled = !sendingClip,
                                    shape = RoundedCornerShape(10.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                ) {
                                    Icon(Icons.Rounded.ContentPasteGo, null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(5.dp))
                                    Text("推送手机当前剪切板")
                                }
                            }
                        }
                    }

                    if (state.clipboardItems.isEmpty()) {
                        item { EmptyHintCard("暂无本组剪切板记录。") }
                    } else {
                        items(state.clipboardItems, key = { it.id }) { entry ->
                            Surface(
                                shape = RoundedCornerShape(13.dp),
                                color = MaterialTheme.colorScheme.surface,
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                                modifier = Modifier.clickable {
                                    FerryRepository.copyToAndroidClipboard(entry.content)
                                    onToast("已复制到手机剪切板")
                                },
                            ) {
                                Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                                    Text(entry.content, style = MaterialTheme.typography.bodyMedium, maxLines = 5, overflow = TextOverflow.Ellipsis)
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            text = "${entry.fromDeviceName} · ${fmtShortTime(entry.createdAt)}",
                                            style = MaterialTheme.typography.labelSmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                        Icon(Icons.Rounded.ContentCopy, "复制", modifier = Modifier.size(14.dp), tint = MaterialTheme.colorScheme.primary)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }

        item { Spacer(Modifier.height(12.dp)) }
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

    // Manual PIN / Group Verification Code dialog
    if (pinDialogOpen) {
        AlertDialog(
            onDismissRequest = { if (!pairing) pinDialogOpen = false },
            title = { Text("输入验证码加入分组") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedTextField(
                        value = manualIp,
                        onValueChange = { manualIp = it },
                        label = { Text("对方局域网 IP") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = manualPort,
                        onValueChange = { manualPort = it },
                        label = { Text("端口（默认 19095）") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = manualPin,
                        onValueChange = { manualPin = it },
                        label = { Text("6 位群验证码") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !pairing && manualIp.isNotBlank() && manualPin.isNotBlank(),
                    onClick = {
                        pairing = true
                        scope.launch {
                            FerryRepository.pairWithDesktop(
                                ip = manualIp.trim(),
                                port = manualPort.toIntOrNull() ?: 19095,
                                pin = manualPin.trim(),
                            ).onSuccess { host ->
                                pinDialogOpen = false
                                manualPin = ""
                                onToast("已加入：$host")
                            }.onFailure {
                                onToast("加入失败: ${it.message}")
                            }
                            pairing = false
                        }
                    },
                ) { Text(if (pairing) "验证中..." else "加入") }
            },
            dismissButton = {
                TextButton(enabled = !pairing, onClick = { pinDialogOpen = false }) { Text("取消") }
            },
        )
    }

    // SendTargetSheet after picking files
    if (pendingPickedUris.isNotEmpty()) {
        val uris = pendingPickedUris
        val preset = directPeerTarget
        val sheetState = if (preset != null && state.nearbyPeers.none { it.id == preset.id }) {
            state.copy(nearbyPeers = state.nearbyPeers + preset)
        } else state
        SendTargetSheet(
            title = "已选 ${uris.size} 个文件",
            state = sheetState,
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

private suspend fun handleDownloadOrInstall(
    context: Context,
    state: FerryUiState,
    file: SharedFileEntry,
    isApk: Boolean,
    onProgress: (Float) -> Unit,
    onToast: (String) -> Unit,
) {
    try {
        val dlDir = File(context.cacheDir, "downloads").apply { mkdirs() }
        val dst = File(dlDir, file.name)
        if (!dst.exists() || dst.length() != file.size || file.size <= 0) {
            FerryRepository.connectClient.downloadFileTo(
                ip = state.hostIp,
                port = state.hostPort,
                token = FerryRepository.prefs.deviceToken,
                fileId = file.id,
                destFile = dst,
                onProgress = onProgress,
            )
        }
        if (isApk) {
            AppInspector.installApk(context, dst)
        } else {
            val savedPath = saveToDownloads(context, dst, file.name, file.mimeType)
            onToast("已保存到 $savedPath")
        }
    } catch (e: Exception) {
        onToast("下载失败: ${e.message}")
    }
}

private suspend fun saveToDownloads(context: Context, src: File, name: String, mimeType: String): String =
    withContext(Dispatchers.IO) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val cv = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, name)
                put(MediaStore.Downloads.MIME_TYPE, mimeType.ifBlank { "application/octet-stream" })
                put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/Ferry")
            }
            val uri = context.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, cv)
                ?: throw IllegalStateException("无法写入系统下载目录")
            context.contentResolver.openOutputStream(uri)?.use { out ->
                src.inputStream().use { it.copyTo(out) }
            }
            "Downloads/Ferry/$name"
        } else {
            @Suppress("DEPRECATION")
            val dir = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "Ferry")
            dir.mkdirs()
            val out = File(dir, name)
            src.copyTo(out, overwrite = true)
            out.absolutePath
        }
    }

@Composable
private fun EmptyHintCard(text: String) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
    ) {
        Box(
            modifier = Modifier.fillMaxWidth().padding(20.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(text = text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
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

private fun fmtShortTime(ms: Long): String {
    if (ms <= 0) return "--"
    val ts = if (ms < 1_000_000_000_000L) ms * 1000L else ms
    return SimpleDateFormat("HH:mm:ss", Locale.getDefault()).format(Date(ts))
}
