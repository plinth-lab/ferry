package com.plinthlab.ferry.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Android
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.CloudUpload
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.RadioButtonUnchecked
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.core.AppComponentItem
import com.plinthlab.ferry.core.AppFullDetail
import com.plinthlab.ferry.core.AppInspector
import com.plinthlab.ferry.core.AppItemSummary
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AppDetailSheet(
    app: AppItemSummary,
    state: FerryUiState,
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    var detail by remember(app.packageName) { mutableStateOf<AppFullDetail?>(null) }
    var innerTab by remember(app.packageName) { mutableIntStateOf(0) } // 0=概览与签名, 1=权限, 2=组件
    var busyLabel by remember { mutableStateOf("") }
    var showSendSheet by remember { mutableStateOf(false) }
    var permQuery by remember { mutableStateOf("") }
    var compGroup by remember { mutableIntStateOf(0) } // 0=Activity, 1=Service, 2=Receiver, 3=Provider

    LaunchedEffect(app.packageName) {
        detail = AppInspector.loadAppDetail(context, app)
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.background,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .fillMaxHeight(0.88f)
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // App Identity Header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                LazyAppIcon(packageName = app.packageName, label = app.label, boxSize = 52, corner = 14)
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Text(
                        text = app.label,
                        style = MaterialTheme.typography.titleMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        modifier = Modifier.clickable {
                            FerryRepository.copyToAndroidClipboard(app.packageName)
                            onToast("已复制包名：${app.packageName}")
                        },
                    ) {
                        Text(
                            text = app.packageName,
                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Icon(Icons.Rounded.ContentCopy, null, modifier = Modifier.size(12.dp), tint = MaterialTheme.colorScheme.primary)
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        DetailPill("v${app.versionName} (${app.versionCode})", MaterialTheme.colorScheme.primary)
                        DetailPill(fmtToolBytes(app.totalApkSize), FerryGreen)
                        if (app.isSplit) {
                            DetailPill("Split ×${app.splitCount + 1}", FerryAmberDeep)
                        }
                        if (app.isSystem) {
                            DetailPill("系统", MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            }

            // Compact 3-Channel Action Grid (Interconnect / System Share / Save Local) + Lightweight System Icons
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ActionTile(
                    icon = Icons.Rounded.LaptopMac,
                    label = "互联发送",
                    highlight = state.paired || state.nearbyPeers.isNotEmpty(),
                    enabled = busyLabel.isEmpty(),
                    modifier = Modifier.weight(1f),
                    onClick = { showSendSheet = true },
                )
                ActionTile(
                    icon = Icons.Rounded.Share,
                    label = "系统分享",
                    enabled = busyLabel.isEmpty(),
                    modifier = Modifier.weight(1f),
                    onClick = {
                        busyLabel = "准备分享..."
                        scope.launch {
                            runCatching { AppInspector.exportAppPackage(context, app, saveToPublicDownloads = false) }
                                .onSuccess { res ->
                                    val mime = if (res.isBundle) "application/zip" else "application/vnd.android.package-archive"
                                    AppInspector.shareFile(context, res.cacheFile, mime)
                                }
                                .onFailure { onToast("分享失败: ${it.message}") }
                            busyLabel = ""
                        }
                    },
                )
                ActionTile(
                    icon = Icons.Rounded.Download,
                    label = if (app.isSplit) "存 APKS" else "存到本地",
                    enabled = busyLabel.isEmpty(),
                    modifier = Modifier.weight(1f),
                    onClick = {
                        busyLabel = "正在提取..."
                        scope.launch {
                            runCatching { AppInspector.exportAppPackage(context, app, saveToPublicDownloads = true) }
                                .onSuccess { res -> onToast("已导出：${res.savedDisplayPath}") }
                                .onFailure { onToast("提取失败: ${it.message}") }
                            busyLabel = ""
                        }
                    },
                )
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(0.dp)) {
                        IconButton(
                            onClick = {
                                if (!AppInspector.launchApp(context, app.packageName)) onToast("无默认启动入口")
                            },
                            modifier = Modifier.size(32.dp),
                        ) {
                            Icon(Icons.AutoMirrored.Rounded.OpenInNew, "打开", modifier = Modifier.size(17.dp))
                        }
                        IconButton(
                            onClick = { AppInspector.openAppSettings(context, app.packageName) },
                            modifier = Modifier.size(32.dp),
                        ) {
                            Icon(Icons.Rounded.Settings, "系统详情", modifier = Modifier.size(17.dp))
                        }
                        if (!app.isSystem) {
                            IconButton(
                                onClick = { AppInspector.uninstallApp(context, app.packageName) },
                                modifier = Modifier.size(32.dp),
                            ) {
                                Icon(Icons.Rounded.DeleteOutline, "卸载", modifier = Modifier.size(17.dp), tint = FerryRed)
                            }
                        }
                    }
                }
            }

            if (busyLabel.isNotEmpty()) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.55f))
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                ) {
                    CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp)
                    Text(busyLabel, style = MaterialTheme.typography.labelMedium)
                }
            }

            // Inner Segmented Tabs
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(11.dp))
                    .background(MaterialTheme.colorScheme.surfaceVariant)
                    .padding(3.dp),
                horizontalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                val permCnt = detail?.permissions?.size ?: 0
                val compCnt = (detail?.activities?.size ?: 0) + (detail?.services?.size ?: 0) +
                    (detail?.receivers?.size ?: 0) + (detail?.providers?.size ?: 0)
                listOf(
                    0 to "概览与签名",
                    1 to "权限 ($permCnt)",
                    2 to "组件 ($compCnt)",
                ).forEach { (idx, label) ->
                    val active = innerTab == idx
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(8.dp))
                            .background(if (active) MaterialTheme.colorScheme.surface else Color.Transparent)
                            .clickable { innerTab = idx }
                            .padding(vertical = 7.dp),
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

            // Body Content
            val d = detail
            if (d == null) {
                Box(
                    modifier = Modifier.fillMaxWidth().weight(1f),
                    contentAlignment = Alignment.Center,
                ) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        CircularProgressIndicator(modifier = Modifier.size(26.dp), strokeWidth = 2.5.dp)
                        Text("正在解析签名、APK 哈希与组件清单...", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            } else {
                when (innerTab) {
                    0 -> OverviewSignatureTab(d, onToast)
                    1 -> PermissionsTab(d, permQuery, { permQuery = it }, onToast)
                    2 -> ComponentsTab(
                        detail = d,
                        compGroup = compGroup,
                        onSelectGroup = { compGroup = it },
                        onLaunchActivity = { actName ->
                            AppInspector.launchExportedActivity(context, app.packageName, actName)
                                .onFailure { onToast("拉起失败: ${it.message}") }
                        },
                        onToast = onToast,
                    )
                }
            }
        }
    }

    if (showSendSheet) {
        SendTargetSheet(
            title = "${app.label} (${fmtToolBytes(app.totalApkSize)})",
            state = state,
            onDismiss = { showSendSheet = false },
            onToast = onToast,
            onConfirm = { target, encrypted, passcode ->
                showSendSheet = false
                busyLabel = if (encrypted) "等待 ${target.name} 输入提取码 $passcode..." else "等待 ${target.name} 确认..."
                scope.launch {
                    runCatching {
                        val res = AppInspector.exportAppPackage(context, app, saveToPublicDownloads = false)
                        val mime = if (res.isBundle) "application/zip" else "application/vnd.android.package-archive"
                        FerryRepository.sendLocalFileToPeer(
                            targetIp = target.ip,
                            targetPort = target.port,
                            deviceToken = target.deviceToken,
                            file = res.cacheFile,
                            displayName = res.fileName,
                            mimeType = mime,
                            encrypted = encrypted,
                            passcode = passcode,
                        ).getOrThrow()
                        res
                    }.onSuccess { res ->
                        onToast("已发送至 ${target.name}：${res.fileName}")
                    }.onFailure {
                        onToast("发送失败: ${it.message}")
                    }
                    busyLabel = ""
                }
            },
        )
    }
}

