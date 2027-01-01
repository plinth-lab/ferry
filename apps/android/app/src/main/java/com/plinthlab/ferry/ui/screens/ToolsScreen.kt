package com.plinthlab.ferry.ui.screens

import android.content.Context
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Android
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.FolderZip
import androidx.compose.material.icons.rounded.InstallMobile
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.NetworkCheck
import androidx.compose.material.icons.rounded.PhoneAndroid
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.DropdownMenu
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.core.AppInspector
import com.plinthlab.ferry.core.AppItemSummary
import com.plinthlab.ferry.core.DeviceDiagnostics
import com.plinthlab.ferry.core.DualStackEgressIpResult
import com.plinthlab.ferry.core.EgressIpResult
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.core.LocalApkEntry
import com.plinthlab.ferry.core.NetworkProbeResult
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.launch
import java.util.Locale

private enum class AppFilterMode(val label: String) {
    USER("用户应用"),
    SYSTEM("系统应用"),
    SPLIT("分包 APKS"),
    ALL("全部"),
}

private enum class AppSortMode(val label: String) {
    UPDATED("最近更新"),
    SIZE("按体积"),
    NAME("按名称"),
    INSTALLED("安装时间"),
}

@Composable
fun ToolsScreen(
    state: FerryUiState,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var subTab by remember { mutableIntStateOf(0) } // 0=应用管理(MyAPK), 1=安装包, 2=实用工具

    // App Manager state
    var apps by remember { mutableStateOf<List<AppItemSummary>>(emptyList()) }
    var loadingApps by remember { mutableStateOf(false) }
    var appQuery by remember { mutableStateOf("") }
    var filterMode by remember { mutableStateOf(AppFilterMode.USER) }
    var sortMode by remember { mutableStateOf(AppSortMode.UPDATED) }
    var selectedApp by remember { mutableStateOf<AppItemSummary?>(null) }
    var busyAppPkg by remember { mutableStateOf("") }
    var menuAppPkg by remember { mutableStateOf("") }
    var pendingSendApp by remember { mutableStateOf<AppItemSummary?>(null) }
    var pendingSendApk by remember { mutableStateOf<LocalApkEntry?>(null) }

    // Local APK Manager state
    var localApks by remember { mutableStateOf<List<LocalApkEntry>>(emptyList()) }
    var loadingApks by remember { mutableStateOf(false) }

    // Utility state
    var deviceDiag by remember { mutableStateOf<DeviceDiagnostics?>(null) }
    var egressIp by remember { mutableStateOf<DualStackEgressIpResult?>(null) }
    var probingEgress by remember { mutableStateOf(false) }
    var probeHost by remember { mutableStateOf("www.google.com") }
    var probeResult by remember { mutableStateOf<NetworkProbeResult?>(null) }
    var probingHost by remember { mutableStateOf(false) }
    var deepLinkDraft by remember { mutableStateOf("") }
    var deepLinkHistory by remember { mutableStateOf(loadDeepLinkHistory(context)) }

    fun reloadApps() {
        loadingApps = true
        scope.launch {
            apps = AppInspector.loadInstalledApps(context)
            loadingApps = false
        }
    }

    fun reloadLocalApks() {
        loadingApks = true
        scope.launch {
            localApks = AppInspector.scanLocalApkFiles(context)
            loadingApks = false
        }
    }

    LaunchedEffect(Unit) {
        reloadApps()
        deviceDiag = AppInspector.loadDeviceDiagnostics(context)
    }

    fun triggerDualStackProbe() {
        if (probingEgress) return
        probingEgress = true
        scope.launch {
            AppInspector.probeDualStackEgressIp()
                .onSuccess { egressIp = it }
                .onFailure { onToast("检测失败: ${it.message}") }
            probingEgress = false
        }
    }

    LaunchedEffect(subTab) {
        if (subTab == 1 && localApks.isEmpty()) reloadLocalApks()
        if (subTab == 2) {
            if (deviceDiag == null) deviceDiag = AppInspector.loadDeviceDiagnostics(context)
            if (egressIp == null && !probingEgress) triggerDualStackProbe()
        }
    }

    val filteredApps = remember(apps, appQuery, filterMode, sortMode) {
        val kw = appQuery.trim().lowercase(Locale.US)
        val base = apps.filter { a ->
            val matchType = when (filterMode) {
                AppFilterMode.USER -> !a.isSystem
                AppFilterMode.SYSTEM -> a.isSystem
                AppFilterMode.SPLIT -> a.isSplit
                AppFilterMode.ALL -> true
            }
            if (!matchType) return@filter false
            if (kw.isEmpty()) return@filter true
            a.label.lowercase(Locale.US).contains(kw) || a.packageName.lowercase(Locale.US).contains(kw)
        }
        when (sortMode) {
            AppSortMode.UPDATED -> base.sortedByDescending { it.lastUpdateTime }
            AppSortMode.SIZE -> base.sortedByDescending { it.totalApkSize }
            AppSortMode.NAME -> base.sortedBy { it.label.lowercase(Locale.US) }
            AppSortMode.INSTALLED -> base.sortedByDescending { it.firstInstallTime }
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
    ) {
        // Compact Header + Sub-Tab Switcher
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("工具箱", style = MaterialTheme.typography.headlineSmall)
                IconButton(
                    onClick = {
                        when (subTab) {
                            0 -> reloadApps()
                            1 -> reloadLocalApks()
                            2 -> scope.launch { deviceDiag = AppInspector.loadDeviceDiagnostics(context) }
                        }
                    },
                ) {
                    Icon(Icons.Rounded.Refresh, "刷新")
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(MaterialTheme.colorScheme.surfaceVariant)
                    .padding(4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                listOf(
                    0 to "应用管理 (${apps.count { !it.isSystem }})",
                    1 to "安装包 (${localApks.size})",
                    2 to "实用工具",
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
                            maxLines = 1,
                        )
                    }
                }
            }
        }

        // Body
        when (subTab) {
            0 -> {
                // App Manager (MyAPK)
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    item {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedTextField(
                                value = appQuery,
                                onValueChange = { appQuery = it },
                                placeholder = { Text("搜索应用或包名", maxLines = 1) },
                                leadingIcon = { Icon(Icons.Rounded.Search, null, modifier = Modifier.size(18.dp)) },
                                trailingIcon = {
                                    if (appQuery.isNotEmpty()) {
                                        IconButton(onClick = { appQuery = "" }) {
                                            Icon(Icons.Rounded.Close, "清空", modifier = Modifier.size(16.dp))
                                        }
                                    }
                                },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.fillMaxWidth(),
                            )

                            // Filter Chips
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                AppFilterMode.entries.forEach { m ->
                                    FilterChipPill(
                                        label = m.label,
                                        selected = filterMode == m,
                                        onClick = { filterMode = m },
                                    )
                                }
                            }

                            // Sort Bar & Count (2 clean non-wrapping rows, never squished vertically)
                            Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
                                val totalBytes = remember(filteredApps) { filteredApps.sumOf { it.totalApkSize } }
                                Text(
                                    text = "共 ${filteredApps.size} 个应用 · 占用 ${fmtToolBytes(totalBytes)}",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                )
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .horizontalScroll(rememberScrollState()),
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = "排序：",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                    AppSortMode.entries.forEach { s ->
                                        val active = sortMode == s
                                        Text(
                                            text = s.label,
                                            style = MaterialTheme.typography.labelSmall,
                                            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                            color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                            maxLines = 1,
                                            softWrap = false,
                                            modifier = Modifier
                                                .clip(RoundedCornerShape(7.dp))
                                                .background(if (active) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.7f) else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f))
                                                .clickable { sortMode = s }
                                                .padding(horizontal = 9.dp, vertical = 4.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }

                    if (loadingApps && apps.isEmpty()) {
                        item {
                            Box(
                                modifier = Modifier.fillMaxWidth().padding(48.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    CircularProgressIndicator(modifier = Modifier.size(28.dp), strokeWidth = 2.5.dp)
                                    Text("正在扫描已安装应用...", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                        }
                    } else if (filteredApps.isEmpty()) {
                        item {
                            ToolsHintCard("未找到匹配的应用")
                        }
                    } else {
                        items(filteredApps, key = { it.packageName }) { app ->
                            val isBusy = busyAppPkg == app.packageName
                            Surface(
                                shape = RoundedCornerShape(14.dp),
                                color = MaterialTheme.colorScheme.surface,
                                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                                modifier = Modifier.clickable { selectedApp = app },
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    LazyAppIcon(packageName = app.packageName, label = app.label, boxSize = 42, corner = 11)

                                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                            Text(
                                                text = app.label,
                                                style = MaterialTheme.typography.titleSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f, fill = false),
                                            )
                                            if (app.isSplit) {
                                                DetailPill("APKS", FerryAmberDeep)
                                            }
                                        }
                                        Text(
                                            text = app.packageName,
                                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                        Text(
                                            text = "v${app.versionName} · ${fmtToolBytes(app.totalApkSize)} · API ${app.targetSdk}",
                                            style = MaterialTheme.typography.labelSmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }

                                    if (isBusy) {
                                        CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp)
                                    } else {
                                        Box {
                                            IconButton(
                                                onClick = { menuAppPkg = app.packageName },
                                                modifier = Modifier.size(34.dp),
                                            ) {
                                                Icon(Icons.Rounded.MoreVert, "更多操作", modifier = Modifier.size(19.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                                            }
                                            DropdownMenu(
                                                expanded = menuAppPkg == app.packageName,
                                                onDismissRequest = { menuAppPkg = "" },
                                            ) {
                                                DropdownMenuItem(
                                                    text = { Text("互联发送") },
                                                    leadingIcon = { Icon(Icons.Rounded.LaptopMac, null, modifier = Modifier.size(18.dp)) },
                                                    onClick = {
                                                        menuAppPkg = ""
                                                        pendingSendApp = app
                                                    },
                                                )
                                                DropdownMenuItem(
                                                    text = { Text("系统分享 (QQ / 微信)") },
                                                    leadingIcon = { Icon(Icons.Rounded.Share, null, modifier = Modifier.size(18.dp)) },
                                                    onClick = {
                                                        menuAppPkg = ""
                                                        busyAppPkg = app.packageName
                                                        scope.launch {
                                                            runCatching { AppInspector.exportAppPackage(context, app, saveToPublicDownloads = false) }
                                                                .onSuccess { res ->
                                                                    val mime = if (res.isBundle) "application/zip" else "application/vnd.android.package-archive"
                                                                    AppInspector.shareFile(context, res.cacheFile, mime)
                                                                }
                                                                .onFailure { onToast("分享失败: ${it.message}") }
                                                            busyAppPkg = ""
                                                        }
                                                    },
                                                )
                                                DropdownMenuItem(
                                                    text = { Text("以 .zip 防拦截分享") },
                                                    leadingIcon = { Icon(Icons.Rounded.FolderZip, null, modifier = Modifier.size(18.dp)) },
                                                    onClick = {
                                                        menuAppPkg = ""
                                                        busyAppPkg = app.packageName
                                                        scope.launch {
                                                            runCatching { AppInspector.exportAppPackage(context, app, saveToPublicDownloads = false) }
                                                                .onSuccess { res -> AppInspector.shareFileAsZipCopy(context, res.cacheFile) }
                                                                .onFailure { onToast("分享失败: ${it.message}") }
                                                            busyAppPkg = ""
                                                        }
                                                    },
                                                )
                                                DropdownMenuItem(
                                                    text = { Text(if (app.isSplit) "导出 APKS 到下载" else "提取 APK 到下载") },
                                                    leadingIcon = { Icon(Icons.Rounded.Download, null, modifier = Modifier.size(18.dp)) },
                                                    onClick = {
                                                        menuAppPkg = ""
                                                        busyAppPkg = app.packageName
                                                        scope.launch {
                                                            runCatching { AppInspector.exportAppPackage(context, app, saveToPublicDownloads = true) }
                                                                .onSuccess { res -> onToast("已保存到 ${res.savedDisplayPath}") }
                                                                .onFailure { onToast("提取失败: ${it.message}") }
                                                            busyAppPkg = ""
                                                        }
                                                    },
                                                )
                                                if (!app.isSystem) {
                                                    DropdownMenuItem(
                                                        text = { Text("卸载", color = FerryRed) },
                                                        leadingIcon = { Icon(Icons.Rounded.DeleteOutline, null, modifier = Modifier.size(18.dp), tint = FerryRed) },
                                                        onClick = {
                                                            menuAppPkg = ""
                                                            AppInspector.uninstallApp(context, app.packageName)
                                                        },
                                                    )
                                                }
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

            1 -> {
                // Local APK / APKS Manager
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (loadingApks && localApks.isEmpty()) {
                        item {
                            Box(modifier = Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) {
                                CircularProgressIndicator(modifier = Modifier.size(26.dp), strokeWidth = 2.5.dp)
                            }
                        }
                    } else if (localApks.isEmpty()) {
                        item {
                            ToolsHintCard("暂未扫描到本机安装包\n在「应用管理」提取 APK 或通过电脑「互联」发来的测试包都会集中显示在这里。")
                        }
                    } else {
                        items(localApks, key = { it.file.absolutePath }) { entry ->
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
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .size(40.dp)
                                                .clip(RoundedCornerShape(10.dp))
                                                .background(MaterialTheme.colorScheme.surfaceVariant),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            if (entry.icon != null) {
                                                Image(
                                                    bitmap = entry.icon.asImageBitmap(),
                                                    contentDescription = entry.appLabel,
                                                    modifier = Modifier.size(36.dp).clip(RoundedCornerShape(8.dp)),
                                                )
                                            } else {
                                                Icon(
                                                    if (entry.isBundle) Icons.Rounded.FolderZip else Icons.Rounded.Android,
                                                    null,
                                                    tint = if (entry.isBundle) FerryAmberDeep else FerryGreen,
                                                )
                                            }
                                        }
                                        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                            Text(entry.appLabel, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                            Text(
                                                text = if (entry.packageName.isNotBlank()) "${entry.packageName} · v${entry.versionName}" else entry.fileName,
                                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            Text(
                                                text = "${fmtToolBytes(entry.sizeBytes)} · ${entry.dirLabel} · ${fmtFullDate(entry.modifiedAt)}",
                                                style = MaterialTheme.typography.labelSmall,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                    }

                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        if (!entry.isBundle) {
                                            FilledTonalButton(
                                                onClick = { AppInspector.installApk(context, entry.file) },
                                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                                shape = RoundedCornerShape(9.dp),
                                            ) {
                                                Icon(Icons.Rounded.InstallMobile, null, modifier = Modifier.size(14.dp))
                                                Spacer(Modifier.width(4.dp))
                                                Text("安装", style = MaterialTheme.typography.labelSmall)
                                            }
                                        }
                                        FilledTonalButton(
                                            onClick = {
                                                val mime = if (entry.isBundle) "application/zip" else "application/vnd.android.package-archive"
                                                AppInspector.shareFile(context, entry.file, mime)
                                            },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            shape = RoundedCornerShape(9.dp),
                                        ) {
                                            Icon(Icons.Rounded.Share, null, modifier = Modifier.size(14.dp))
                                            Spacer(Modifier.width(4.dp))
                                            Text("分享", style = MaterialTheme.typography.labelSmall)
                                        }
                                        FilledTonalButton(
                                            onClick = { pendingSendApk = entry },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            shape = RoundedCornerShape(9.dp),
                                        ) {
                                            Icon(Icons.Rounded.LaptopMac, null, modifier = Modifier.size(14.dp))
                                            Spacer(Modifier.width(4.dp))
                                            Text("发送", style = MaterialTheme.typography.labelSmall)
                                        }
                                        Spacer(Modifier.weight(1f))
                                        IconButton(
                                            onClick = {
                                                if (entry.file.delete()) {
                                                    onToast("已删除 ${entry.fileName}")
                                                    reloadLocalApks()
                                                } else {
                                                    onToast("无法删除该文件（系统目录受限）")
                                                }
                                            },
                                            modifier = Modifier.size(32.dp),
                                        ) {
                                            Icon(Icons.Rounded.DeleteOutline, "删除", tint = FerryRed, modifier = Modifier.size(18.dp))
                                        }
                                    }
                                }
                            }
                        }
                    }
                    item { Spacer(Modifier.height(14.dp)) }
                }
            }

            else -> {
                // Lightweight Developer & Daily Utility Toolkit
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    // 1. Egress IP & Proxy Landing Check
                    item {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Icon(Icons.Rounded.Public, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                                        Text("出口 IP 与落地速查", style = MaterialTheme.typography.titleMedium)
                                    }
                                    FilledTonalButton(
                                        enabled = !probingEgress,
                                        onClick = { triggerDualStackProbe() },
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                        shape = RoundedCornerShape(10.dp),
                                    ) {
                                        if (probingEgress) {
                                            CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp)
                                        } else {
                                            Text("重新检测", style = MaterialTheme.typography.labelMedium)
                                        }
                                    }
                                }

                                val res = egressIp
                                if (res != null) {
                                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        // IPv4 Card
                                        Surface(
                                            shape = RoundedCornerShape(12.dp),
                                            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.65f),
                                            modifier = Modifier.fillMaxWidth().clickable(enabled = res.ipv4 != null) {
                                                res.ipv4?.let { v4 ->
                                                    FerryRepository.copyToAndroidClipboard(v4.ip)
                                                    onToast("已复制 IPv4：${v4.ip}")
                                                }
                                            },
                                        ) {
                                            Column(modifier = Modifier.padding(11.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                                Row(
                                                    modifier = Modifier.fillMaxWidth(),
                                                    horizontalArrangement = Arrangement.SpaceBetween,
                                                    verticalAlignment = Alignment.CenterVertically,
                                                ) {
                                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                                        DetailPill("IPv4", MaterialTheme.colorScheme.primary)
                                                        Text(
                                                            text = res.ipv4?.ip ?: "无 IPv4 出口",
                                                            style = MaterialTheme.typography.titleSmall.copy(fontFamily = FontFamily.Monospace),
                                                            color = if (res.ipv4 != null) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                                        )
                                                    }
                                                    res.ipv4?.let { DetailPill("${it.latencyMs} ms", FerryGreen) }
                                                }
                                                res.ipv4?.let { v4 ->
                                                    Text("${v4.location} · ${v4.isp}", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                                }
                                            }
                                        }

                                        // IPv6 Card
                                        Surface(
                                            shape = RoundedCornerShape(12.dp),
                                            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f),
                                            modifier = Modifier.fillMaxWidth().clickable(enabled = res.ipv6 != null) {
                                                res.ipv6?.let { v6 ->
                                                    FerryRepository.copyToAndroidClipboard(v6.ip)
                                                    onToast("已复制 IPv6：${v6.ip}")
                                                }
                                            },
                                        ) {
                                            Column(modifier = Modifier.padding(11.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                                Row(
                                                    modifier = Modifier.fillMaxWidth(),
                                                    horizontalArrangement = Arrangement.SpaceBetween,
                                                    verticalAlignment = Alignment.CenterVertically,
                                                ) {
                                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                                        DetailPill("IPv6", FerryGreen)
                                                        Text(
                                                            text = res.ipv6?.ip ?: "当前网络未分配 IPv6",
                                                            style = MaterialTheme.typography.labelMedium.copy(fontFamily = FontFamily.Monospace),
                                                            color = if (res.ipv6 != null) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                            modifier = Modifier.weight(1f, fill = false),
                                                        )
                                                    }
                                                    res.ipv6?.let { DetailPill("${it.latencyMs} ms", FerryGreen) }
                                                }
                                                res.ipv6?.let { v6 ->
                                                    Text("${v6.location} · ${v6.isp}", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                                }
                                            }
                                        }
                                    }
                                } else {
                                    Text(
                                        text = if (probingEgress) "正在并发检测 IPv4 与 IPv6 出口..." else "点击检测双栈公网出口 IP 与归属地",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    }

                    // 2. Network Connectivity Quick Probe (DNS / TCP / HTTPS)
                    item {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Icon(Icons.Rounded.NetworkCheck, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                                    Text("DNS / TCP / HTTPS 连通性快检", style = MaterialTheme.typography.titleMedium)
                                }
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    OutlinedTextField(
                                        value = probeHost,
                                        onValueChange = { probeHost = it },
                                        placeholder = { Text("域名，如 github.com", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                        singleLine = true,
                                        shape = RoundedCornerShape(11.dp),
                                        modifier = Modifier.weight(1f),
                                    )
                                    Button(
                                        enabled = !probingHost && probeHost.isNotBlank(),
                                        onClick = {
                                            probingHost = true
                                            scope.launch {
                                                AppInspector.probeNetworkHost(probeHost)
                                                    .onSuccess { probeResult = it }
                                                    .onFailure { onToast("检测异常: ${it.message}") }
                                                probingHost = false
                                            }
                                        },
                                        shape = RoundedCornerShape(11.dp),
                                    ) {
                                        if (probingHost) {
                                            CircularProgressIndicator(modifier = Modifier.size(15.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                                        } else {
                                            Text("检测")
                                        }
                                    }
                                }

                                val pr = probeResult
                                if (pr != null) {
                                    Surface(
                                        shape = RoundedCornerShape(12.dp),
                                        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.65f),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        Column(modifier = Modifier.padding(11.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                                            Text(
                                                text = "DNS (${pr.dnsMs} ms)：${pr.resolvedIps.joinToString(", ")}",
                                                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                            )
                                            Text(
                                                text = if (pr.tcpMs != null) "TCP :${pr.port} 握手成功 (${pr.tcpMs} ms)" else "TCP :${pr.port} 失败：${pr.tcpError}",
                                                style = MaterialTheme.typography.bodySmall,
                                                color = if (pr.tcpMs != null) FerryGreen else FerryRed,
                                            )
                                            if (pr.httpCode != null || pr.httpError != null) {
                                                Text(
                                                    text = if (pr.httpCode != null) "HTTP(S) 响应 ${pr.httpCode} (${pr.httpMs} ms)" else "HTTP(S) 失败：${pr.httpError}",
                                                    style = MaterialTheme.typography.bodySmall,
                                                    color = if ((pr.httpCode ?: 500) < 400) FerryGreen else FerryAmberDeep,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // 3. Deep Link / URL Scheme Tester
                    item {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Icon(Icons.Rounded.Link, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                                    Text("Deep Link 拉起", style = MaterialTheme.typography.titleMedium)
                                }
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    OutlinedTextField(
                                        value = deepLinkDraft,
                                        onValueChange = { deepLinkDraft = it },
                                        placeholder = { Text("scheme://...", maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                        singleLine = true,
                                        shape = RoundedCornerShape(11.dp),
                                        modifier = Modifier.weight(1f),
                                    )
                                    Button(
                                        enabled = deepLinkDraft.isNotBlank(),
                                        onClick = {
                                            val target = deepLinkDraft.trim()
                                            AppInspector.openDeepLink(context, target)
                                                .onSuccess {
                                                    deepLinkHistory = saveDeepLinkHistory(context, target)
                                                }
                                                .onFailure { onToast("无法拉起该链接: ${it.message}") }
                                        },
                                        shape = RoundedCornerShape(11.dp),
                                    ) {
                                        Text("拉起")
                                    }
                                }
                                if (deepLinkHistory.isNotEmpty()) {
                                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Text("最近测试", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                        deepLinkHistory.take(5).forEach { link ->
                                            Text(
                                                text = link,
                                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                                color = MaterialTheme.colorScheme.primary,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .clip(RoundedCornerShape(7.dp))
                                                    .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f))
                                                    .clickable {
                                                        deepLinkDraft = link
                                                        AppInspector.openDeepLink(context, link)
                                                            .onFailure { onToast("无法拉起: ${it.message}") }
                                                    }
                                                    .padding(horizontal = 10.dp, vertical = 6.dp),
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // 4. Device Hardware & System Diagnostics
                    item {
                        val diag = deviceDiag
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Icon(Icons.Rounded.PhoneAndroid, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                                        Text("本机硬件与网络全景", style = MaterialTheme.typography.titleMedium)
                                    }
                                    if (diag != null) {
                                        IconButton(
                                            onClick = {
                                                val summary = buildString {
                                                    appendLine("${diag.manufacturer} ${diag.model}")
                                                    appendLine("${diag.androidVersion} (API ${diag.sdkInt}) · ${diag.abis}")
                                                    appendLine("屏幕: ${diag.screenResolution} @ ${diag.refreshRateHz}Hz")
                                                    appendLine("内存: ${fmtToolBytes(diag.ramUsedBytes)} / ${fmtToolBytes(diag.ramTotalBytes)}")
                                                    appendLine("存储可用: ${fmtToolBytes(diag.storageFreeBytes)} / ${fmtToolBytes(diag.storageTotalBytes)}")
                                                    if (diag.lanIps.isNotEmpty()) appendLine("局域网 IP: ${diag.lanIps.joinToString(", ")}")
                                                    if (diag.dnsServers.isNotEmpty()) appendLine("DNS: ${diag.dnsServers.joinToString(", ")}")
                                                }
                                                FerryRepository.copyToAndroidClipboard(summary)
                                                onToast("已复制设备诊断信息")
                                            },
                                            modifier = Modifier.size(32.dp),
                                        ) {
                                            Icon(Icons.Rounded.ContentCopy, "复制", modifier = Modifier.size(16.dp))
                                        }
                                    }
                                }

                                if (diag != null) {
                                    DiagKV("设备机型", "${diag.manufacturer} ${diag.model}")
                                    DiagKV("系统与 ABI", "${diag.androidVersion} (API ${diag.sdkInt}) · ${diag.abis}")
                                    DiagKV("屏幕参数", "${diag.screenResolution} · ${diag.refreshRateHz} Hz")
                                    if (diag.lanIps.isNotEmpty()) {
                                        DiagKV("局域网 IP", diag.lanIps.joinToString(" / "), mono = true)
                                    }
                                    if (diag.dnsServers.isNotEmpty()) {
                                        DiagKV("当前 DNS", diag.dnsServers.joinToString(", "), mono = true)
                                    }

                                    val ramRatio = if (diag.ramTotalBytes > 0) (diag.ramUsedBytes.toFloat() / diag.ramTotalBytes).coerceIn(0f, 1f) else 0f
                                    Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                            Text("运行内存", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                            Text("${fmtToolBytes(diag.ramUsedBytes)} / ${fmtToolBytes(diag.ramTotalBytes)}", style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace))
                                        }
                                        LinearProgressIndicator(
                                            progress = { ramRatio },
                                            modifier = Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)),
                                        )
                                    }

                                    val usedStorage = (diag.storageTotalBytes - diag.storageFreeBytes).coerceAtLeast(0L)
                                    val stRatio = if (diag.storageTotalBytes > 0) (usedStorage.toFloat() / diag.storageTotalBytes).coerceIn(0f, 1f) else 0f
                                    Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                            Text("机身存储（剩余 ${fmtToolBytes(diag.storageFreeBytes)}）", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                            Text("${fmtToolBytes(usedStorage)} / ${fmtToolBytes(diag.storageTotalBytes)}", style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace))
                                        }
                                        LinearProgressIndicator(
                                            progress = { stRatio },
                                            modifier = Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)),
                                        )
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

    val activeDetail = selectedApp
    if (activeDetail != null) {
        AppDetailSheet(
            app = activeDetail,
            state = state,
            onDismiss = { selectedApp = null },
            onToast = onToast,
        )
    }

    pendingSendApp?.let { app ->
        SendTargetSheet(
            title = "${app.label} (${fmtToolBytes(app.totalApkSize)})",
            state = state,
            onDismiss = { pendingSendApp = null },
            onToast = onToast,
            onConfirm = { target, encrypted, passcode ->
                pendingSendApp = null
                busyAppPkg = app.packageName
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
                    busyAppPkg = ""
                }
            },
        )
    }

    pendingSendApk?.let { apk ->
        SendTargetSheet(
            title = "${apk.file.name} (${fmtToolBytes(apk.sizeBytes)})",
            state = state,
            onDismiss = { pendingSendApk = null },
            onToast = onToast,
            onConfirm = { target, encrypted, passcode ->
                pendingSendApk = null
                scope.launch {
                    val mime = if (apk.isBundle) "application/zip" else "application/vnd.android.package-archive"
                    FerryRepository.sendLocalFileToPeer(
                        targetIp = target.ip,
                        targetPort = target.port,
                        deviceToken = target.deviceToken,
                        file = apk.file,
                        displayName = apk.file.name,
                        mimeType = mime,
                        encrypted = encrypted,
                        passcode = passcode,
                    ).onSuccess {
                        onToast("已发送至 ${target.name}：${apk.file.name}")
                    }.onFailure {
                        onToast("发送失败: ${it.message}")
                    }
                }
            },
        )
    }
}

@Composable
internal fun FilterChipPill(label: String, selected: Boolean, onClick: () -> Unit) {
    Surface(
        shape = RoundedCornerShape(9.dp),
        color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outline),
        modifier = Modifier.clickable(onClick = onClick),
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium,
            color = if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
        )
    }
}

@Composable
private fun DiagKV(label: String, value: String, mono: Boolean = false) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.Top,
    ) {
        Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.width(72.dp))
        Text(
            text = value,
            style = if (mono) MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace) else MaterialTheme.typography.bodySmall,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun ToolsHintCard(text: String) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
    ) {
        Box(modifier = Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) {
            Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

private const val DL_PREFS = "ferry_tools_prefs"
private const val DL_KEY = "deeplink_history"

private fun loadDeepLinkHistory(context: Context): List<String> {
    val raw = context.getSharedPreferences(DL_PREFS, Context.MODE_PRIVATE).getString(DL_KEY, "").orEmpty()
    return raw.split("\n").map { it.trim() }.filter { it.isNotEmpty() }.distinct()
}

private fun saveDeepLinkHistory(context: Context, link: String): List<String> {
    val next = (listOf(link) + loadDeepLinkHistory(context)).distinct().take(10)
    context.getSharedPreferences(DL_PREFS, Context.MODE_PRIVATE).edit().putString(DL_KEY, next.joinToString("\n")).apply()
    return next
}
