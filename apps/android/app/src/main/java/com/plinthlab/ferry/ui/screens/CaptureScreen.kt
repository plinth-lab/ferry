package com.plinthlab.ferry.ui.screens

import android.content.Intent
import androidx.compose.runtime.collectAsState
import android.net.Uri
import android.os.Environment
import android.security.KeyChain
import androidx.compose.animation.AnimatedVisibility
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.BugReport
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteSweep
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.LockOpen
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Security
import androidx.compose.material.icons.rounded.StopCircle
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.material.icons.rounded.VerifiedUser
import androidx.compose.runtime.DisposableEffect
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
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

import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.core.InstalledAppEntry
import com.plinthlab.ferry.core.LocalFlowDetail
import com.plinthlab.ferry.core.LocalFlowSummary
import com.plinthlab.ferry.ui.components.CompactSlidingPills
import com.plinthlab.ferry.ui.components.InsetDivider
import com.plinthlab.ferry.ui.components.InsetGroupedCard
import com.plinthlab.ferry.ui.components.SlidingSegmentedBar
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import com.plinthlab.ferry.vpn.FerryVpnService
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
fun CaptureScreen(
    state: FerryUiState,
    isActiveTab: Boolean = true,
    onStartLocalCaptureVpn: (decryptMode: String) -> Unit,
    onStartCaptureVpn: () -> Unit,
    onStopVpn: () -> Unit,
    onOpenScanTab: () -> Unit,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val obs = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                scope.launch { FerryRepository.refreshLocalCaStatus() }
            }
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    val isLocalCapturing = state.vpnRunning && state.vpnMode == FerryVpnService.MODE_LOCAL_MITM
    val isDesktopCapturing = state.vpnRunning && state.vpnMode == FerryVpnService.MODE_DESKTOP_MITM

    // 0 = 本机自抓包, 1 = 电脑联动
    var captureTab by remember { mutableIntStateOf(if (isDesktopCapturing) 1 else 0) }
    var decryptMode by remember { mutableStateOf("smart") }
    val apps by FerryRepository.installedApps.collectAsState()
    var appSearch by remember { mutableStateOf("") }
    var showAppPickerInLocal by remember { mutableStateOf(false) }
    var showGuide by remember { mutableStateOf(false) }

    // Local MITM live flows
    var flowFilter by remember { mutableStateOf("") }
    var localFlows by remember { mutableStateOf<List<LocalFlowSummary>>(emptyList()) }
    var selectedFlowDetail by remember { mutableStateOf<LocalFlowDetail?>(null) }

    LaunchedEffect(Unit) {
        FerryRepository.ensureInstalledAppsLoaded()
    }

    LaunchedEffect(isActiveTab, state.paired) {
        if (isActiveTab && state.paired) FerryRepository.refreshDesktopAll()
    }

    // Poll local captured flows only when tab is visible
    LaunchedEffect(isActiveTab, captureTab, flowFilter, isLocalCapturing) {
        if (!isActiveTab || captureTab != 0) return@LaunchedEffect
        localFlows = FerryRepository.fetchLocalMitmFlows(flowFilter)
        if (!isLocalCapturing) return@LaunchedEffect
        while (isActive && isActiveTab && captureTab == 0 && isLocalCapturing) {
            delay(1200L)
            localFlows = FerryRepository.fetchLocalMitmFlows(flowFilter)
        }
    }

    val filteredApps = remember(apps, appSearch, state.capturePackages) {
        val kw = appSearch.trim().lowercase()
        val list = if (kw.isBlank()) apps else apps.filter {
            it.label.lowercase().contains(kw) || it.packageName.lowercase().contains(kw)
        }
        list.sortedWith(
            compareByDescending<InstalledAppEntry> { it.packageName in state.capturePackages }
                .thenBy { it.label.lowercase() }
        )
    }

    fun installLocalCA() {
        scope.launch {
            val pem = FerryRepository.getLocalMitmCACertPEM()
            if (pem.isBlank()) {
                onToast("本机 CA 证书尚未生成")
                return@launch
            }
            // Save a copy in app external Downloads dir for manual fallback
            runCatching {
                val dir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: context.filesDir
                File(dir, "Ferry-Local-CA.crt").writeText(pem)
            }
            runCatching {
                val intent = KeyChain.createInstallIntent().apply {
                    putExtra(KeyChain.EXTRA_NAME, "Ferry Local Root CA")
                    putExtra(KeyChain.EXTRA_CERTIFICATE, pem.toByteArray(Charsets.UTF_8))
                }
                context.startActivity(intent)
            }.onFailure {
                onToast("已导出证书至 Ferry-Local-CA.crt，请在系统设置→安全→加密与凭据中安装")
            }
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
    ) {
        LazyColumn(
            modifier = Modifier.weight(1f),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = if (captureTab == 0) "本机自抓包" else "电脑联动抓包",
                        style = MaterialTheme.typography.headlineSmall,
                    )
                    SlidingSegmentedBar(
                        items = listOf("本机自抓包 (${localFlows.size})", "电脑联动"),
                        selectedIndex = captureTab,
                        onSelect = { captureTab = it },
                    )
                }
            }

            if (captureTab == 0) {
                // --- MODE 0: ON-DEVICE SELF CAPTURE ---
                item {
                    InsetGroupedCard {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Column(modifier = Modifier.weight(1f)) {
                                    Text("本机抓包", style = MaterialTheme.typography.titleSmall)
                                    Text(
                                        text = if (isLocalCapturing)
                                            "正在记录流量"
                                        else
                                            "独立抓取 HTTP / HTTPS 请求",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = if (isLocalCapturing) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                Text(
                                    text = if (isLocalCapturing) "抓包中" else "待机",
                                    style = MaterialTheme.typography.labelSmall,
                                    fontWeight = FontWeight.SemiBold,
                                    color = if (isLocalCapturing) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text("HTTPS 解密", style = MaterialTheme.typography.labelMedium)
                                CompactSlidingPills(
                                    options = listOf("smart" to "智能", "all" to "全解", "allowlist" to "白名单"),
                                    selected = decryptMode,
                                    onSelect = { m ->
                                        decryptMode = m
                                        scope.launch { FerryRepository.setLocalMitmDecryptMode(m) }
                                    },
                                )
                            }

                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                FilledTonalButton(
                                    onClick = { installLocalCA() },
                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                ) {
                                    Icon(
                                        if (state.localCaInstalled) Icons.Rounded.VerifiedUser else Icons.Rounded.Security,
                                        null,
                                        tint = if (state.localCaInstalled) FerryGreen else MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Spacer(Modifier.width(4.dp))
                                    Text(
                                        text = if (state.localCaInstalled) "CA 已安装" else "安装本机 CA",
                                        color = if (state.localCaInstalled) FerryGreen else MaterialTheme.colorScheme.onSecondaryContainer,
                                        style = MaterialTheme.typography.labelMedium,
                                    )
                                }
                                FilledTonalButton(
                                    onClick = { showAppPickerInLocal = !showAppPickerInLocal },
                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                ) {
                                    Text(
                                        text = if (state.capturePerAppOnly) "目标 App (${state.capturePackages.size})" else "整机模式",
                                        style = MaterialTheme.typography.labelMedium,
                                    )
                                    Spacer(Modifier.width(2.dp))
                                    Icon(
                                        if (showAppPickerInLocal) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                                        null,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                        }
                    }
                }

                // Collapsible Per-App Selector in Local Capture Mode
                if (showAppPickerInLocal) {
                    item {
                        PerAppSelectorHeader(
                            state = state,
                            search = appSearch,
                            onSearchChange = { appSearch = it },
                        )
                    }
                    if (state.capturePerAppOnly) {
                        items(filteredApps.take(40), key = { "local_" + it.packageName }) { app ->
                            AppCheckRow(
                                app = app,
                                checked = app.packageName in state.capturePackages,
                                onToggle = { FerryRepository.toggleCapturePackage(app.packageName) },
                            )
                        }
                    }
                }

                // Live Flow Search & Clear Bar
                item {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedTextField(
                            value = flowFilter,
                            onValueChange = { flowFilter = it },
                            placeholder = { Text("搜索域名或路径") },
                            leadingIcon = { Icon(Icons.Rounded.Search, null, modifier = Modifier.size(18.dp)) },
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier.weight(1f),
                        )
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = MaterialTheme.colorScheme.surface,
                            border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
                        ) {
                            IconButton(
                                onClick = {
                                    scope.launch {
                                        FerryRepository.clearLocalMitmFlows()
                                        localFlows = emptyList()
                                        onToast("已清空本机抓包记录")
                                    }
                                },
                            ) {
                                Icon(Icons.Rounded.DeleteSweep, "清空记录", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }

                if (localFlows.isEmpty()) {
                    item {
                        InsetGroupedCard {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(24.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(Icons.Rounded.BugReport, null, tint = MaterialTheme.colorScheme.primary.copy(alpha = 0.6f), modifier = Modifier.size(32.dp))
                                Text(
                                    text = if (isLocalCapturing) "等待请求..." else "未开启抓包",
                                    style = MaterialTheme.typography.titleSmall,
                                )
                                Text(
                                    text = "安装本机 CA 后可解密 HTTPS 明文。",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                } else {
                    items(localFlows, key = { it.id }) { flow ->
                        LocalFlowRow(
                            flow = flow,
                            onClick = {
                                scope.launch {
                                    FerryRepository.fetchLocalMitmFlowDetail(flow.id)
                                        .onSuccess { selectedFlowDetail = it }
                                        .onFailure { onToast(it.message ?: "读取详情失败") }
                                }
                            },
                        )
                    }
                }
            } else {
                // --- MODE 1: DESKTOP RELAY CAPTURE ---
                item {
                    Text(
                        text = "转发选定 App 流量至电脑端查看和断点调试。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }

                item {
                    Surface(
                        shape = RoundedCornerShape(16.dp),
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            if (!state.paired) {
                                Text("尚未配对电脑端 Ferry", style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "请先扫码配对电脑端 Ferry。",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                                FilledTonalButton(onClick = onOpenScanTab) { Text("扫码配对电脑") }
                            } else {
                                if (state.pairedHosts.size > 1) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        state.pairedHosts.forEach { h ->
                                            val online = state.pairedHostOnlineMap[h.id] ?: (h.id == state.activeHostId && state.desktopOnline)
                                            FilterChipPill(
                                                label = h.name + if (online) " · 在线" else "",
                                                selected = h.id == state.activeHostId,
                                                onClick = { FerryRepository.selectPairedHost(h.id) },
                                            )
                                        }
                                    }
                                }
                                val mitmPort = state.desktopInfo?.mitmPort ?: FerryRepository.prefs.mitmPort
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Column {
                                        Text(state.hostName.ifBlank { "Ferry 电脑端" }, style = MaterialTheme.typography.titleSmall)
                                        Text(
                                            text = "${state.hostIp}:$mitmPort",
                                            style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                                            color = MaterialTheme.colorScheme.primary,
                                        )
                                    }
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        Text(
                                            text = if (state.desktopInfo?.mitmRunning == true && state.desktopInfo.mitmAllowLan) "电脑端已就绪" else "需电脑开「手机接入」",
                                            style = MaterialTheme.typography.labelSmall,
                                            color = if (state.desktopInfo?.mitmRunning == true && state.desktopInfo.mitmAllowLan) FerryGreen else FerryAmberDeep,
                                        )
                                        IconButton(
                                            onClick = { scope.launch { FerryRepository.refreshDesktopAll() } },
                                            modifier = Modifier.size(30.dp),
                                        ) {
                                            Icon(
                                                Icons.Rounded.Refresh,
                                                contentDescription = "刷新电脑状态",
                                                modifier = Modifier.size(16.dp),
                                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                    }
                                }

                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    FilledTonalButton(
                                        onClick = {
                                            val caUrl = "http://${state.hostIp}:${state.hostPort}/ca.crt"
                                            runCatching {
                                                context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(caUrl)))
                                            }.onFailure { onToast("打开浏览器失败") }
                                        },
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                    ) {
                                        Icon(Icons.Rounded.Download, null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(4.dp))
                                        Text("下载电脑证书", style = MaterialTheme.typography.labelMedium)
                                    }
                                    FilledTonalButton(
                                        onClick = { showGuide = !showGuide },
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                    ) {
                                        Icon(Icons.Rounded.Security, null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(4.dp))
                                        Text(if (showGuide) "收起指引" else "装证指引", style = MaterialTheme.typography.labelMedium)
                                    }
                                }

                                AnimatedVisibility(visible = showGuide) {
                                    Text(
                                        text = "1. 点「下载电脑证书」保存 Ferry-Root-CA.crt\n2. 进入手机「设置 → 安全 → 加密与凭据 → 安装证书 → CA 证书」选择安装\n3. 电脑端开启「抓包与断点」的「手机接入」并选择「智能全解密」即可看到明文。",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    }
                }

                item {
                    PerAppSelectorHeader(
                        state = state,
                        search = appSearch,
                        onSearchChange = { appSearch = it },
                    )
                }

                if (state.capturePerAppOnly) {
                    items(filteredApps, key = { it.packageName }) { app ->
                        AppCheckRow(
                            app = app,
                            checked = app.packageName in state.capturePackages,
                            onToggle = { FerryRepository.toggleCapturePackage(app.packageName) },
                        )
                    }
                }
            }
        }

        // Sticky Bottom Action Bar
        Surface(
            color = MaterialTheme.colorScheme.surface,
            shadowElevation = 6.dp,
            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
            ) {
                if (captureTab == 0) {
                    if (isLocalCapturing) {
                        Button(
                            onClick = onStopVpn,
                            colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(48.dp),
                        ) {
                            Icon(Icons.Rounded.StopCircle, null, modifier = Modifier.size(20.dp))
                            Spacer(Modifier.width(8.dp))
                            Text("停止本机自抓包", style = MaterialTheme.typography.titleSmall)
                        }
                    } else {
                        Button(
                            enabled = !state.vpnBusy && (!state.capturePerAppOnly || state.capturePackages.isNotEmpty()),
                            onClick = { onStartLocalCaptureVpn(decryptMode) },
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(48.dp),
                        ) {
                            Icon(Icons.Rounded.BugReport, null, modifier = Modifier.size(20.dp))
                            Spacer(Modifier.width(8.dp))
                            val label = if (state.capturePerAppOnly) {
                                if (state.capturePackages.isEmpty()) "请先在「目标 App」中选择应用"
                                else "启动本机自抓包（${state.capturePackages.size} 个 App）"
                            } else {
                                "启动整机本机自抓包"
                            }
                            Text(label, style = MaterialTheme.typography.titleSmall)
                        }
                    }
                } else {
                    if (isDesktopCapturing) {
                        Button(
                            onClick = onStopVpn,
                            colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(48.dp),
                        ) {
                            Icon(Icons.Rounded.StopCircle, null, modifier = Modifier.size(20.dp))
                            Spacer(Modifier.width(8.dp))
                            Text("停止电脑抓包", style = MaterialTheme.typography.titleSmall)
                        }
                    } else {
                        Button(
                            enabled = state.paired && !state.vpnBusy && (!state.capturePerAppOnly || state.capturePackages.isNotEmpty()),
                            onClick = onStartCaptureVpn,
                            shape = RoundedCornerShape(14.dp),
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(48.dp),
                        ) {
                            Icon(Icons.Rounded.BugReport, null, modifier = Modifier.size(20.dp))
                            Spacer(Modifier.width(8.dp))
                            val label = when {
                                !state.paired -> "请先配对电脑端"
                                state.capturePerAppOnly && state.capturePackages.isEmpty() -> "请先勾选至少 1 个 App"
                                state.capturePerAppOnly -> "启动电脑抓包（已选 ${state.capturePackages.size} 个 App）"
                                else -> "启动整机电脑抓包"
                            }
                            Text(label, style = MaterialTheme.typography.titleSmall)
                        }
                    }
                }
            }
        }
    }

    selectedFlowDetail?.let { detail ->
        FlowDetailBottomSheet(
            detail = detail,
            onDismiss = { selectedFlowDetail = null },
            onCopy = { label, text ->
                FerryRepository.copyToAndroidClipboard(text)
                onToast("已复制 $label")
            },
        )
    }
}

@Composable
private fun PerAppSelectorHeader(
    state: FerryUiState,
    search: String,
    onSearchChange: (String) -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text("仅抓选定 App", style = MaterialTheme.typography.titleSmall)
                    Text(
                        text = if (state.capturePerAppOnly)
                            "已选 ${state.capturePackages.size} 个 App"
                        else
                            "已关闭：抓取整机流量",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Switch(
                    checked = state.capturePerAppOnly,
                    onCheckedChange = { FerryRepository.setCapturePerAppOnly(it) },
                )
            }

            if (state.capturePerAppOnly) {
                OutlinedTextField(
                    value = search,
                    onValueChange = onSearchChange,
                    placeholder = { Text("搜索 App 名称或包名...") },
                    leadingIcon = { Icon(Icons.Rounded.Search, null, modifier = Modifier.size(18.dp)) },
                    singleLine = true,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun AppCheckRow(
    app: InstalledAppEntry,
    checked: Boolean,
    onToggle: () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = if (checked) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.45f)
        else MaterialTheme.colorScheme.surface,
        border = BorderStroke(1.dp, if (checked) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outline),
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onToggle() },
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (app.icon != null) {
                Image(
                    bitmap = app.icon,
                    contentDescription = null,
                    modifier = Modifier
                        .size(34.dp)
                        .clip(RoundedCornerShape(8.dp)),
                )
            } else {
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant),
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(app.label, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    app.packageName,
                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Checkbox(checked = checked, onCheckedChange = { onToggle() })
        }
    }
}

@Composable
private fun LocalFlowRow(
    flow: LocalFlowSummary,
    onClick: () -> Unit,
) {
    val statusColor = when {
        flow.statusCode in 200..299 -> FerryGreen
        flow.statusCode in 300..399 -> MaterialTheme.colorScheme.primary
        flow.statusCode in 400..499 -> FerryAmberDeep
        flow.statusCode >= 500 || flow.error.isNotBlank() -> FerryRed
        else -> MaterialTheme.colorScheme.onSurfaceVariant
    }
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(0.7.dp, MaterialTheme.colorScheme.outlineVariant),
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onClick() },
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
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
                    Surface(
                        shape = RoundedCornerShape(6.dp),
                        color = statusColor.copy(alpha = 0.13f),
                    ) {
                        Text(
                            text = if (flow.statusCode > 0) "${flow.method} ${flow.statusCode}" else flow.method,
                            style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold),
                            color = statusColor,
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                        )
                    }
                    Icon(
                        imageVector = if (flow.decrypted || flow.scheme == "http") Icons.Rounded.LockOpen else Icons.Rounded.Lock,
                        contentDescription = null,
                        tint = if (flow.decrypted || flow.scheme == "http") FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(13.dp),
                    )
                    Text(
                        text = flow.host,
                        style = MaterialTheme.typography.titleSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = "${flow.durationMs}ms",
                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = flow.path.ifBlank { "/" },
                    style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    text = fmtFlowSize(flow.respSize),
                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FlowDetailBottomSheet(
    detail: LocalFlowDetail,
    onDismiss: () -> Unit,
    onCopy: (label: String, text: String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var tab by remember { mutableIntStateOf(0) } // 0 = 概览/头, 1 = 请求体, 2 = 响应体

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.background,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 660.dp)
                .navigationBarsPadding()
                .padding(horizontal = 18.dp)
                .padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "${detail.method} ${detail.statusCode.takeIf { it > 0 } ?: ""} · ${detail.host}",
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = detail.url.ifBlank { "${detail.scheme}://${detail.host}${detail.path}" },
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                color = MaterialTheme.colorScheme.primary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilledTonalButton(
                    onClick = { onCopy("cURL", buildCurl(detail)) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                    modifier = Modifier.height(32.dp),
                ) {
                    Icon(Icons.Rounded.ContentCopy, null, modifier = Modifier.size(14.dp))
                    Spacer(Modifier.width(4.dp))
                    Text("复制 cURL", style = MaterialTheme.typography.labelSmall)
                }
                OutlinedButton(
                    onClick = { onCopy("URL", detail.url.ifBlank { "${detail.scheme}://${detail.host}${detail.path}" }) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                    modifier = Modifier.height(32.dp),
                ) {
                    Text("复制 URL", style = MaterialTheme.typography.labelSmall)
                }
            }

            SlidingSegmentedBar(
                items = listOf("Headers", "请求体", "响应体"),
                selectedIndex = tab,
                onSelect = { tab = it },
            )

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                when (tab) {
                    0 -> {
                        if (detail.error.isNotBlank()) {
                            Text("错误：${detail.error}", style = MaterialTheme.typography.bodySmall, color = FerryRed)
                        }
                        Text("Request Headers (${detail.reqHeaders.size})", style = MaterialTheme.typography.titleSmall)
                        HeadersCard(detail.reqHeaders)
                        Text("Response Headers (${detail.respHeaders.size})", style = MaterialTheme.typography.titleSmall)
                        HeadersCard(detail.respHeaders)
                    }
                    1 -> BodyPreviewCard(detail.reqBody.ifBlank { "(无请求体)" })
                    2 -> BodyPreviewCard(detail.respBody.ifBlank { "(无响应体或为加密透传隧道)" })
                }
            }
        }
    }
}

@Composable
private fun HeadersCard(headers: Map<String, String>) {
    InsetGroupedCard {
        if (headers.isEmpty()) {
            Text("(空)", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(12.dp))
        } else {
            headers.entries.forEachIndexed { idx, (k, v) ->
                if (idx > 0) InsetDivider()
                Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
                    Text(k, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary)
                    Text(v, style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace))
                }
            }
        }
    }
}

@Composable
private fun BodyPreviewCard(raw: String) {
    val pretty = remember(raw) { prettyPrintIfJson(raw) }
    InsetGroupedCard {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(12.dp),
        ) {
            Text(
                text = pretty,
                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
            )
        }
    }
}

private fun prettyPrintIfJson(raw: String): String {
    val t = raw.trim()
    if (t.startsWith("{")) {
        runCatching { return JSONObject(t).toString(2) }
    } else if (t.startsWith("[")) {
        runCatching { return JSONArray(t).toString(2) }
    }
    return raw
}

private fun buildCurl(d: LocalFlowDetail): String {
    val url = d.url.ifBlank { "${d.scheme}://${d.host}${d.path}" }
    val sb = StringBuilder("curl -X ${d.method.ifBlank { "GET" }} '$url'")
    d.reqHeaders.forEach { (k, v) ->
        if (!k.equals("Host", true) && !k.equals("Content-Length", true)) {
            sb.append(" \\\n  -H '$k: ${v.replace("'", "'\"'\"'")}'")
        }
    }
    if (d.reqBody.isNotBlank()) {
        sb.append(" \\\n  --data-raw '${d.reqBody.replace("'", "'\"'\"'")}'")
    }
    return sb.toString()
}

private fun fmtFlowSize(bytes: Int): String = when {
    bytes <= 0 -> "--"
    bytes < 1024 -> "${bytes} B"
    bytes < 1024 * 1024 -> String.format(Locale.US, "%.1f KB", bytes / 1024.0)
    else -> String.format(Locale.US, "%.2f MB", bytes / (1024.0 * 1024.0))
}