@Composable
private fun OverviewSignatureTab(
    d: AppFullDetail,
    onToast: (String) -> Unit,
) {
    LazyColumn(
        modifier = Modifier.fillMaxWidth(),
        contentPadding = PaddingValues(bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
            InfoSectionCard("基础信息") {
                InfoKVRow("SDK 版本", "minSdk ${d.summary.minSdk} · targetSdk ${d.summary.targetSdk}", onToast)
                InfoKVRow("首次安装", fmtFullDate(d.summary.firstInstallTime), onToast)
                InfoKVRow("最近更新", fmtFullDate(d.summary.lastUpdateTime), onToast)
                if (d.summary.installerPackage.isNotBlank()) {
                    InfoKVRow("安装来源", d.summary.installerPackage, onToast)
                }
                InfoKVRow("主 APK 路径", d.summary.sourceDir, onToast, mono = true)
                if (d.summary.splitSourceDirs.isNotEmpty()) {
                    InfoKVRow("Split 分包 (${d.summary.splitSourceDirs.size})", d.summary.splitSourceDirs.joinToString("\n"), onToast, mono = true)
                }
                InfoKVRow("数据目录", d.dataDir, onToast, mono = true)
                InfoKVRow("Native Libs", d.nativeLibDir, onToast, mono = true)
            }
        }
        item {
            InfoSectionCard("应用签名证书（点击任意项复制）") {
                InfoKVRow("SHA-256", d.sha256, onToast, mono = true)
                InfoKVRow("SHA-1", d.sha1, onToast, mono = true)
                InfoKVRow("MD5", d.md5, onToast, mono = true)
                InfoKVRow("Subject", d.certSubject, onToast, mono = true)
                InfoKVRow("Issuer", d.certIssuer, onToast, mono = true)
            }
        }
        item {
            InfoSectionCard("主 APK 文件校验值") {
                InfoKVRow("APK MD5", d.apkMd5, onToast, mono = true)
                InfoKVRow("APK SHA-256", d.apkSha256, onToast, mono = true)
            }
        }
    }
}

@Composable
private fun PermissionsTab(
    d: AppFullDetail,
    query: String,
    onQueryChange: (String) -> Unit,
    onToast: (String) -> Unit,
) {
    val filtered = remember(d.permissions, query) {
        val kw = query.trim().lowercase(Locale.US)
        if (kw.isEmpty()) d.permissions else d.permissions.filter { it.name.lowercase(Locale.US).contains(kw) }
    }
    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(
            value = query,
            onValueChange = onQueryChange,
            placeholder = { Text("过滤权限名...") },
            leadingIcon = { Icon(Icons.Rounded.Search, null, modifier = Modifier.size(18.dp)) },
            singleLine = true,
            shape = RoundedCornerShape(11.dp),
            modifier = Modifier.fillMaxWidth(),
        )
        LazyColumn(
            modifier = Modifier.fillMaxWidth(),
            contentPadding = PaddingValues(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (filtered.isEmpty()) {
                item {
                    Text(
                        "无匹配权限",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            } else {
                items(filtered, key = { it.name }) { perm ->
                    Surface(
                        shape = RoundedCornerShape(11.dp),
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                        modifier = Modifier.clickable {
                            FerryRepository.copyToAndroidClipboard(perm.name)
                            onToast("已复制：${perm.name}")
                        },
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(9.dp),
                        ) {
                            Icon(
                                imageVector = if (perm.granted) Icons.Rounded.CheckCircle else Icons.Rounded.RadioButtonUnchecked,
                                contentDescription = null,
                                tint = if (perm.granted) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f),
                                modifier = Modifier.size(16.dp),
                            )
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = perm.name.substringAfterLast('.'),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                Text(
                                    text = perm.name,
                                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            DetailPill(
                                text = if (perm.granted) "已授予" else "未授予",
                                color = if (perm.granted) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ComponentsTab(
    detail: AppFullDetail,
    compGroup: Int,
    onSelectGroup: (Int) -> Unit,
    onLaunchActivity: (String) -> Unit,
    onToast: (String) -> Unit,
) {
    val groups = listOf(
        0 to ("Activity" to detail.activities),
        1 to ("Service" to detail.services),
        2 to ("Receiver" to detail.receivers),
        3 to ("Provider" to detail.providers),
    )
    val currentItems: List<AppComponentItem> = groups.firstOrNull { it.first == compGroup }?.second?.second ?: emptyList()

    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            groups.forEach { (idx, pair) ->
                val active = compGroup == idx
                Surface(
                    shape = RoundedCornerShape(9.dp),
                    color = if (active) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surface,
                    border = BorderStroke(1.dp, if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant),
                    modifier = Modifier.weight(1f).clickable { onSelectGroup(idx) },
                ) {
                    Column(
                        modifier = Modifier.padding(vertical = 6.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(pair.first, style = MaterialTheme.typography.labelSmall, fontWeight = if (active) FontWeight.Bold else FontWeight.Medium)
                        Text("${pair.second.size}", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }

        LazyColumn(
            modifier = Modifier.fillMaxWidth(),
            contentPadding = PaddingValues(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (currentItems.isEmpty()) {
                item {
                    Text(
                        "该类别无声明组件",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            } else {
                items(currentItems, key = { it.name }) { comp ->
                    Surface(
                        shape = RoundedCornerShape(11.dp),
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                        modifier = Modifier.clickable {
                            FerryRepository.copyToAndroidClipboard(comp.name)
                            onToast("已复制组件名：${comp.name}")
                        },
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(
                                        text = comp.shortName,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f, fill = false),
                                    )
                                    if (comp.exported) {
                                        DetailPill("exported", FerryGreen)
                                    }
                                }
                                Text(
                                    text = comp.name,
                                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            if (compGroup == 0 && comp.exported) {
                                IconButton(
                                    onClick = { onLaunchActivity(comp.name) },
                                    modifier = Modifier.size(32.dp),
                                ) {
                                    Icon(Icons.Rounded.PlayArrow, "直接拉起", tint = MaterialTheme.colorScheme.primary)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ActionTile(
    icon: ImageVector,
    label: String,
    highlight: Boolean = false,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = if (highlight) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surface,
        border = BorderStroke(
            1.dp,
            if (highlight) MaterialTheme.colorScheme.primary.copy(alpha = 0.45f) else MaterialTheme.colorScheme.outline,
        ),
        modifier = modifier.clickable(enabled = enabled, onClick = onClick),
    ) {
        Column(
            modifier = Modifier.padding(vertical = 10.dp, horizontal = 6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Icon(
                imageVector = icon,
                contentDescription = label,
                tint = if (highlight) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.size(20.dp),
            )
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                color = if (highlight) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun InfoSectionCard(title: String, content: @Composable () -> Unit) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(13.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            content()
        }
    }
}

@Composable
private fun InfoKVRow(
    label: String,
    value: String,
    onToast: (String) -> Unit,
    mono: Boolean = false,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(6.dp))
            .clickable {
                FerryRepository.copyToAndroidClipboard(value)
                onToast("已复制 $label")
            }
            .padding(vertical = 2.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(
            text = value,
            style = if (mono) MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace) else MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurface,
        )
    }
}

@Composable
internal fun DetailPill(text: String, color: Color) {
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(6.dp))
            .background(color.copy(alpha = 0.13f))
            .padding(horizontal = 6.dp, vertical = 2.dp),
    ) {
        Text(
            text = text,
            style = MaterialTheme.typography.labelSmall,
            color = color,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
    }
}

internal fun fmtToolBytes(n: Long): String {
    if (n <= 0) return "0 B"
    val units = arrayOf("B", "KB", "MB", "GB")
    var v = n.toDouble()
    var i = 0
    while (v >= 1024 && i < units.lastIndex) {
        v /= 1024
        i++
    }
    return if (i == 0) "${v.toInt()} B" else String.format(Locale.US, "%.1f %s", v, units[i])
}

internal fun fmtFullDate(ms: Long): String {
    if (ms <= 0) return "--"
    return SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.getDefault()).format(Date(ms))
}

@Composable
internal fun LazyAppIcon(
    packageName: String,
    label: String,
    boxSize: Int = 42,
    corner: Int = 11,
) {
    val context = LocalContext.current
    var bmp by remember(packageName) { mutableStateOf(AppInspector.getCachedIcon(packageName)) }
    LaunchedEffect(packageName) {
        if (bmp == null) {
            bmp = AppInspector.loadAppIcon(context, packageName)
        }
    }
    Box(
        modifier = Modifier
            .size(boxSize.dp)
            .clip(RoundedCornerShape(corner.dp))
            .background(MaterialTheme.colorScheme.surfaceVariant),
        contentAlignment = Alignment.Center,
    ) {
        val current = bmp
        if (current != null) {
            Image(
                bitmap = current.asImageBitmap(),
                contentDescription = label,
                modifier = Modifier
                    .size((boxSize - 4).dp)
                    .clip(RoundedCornerShape((corner - 2).coerceAtLeast(4).dp)),
            )
        } else {
            Icon(Icons.Rounded.Android, null, tint = MaterialTheme.colorScheme.primary)
        }
    }
}
