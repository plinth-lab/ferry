package com.plinthlab.ferry.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.BugReport
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.CloudSync
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.PowerSettingsNew
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.CloudQueue
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Shield
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.CustomGroupItem
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.core.RouteRuleItem
import com.plinthlab.ferry.core.ProfileSummary
import com.plinthlab.ferry.core.ProxyGroupItem
import com.plinthlab.ferry.core.ProxyNodeItem
import com.plinthlab.ferry.core.ServicePresetItem
import com.plinthlab.ferry.core.SyncPreviewInfo
import com.plinthlab.ferry.ui.components.CompactSlidingPills
import com.plinthlab.ferry.ui.components.InsetDivider
import com.plinthlab.ferry.ui.components.InsetGroupedCard
import com.plinthlab.ferry.ui.components.SlidingSegmentedBar
import com.plinthlab.ferry.ui.components.rememberPulseProgress
import com.plinthlab.ferry.ui.components.springClickable
import com.plinthlab.ferry.ui.theme.FerryAmber
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryCyan
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryNavy
import com.plinthlab.ferry.ui.theme.FerryOcean
import com.plinthlab.ferry.ui.theme.FerryRed
import com.plinthlab.ferry.vpn.FerryVpnService
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
fun ProxyScreen(
    state: FerryUiState,
    onToggleStandaloneVpn: () -> Unit,
    onOpenCaptureTab: () -> Unit,
    onOpenScanTab: () -> Unit,
    onToast: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val haptics = LocalHapticFeedback.current

    // 0 = 节点, 1 = 订阅, 2 = 规则与组
    var subTab by remember { mutableIntStateOf(0) }
    var nodeQuery by remember { mutableStateOf("") }
    var refreshingProfileId by remember { mutableStateOf("") }

    // Bottom sheets
    var addSubSheet by remember { mutableStateOf(false) }
    var editingProfile by remember { mutableStateOf<ProfileSummary?>(null) }
    var addGroupSheet by remember { mutableStateOf(false) }
    var editingGroup by remember { mutableStateOf<CustomGroupItem?>(null) }
    var addRuleSheet by remember { mutableStateOf(false) }
    var editingRule by remember { mutableStateOf<RouteRuleItem?>(null) }
    var configSyncHubSheet by remember { mutableStateOf(false) }
    var cloudSyncSheet by remember { mutableStateOf(false) }
    var syncPreview by remember { mutableStateOf<SyncPreviewInfo?>(null) }
    var pickingService by remember { mutableStateOf<ServicePresetItem?>(null) }

    val activeGroup = state.groups.firstOrNull { it.name == state.selectedGroupName }
        ?: state.groups.firstOrNull()

    val availableTargets = remember(state.groups, state.customGroups) {
        buildList {
            add("PROXY")
            add("DIRECT")
            add("REJECT")
            state.groups.map { it.name }.forEach { if (it !in this) add(it) }
            state.customGroups.map { it.name }.forEach { if (it !in this) add(it) }
        }
    }

    fun openConfigSyncHub() {
        configSyncHubSheet = true
        scope.launch {
            FerryRepository.scanNearbyPeers()
            FerryRepository.refreshAllPairedHostsStatus()
        }
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        // 1. Clean Native Header
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "Ferry",
                    style = MaterialTheme.typography.headlineSmall,
                    color = MaterialTheme.colorScheme.onBackground,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    // Unified Config Sync button (LAN paired devices + Cloud WebDAV/S3)
                    Surface(
                        shape = CircleShape,
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
                        shadowElevation = 0.5.dp,
                        modifier = Modifier.springClickable(enabled = !state.syncingBundle) {
                            openConfigSyncHub()
                        },
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                        ) {
                            if (state.syncingBundle) {
                                CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp)
                            } else {
                                Icon(
                                    Icons.Rounded.CloudSync,
                                    null,
                                    modifier = Modifier.size(16.dp),
                                    tint = MaterialTheme.colorScheme.primary,
                                )
                            }
                            Text(
                                text = "配置同步",
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }

                    // Quick Scan pill
                    Surface(
                        shape = CircleShape,
                        color = MaterialTheme.colorScheme.primaryContainer,
                        modifier = Modifier.springClickable { onOpenScanTab() },
                    ) {
                        Box(
                            modifier = Modifier.padding(9.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                Icons.Rounded.QrCodeScanner,
                                "扫码",
                                modifier = Modifier.size(18.dp),
                                tint = MaterialTheme.colorScheme.onPrimaryContainer,
                            )
                        }
                    }
                }
            }
        }

        // 2. Pure Proxy Hero Card (Animated gradient + breathing aura pulse; NO Capture button clutter!)
        item {
            PureProxyHeroCard(
                state = state,
                activeGroup = activeGroup,
                onToggle = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    onToggleStandaloneVpn()
                },
                onJumpCaptureIfActive = onOpenCaptureTab,
            )
        }

        // 3. Native Sliding 3-Segment Control: 节点 / 订阅 / 规则与组
        item {
            SlidingSegmentedBar(
                items = listOf(
                    "节点 (${state.allNodes.size.takeIf { it > 0 } ?: state.groups.size})",
                    "订阅 (${state.profiles.size})",
                    "规则与组 (${state.customRoutes.size + state.customGroups.size})",
                ),
                selectedIndex = subTab,
                onSelect = { subTab = it },
            )
        }

        // 4. Instant sub-tab switch (zero lag)
        item {
            when (subTab) {
                    0 -> NodesSubTab(
                        state = state,
                        activeGroup = activeGroup,
                        nodeQuery = nodeQuery,
                        onNodeQueryChange = { nodeQuery = it },
                        onOpenSubsTab = { subTab = 1 },
                        onToast = onToast,
                    )

                    1 -> SubscriptionsSubTab(
                        state = state,
                        refreshingId = refreshingProfileId,
                        onAddSub = { addSubSheet = true },
                        onEditProfile = { editingProfile = it },
                        onRefreshProfile = { id ->
                            refreshingProfileId = id
                            scope.launch {
                                FerryRepository.updateRemoteProfile(id)
                                    .onSuccess { onToast("订阅已刷新") }
                                    .onFailure { onToast("刷新失败: ${it.message}") }
                                refreshingProfileId = ""
                            }
                        },
                        onToast = onToast,
                    )

                    else -> RulesAndGroupsSubTab(
                        state = state,
                        onAddGroup = { editingGroup = null; addGroupSheet = true },
                        onEditGroup = { editingGroup = it; addGroupSheet = true },
                        onAddRule = { editingRule = null; addRuleSheet = true },
                        onEditRule = { editingRule = it; addRuleSheet = true },
                        onPickService = { pickingService = it },
                        onToast = onToast,
                    )
            }
        }

        item { Spacer(Modifier.height(14.dp)) }
    }

    // Native Bottom Sheets
    if (configSyncHubSheet) {
        ConfigSyncHubSheet(
            state = state,
            onDismiss = { configSyncHubSheet = false },
            onPickHost = { host ->
                configSyncHubSheet = false
                scope.launch {
                    FerryRepository.fetchSyncPreviewFromHost(host)
                        .onSuccess { syncPreview = it }
                        .onFailure { onToast(it.message ?: "无法连接 ${host.name} 获取配置") }
                }
            },
            onOpenCloudSync = {
                configSyncHubSheet = false
                cloudSyncSheet = true
            },
            onOpenScan = {
                configSyncHubSheet = false
                onOpenScanTab()
            },
        )
    }

    syncPreview?.let { prev ->
        SyncConfirmSheet(
            preview = prev,
            busy = state.syncingBundle,
            onDismiss = { syncPreview = null },
            onConfirm = { strategy ->
                scope.launch {
                    FerryRepository.applySyncBundle(prev.rawBundle, strategy)
                        .onSuccess {
                            syncPreview = null
                            onToast(it)
                        }
                        .onFailure { onToast(it.message ?: "同步失败") }
                }
            },
        )
    }

    if (addSubSheet) {
        AddSubscriptionSheet(
            onDismiss = { addSubSheet = false },
            onToast = onToast,
        )
    }

    editingProfile?.let { prof ->
        EditSubscriptionSheet(
            profile = prof,
            onDismiss = { editingProfile = null },
            onToast = onToast,
        )
    }

    if (cloudSyncSheet) {
        CloudSyncSheet(
            onDismiss = { cloudSyncSheet = false },
            onToast = onToast,
        )
    }

    if (addGroupSheet) {
        AddCustomGroupSheet(
            editing = editingGroup,
            onDismiss = { addGroupSheet = false; editingGroup = null },
            onToast = onToast,
        )
    }

    if (addRuleSheet) {
        AddRouteRuleSheet(
            availableTargets = availableTargets,
            editing = editingRule,
            onDismiss = { addRuleSheet = false; editingRule = null },
            onToast = onToast,
        )
    }

    pickingService?.let { svc ->
        ServiceTargetPickerSheet(
            service = svc,
            availableTargets = availableTargets,
            onDismiss = { pickingService = null },
            onSelectTarget = { target ->
                scope.launch {
                    FerryRepository.setServiceRoute(svc.id, target)
                        .onSuccess {
                            val desc = if (target.isBlank()) "恢复默认分流" else "已指定出口 $target"
                            onToast("${svc.name}：$desc")
                        }
                        .onFailure { onToast(it.message ?: "设置失败") }
                }
            },
        )
    }
}

@Composable
private fun PureProxyHeroCard(
    state: FerryUiState,
    activeGroup: ProxyGroupItem?,
    onToggle: () -> Unit,
    onJumpCaptureIfActive: () -> Unit,
) {
    val isLocalCapture = state.vpnRunning && state.vpnMode == FerryVpnService.MODE_LOCAL_MITM
    val isCapture = state.vpnRunning && (state.vpnMode == FerryVpnService.MODE_DESKTOP_MITM || isLocalCapture)
    val isStandalone = state.vpnRunning && !isCapture

    val c1 by animateColorAsState(
        when {
            isCapture -> Color(0xFF78350F)
            isStandalone -> FerryNavy
            else -> Color(0xFF141E33)
        },
        animationSpec = tween(480),
        label = "heroC1",
    )
    val c2 by animateColorAsState(
        when {
            isCapture -> FerryAmberDeep
            isStandalone -> FerryOcean
            else -> Color(0xFF1E2D4A)
        },
        animationSpec = tween(480),
        label = "heroC2",
    )
    val c3 by animateColorAsState(
        when {
            isCapture -> FerryAmber
            isStandalone -> FerryCyan
            else -> Color(0xFF283D61)
        },
        animationSpec = tween(480),
        label = "heroC3",
    )

    val pulse = rememberPulseProgress(active = isStandalone)

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .shadow(if (state.vpnRunning) 8.dp else 2.dp, RoundedCornerShape(24.dp), ambientColor = c3, spotColor = c3)
            .clip(RoundedCornerShape(24.dp))
            .background(Brush.linearGradient(listOf(c1, c2, c3)))
            .animateContentSize()
            .padding(20.dp),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                        Box(
                            modifier = Modifier
                                .size(9.dp)
                                .clip(CircleShape)
                                .background(
                                    when {
                                        isCapture -> Color(0xFFFDE68A)
                                        isStandalone -> Color(0xFF4ADE80)
                                        else -> Color(0xFF94A3B8)
                                    }
                                )
                        )
                        Text(
                            text = when {
                                state.vpnBusy -> "正在连接..."
                                isLocalCapture -> "本机抓包中"
                                isCapture -> "电脑抓包中"
                                isStandalone -> "已连接"
                                else -> "未连接"
                            },
                            color = Color.White,
                            fontSize = 19.sp,
                            fontWeight = FontWeight.Bold,
                            letterSpacing = (-0.3).sp,
                        )
                    }

                    val mainExitLabel = when {
                        state.mainResolved.isNotBlank() && state.mainNow.isNotBlank() && state.mainResolved != state.mainNow ->
                            "${state.mainNow} → ${state.mainResolved}"
                        state.mainResolved.isNotBlank() -> state.mainResolved
                        state.mainNow.isNotBlank() -> state.mainNow
                        else -> ""
                    }
                    val heroSubtitle = when {
                        isCapture -> "正在抓包，点下方管理"
                        isStandalone && mainExitLabel.isNotBlank() -> "当前出口：$mainExitLabel"
                        isStandalone -> "规则分流运行中"
                        state.profiles.isEmpty() -> "请先添加订阅或同步配置"
                        else -> ""
                    }
                    if (heroSubtitle.isNotBlank()) {
                        Text(
                            text = heroSubtitle,
                            color = Color.White.copy(alpha = 0.85f),
                            style = MaterialTheme.typography.bodySmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }

                    // Compact status pills (pure proxy info only!)
                    if (isStandalone) {
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            HeroBadge(
                                when (state.mode) {
                                    "global" -> "全局模式"
                                    "direct" -> "直连模式"
                                    else -> "规则模式"
                                }
                            )
                            HeroBadge(
                                when (state.routingPreset) {
                                    "gfw_direct" -> "名单代理"
                                    "profile" -> "原规则"
                                    else -> "大陆白名单"
                                }
                            )
                            if (state.adblockEnabled) HeroBadge("去广告")
                        }
                    }
                }

                Spacer(Modifier.width(12.dp))

                // Tactile Power Circle with Breathing Ripple Aura
                Box(
                    modifier = Modifier.size(68.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    if (isStandalone) {
                        Canvas(modifier = Modifier.fillMaxSize()) {
                            val r1 = size.minDimension * (0.42f + 0.14f * pulse)
                            drawCircle(
                                color = Color.White.copy(alpha = (1f - pulse) * 0.45f),
                                radius = r1,
                                style = Stroke(width = 2.dp.toPx()),
                            )
                        }
                    }

                    Box(
                        modifier = Modifier
                            .size(58.dp)
                            .clip(CircleShape)
                            .background(if (state.vpnRunning) Color.White else Color.White.copy(alpha = 0.16f))
                            .border(1.5.dp, Color.White.copy(alpha = 0.5f), CircleShape)
                            .springClickable(enabled = !state.vpnBusy, pressedScale = 0.90f, onClick = onToggle),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (state.vpnBusy) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(24.dp),
                                color = if (state.vpnRunning) FerryOcean else Color.White,
                                strokeWidth = 2.5.dp,
                            )
                        } else {
                            Icon(
                                imageVector = Icons.Rounded.PowerSettingsNew,
                                contentDescription = "开关代理",
                                tint = if (state.vpnRunning) (if (isCapture) FerryAmberDeep else FerryOcean) else Color.White,
                                modifier = Modifier.size(28.dp),
                            )
                        }
                    }
                }
            }

            if (state.lastError.isNotBlank()) {
                Text(
                    text = state.lastError,
                    color = Color(0xFFFECACA),
                    style = MaterialTheme.typography.bodySmall,
                )
            }

            // ONLY show a capture banner when Capture VPN is actively running so user knows why VPN is amber
            AnimatedVisibility(visible = isCapture) {
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = Color.White.copy(alpha = 0.18f),
                    border = BorderStroke(0.8.dp, Color.White.copy(alpha = 0.35f)),
                    modifier = Modifier.springClickable { onJumpCaptureIfActive() },
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(Icons.Rounded.BugReport, null, tint = Color.White, modifier = Modifier.size(15.dp))
                        Text("前往「抓包」页管理目标 App", color = Color.White, style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
        }
    }
}

@Composable
private fun HeroBadge(text: String) {
    Surface(
        shape = RoundedCornerShape(8.dp),
        color = Color.White.copy(alpha = 0.16f),
    ) {
        Text(
            text = text,
            color = Color.White,
            style = MaterialTheme.typography.labelSmall,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
        )
    }
}

@Composable
private fun NodesSubTab(
    state: FerryUiState,
    activeGroup: ProxyGroupItem?,
    nodeQuery: String,
    onNodeQueryChange: (String) -> Unit,
    onOpenSubsTab: () -> Unit,
    onToast: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()

    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        // Grouped Native Settings Card
        InsetGroupedCard {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("代理模式", style = MaterialTheme.typography.titleSmall)
                CompactSlidingPills(
                    options = listOf("rule" to "规则", "global" to "全局", "direct" to "直连"),
                    selected = state.mode,
                    onSelect = { m ->
                        scope.launch {
                            FerryRepository.setMode(m)
                                .onSuccess { onToast("已切为${when (m) { "global" -> "全局"; "direct" -> "直连"; else -> "规则" }}模式") }
                                .onFailure { onToast(it.message ?: "切换失败") }
                        }
                    },
                )
            }
            InsetDivider()
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("分流策略", style = MaterialTheme.typography.titleSmall)
                CompactSlidingPills(
                    options = listOf("cn_bypass" to "大陆白名单", "gfw_direct" to "名单代理", "profile" to "原规则"),
                    selected = state.routingPreset,
                    onSelect = { p ->
                        scope.launch {
                            FerryRepository.setRoutingPreset(p)
                                .onSuccess { onToast("分流策略已生效") }
                                .onFailure { onToast(it.message ?: "更新失败") }
                        }
                    },
                )
            }
            InsetDivider()
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Icon(Icons.Rounded.Shield, null, modifier = Modifier.size(19.dp), tint = MaterialTheme.colorScheme.primary)
                    Column {
                        Text("去广告拦截", style = MaterialTheme.typography.titleSmall)
                        Text(
                            text = "拦截常见广告",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                Switch(
                    checked = state.adblockEnabled,
                    onCheckedChange = { v ->
                        scope.launch {
                            FerryRepository.setAdBlock(v)
                                .onSuccess { onToast(if (v) "已开启去广告" else "已关闭去广告") }
                                .onFailure { onToast(it.message ?: "切换失败") }
                        }
                    },
                )
            }
        }

        // Proxy Groups & 2-Column Tactile Nodes Grid (works both online AND offline!)
        val hasAnyNodes = state.allNodes.isNotEmpty() || state.groups.isNotEmpty()
        if (hasAnyNodes) {
            val isAllTab = state.selectedGroupName == "__ALL__" || activeGroup == null
            val displayNodes = if (isAllTab) state.allNodes else activeGroup!!.nodes
            val displayTitle = if (isAllTab) "全部节点（主订阅优先）" else activeGroup!!.name
            val testTargetGroup = if (isAllTab) state.defaultGroupName.ifBlank { state.groups.firstOrNull()?.name.orEmpty() } else activeGroup!!.name
            val currentSelectedNode = if (isAllTab) state.mainResolved.ifBlank { state.mainNow } else activeGroup!!.now

            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text("节点与策略组", style = MaterialTheme.typography.titleMedium)
                        Text(
                            text = "$displayTitle · ${displayNodes.size} 个" + if (!state.vpnRunning) " · 离线可选" else "",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    if (state.vpnRunning && testTargetGroup.isNotBlank()) {
                        val testing = state.testingGroup == testTargetGroup
                        Surface(
                            shape = CircleShape,
                            color = MaterialTheme.colorScheme.primaryContainer,
                            modifier = Modifier.springClickable(enabled = !testing) {
                                scope.launch {
                                    FerryRepository.testGroupDelay(testTargetGroup)
                                        .onSuccess { cnt -> onToast("测速完成，$cnt 个节点响应") }
                                        .onFailure { onToast(it.message ?: "测速失败") }
                                }
                            },
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                if (testing) {
                                    CircularProgressIndicator(modifier = Modifier.size(13.dp), strokeWidth = 2.dp)
                                } else {
                                    Icon(Icons.Rounded.Speed, null, modifier = Modifier.size(15.dp), tint = MaterialTheme.colorScheme.onPrimaryContainer)
                                }
                                Text(
                                    text = if (testing) "测速中..." else "一键测速",
                                    style = MaterialTheme.typography.labelMedium,
                                    color = MaterialTheme.colorScheme.onPrimaryContainer,
                                )
                            }
                        }
                    }
                }

                // Horizontal scrollable pills: [全部节点] first + each proxy group
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (state.allNodes.isNotEmpty()) {
                        val bgAll by animateColorAsState(
                            if (isAllTab) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface,
                            label = "allPill",
                        )
                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = bgAll,
                            border = if (isAllTab) null else BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
                            modifier = Modifier.springClickable { FerryRepository.selectGroupTab("__ALL__") },
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Text(
                                    text = "全部节点",
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = if (isAllTab) FontWeight.SemiBold else FontWeight.Medium,
                                    color = if (isAllTab) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
                                    maxLines = 1,
                                )
                                Text(
                                    text = "${state.allNodes.size}",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = if (isAllTab) MaterialTheme.colorScheme.onPrimary.copy(alpha = 0.78f)
                                    else MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                    state.groups.forEach { g ->
                        val selected = !isAllTab && g.name == activeGroup?.name
                        val bg by animateColorAsState(
                            if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface,
                            label = "grpPill",
                        )
                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = bg,
                            border = if (selected) null else BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
                            modifier = Modifier.springClickable { FerryRepository.selectGroupTab(g.name) },
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Text(
                                    text = g.name,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                    color = if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
                                    maxLines = 1,
                                )
                                Text(
                                    text = "${g.nodes.size}",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = if (selected) MaterialTheme.colorScheme.onPrimary.copy(alpha = 0.78f)
                                    else MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }

                // Compact search bar when display list has many nodes
                if (displayNodes.size > 10) {
                    OutlinedTextField(
                        value = nodeQuery,
                        onValueChange = onNodeQueryChange,
                        placeholder = { Text("筛选节点（如 日本 / IEPL / 香港）", style = MaterialTheme.typography.bodySmall) },
                        leadingIcon = { Icon(Icons.Rounded.Search, null, modifier = Modifier.size(18.dp)) },
                        singleLine = true,
                        shape = RoundedCornerShape(16.dp),
                        colors = OutlinedTextFieldDefaults.colors(
                            unfocusedContainerColor = MaterialTheme.colorScheme.surface,
                            focusedContainerColor = MaterialTheme.colorScheme.surface,
                            unfocusedBorderColor = MaterialTheme.colorScheme.outlineVariant,
                        ),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                val filteredNodes = remember(displayNodes, nodeQuery) {
                    val kw = nodeQuery.trim().lowercase()
                    if (kw.isBlank()) displayNodes else displayNodes.filter {
                        it.name.lowercase().contains(kw) || it.type.lowercase().contains(kw) || it.profileName.lowercase().contains(kw)
                    }
                }

                // 2-column animated node grid
                val rows = filteredNodes.chunked(2)
                Column(verticalArrangement = Arrangement.spacedBy(9.dp)) {
                    rows.forEach { pair ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(9.dp),
                        ) {
                            pair.forEach { node ->
                                val isSelected = if (isAllTab) {
                                    node.name == state.mainNow || node.name == state.mainResolved
                                } else {
                                    node.name == currentSelectedNode
                                }
                                NativeNodeCard(
                                    node = node,
                                    selected = isSelected,
                                    modifier = Modifier.weight(1f),
                                    onClick = {
                                        scope.launch {
                                            val targetG = if (isAllTab) "__ALL__" else activeGroup!!.name
                                            FerryRepository.selectNode(targetG, node.name)
                                                .onFailure { onToast(it.message ?: "该分组为自动选点") }
                                        }
                                    },
                                )
                            }
                            if (pair.size == 1) Spacer(Modifier.weight(1f))
                        }
                    }
                }
            }
        } else {
            InsetGroupedCard {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 20.dp, vertical = 26.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        Icons.Rounded.Public,
                        null,
                        tint = MaterialTheme.colorScheme.primary.copy(alpha = 0.7f),
                        modifier = Modifier.size(34.dp),
                    )
                    Text(
                        text = if (state.profiles.isEmpty()) "尚未导入节点订阅" else "轻触顶部电源键启动分流",
                        style = MaterialTheme.typography.titleSmall,
                        textAlign = TextAlign.Center,
                    )
                    Text(
                        text = if (state.profiles.isEmpty())
                            "请先在「订阅」页添加链接或同步配置"
                        else
                            "点击顶部电源键启动，即可切换节点并测速",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                    if (state.profiles.isEmpty()) {
                        Spacer(Modifier.height(4.dp))
                        FilledTonalButton(onClick = onOpenSubsTab) { Text("前往订阅管理") }
                    }
                }
            }
        }
    }
}

@Composable
private fun SubscriptionsSubTab(
    state: FerryUiState,
    refreshingId: String,
    onAddSub: () -> Unit,
    onEditProfile: (ProfileSummary) -> Unit,
    onRefreshProfile: (String) -> Unit,
    onToast: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()

    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        // Single clean primary CTA (sync lives exclusively in top-right "配置同步")
        Surface(
            shape = RoundedCornerShape(16.dp),
            color = MaterialTheme.colorScheme.primary,
            modifier = Modifier
                .fillMaxWidth()
                .springClickable { onAddSub() },
        ) {
            Row(
                modifier = Modifier.padding(vertical = 13.dp, horizontal = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.Center,
            ) {
                Icon(Icons.Rounded.Add, null, tint = Color.White, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(5.dp))
                Text("添加订阅 / 导入 YAML", color = Color.White, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
            }
        }

        if (state.profiles.isEmpty()) {
            InsetGroupedCard {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(28.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = "暂无本地订阅\n支持多订阅并行合并（如机场 + 自建 VPS 同时启用）。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        } else {
            InsetGroupedCard {
                state.profiles.forEachIndexed { idx, prof ->
                    if (idx > 0) InsetDivider()
                    SubscriptionRow(
                        profile = prof,
                        refreshing = refreshingId == prof.id,
                        onEdit = { onEditProfile(prof) },
                        onSetPrimary = {
                            scope.launch {
                                FerryRepository.setActiveProfile(prof.id)
                                    .onSuccess { onToast("已将「${prof.name}」设为主订阅，节点已重排") }
                                    .onFailure { onToast(it.message ?: "设置失败") }
                            }
                        },
                        onToggle = { enabled ->
                            scope.launch {
                                FerryRepository.toggleProfileEnabled(prof.id, enabled)
                                    .onSuccess { onToast(if (enabled) "已启用 ${prof.name}" else "已停用 ${prof.name}") }
                                    .onFailure { onToast(it.message ?: "操作失败") }
                            }
                        },
                        onRefresh = { onRefreshProfile(prof.id) },
                        onDelete = {
                            scope.launch {
                                FerryRepository.deleteProfile(prof.id)
                                    .onSuccess { onToast("已删除 ${prof.name}") }
                                    .onFailure { onToast(it.message ?: "删除失败") }
                            }
                        },
                    )
                }
            }
            Text(
                text = "支持同时开启多个订阅自动合并节点。",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 4.dp),
            )
        }
    }
}

@Composable
private fun SubscriptionRow(
    profile: ProfileSummary,
    refreshing: Boolean,
    onEdit: () -> Unit,
    onSetPrimary: () -> Unit,
    onToggle: (Boolean) -> Unit,
    onRefresh: () -> Unit,
    onDelete: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onEdit() }
            .padding(horizontal = 16.dp, vertical = 13.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        text = profile.name,
                        style = MaterialTheme.typography.titleSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (profile.isPrimary) {
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = FerryGreen.copy(alpha = 0.14f),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Icon(Icons.Rounded.Star, null, tint = FerryGreen, modifier = Modifier.size(11.dp))
                                Text("主订阅", style = MaterialTheme.typography.labelSmall, color = FerryGreen, maxLines = 1, softWrap = false)
                            }
                        }
                    } else {
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            modifier = Modifier.clickable { onSetPrimary() },
                        ) {
                            Text(
                                text = "设为主",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.primary,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                            )
                        }
                    }
                    Surface(
                        shape = RoundedCornerShape(6.dp),
                        color = if (profile.type == "remote") MaterialTheme.colorScheme.primaryContainer
                        else MaterialTheme.colorScheme.surfaceVariant,
                    ) {
                        Text(
                            text = if (profile.type == "remote") "远程" else "本地",
                            style = MaterialTheme.typography.labelSmall,
                            color = if (profile.type == "remote") MaterialTheme.colorScheme.primary
                            else MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            softWrap = false,
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                        )
                    }
                }
                if (profile.prefix.isNotBlank()) {
                    Text(
                        text = "前缀：${profile.prefix}",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                val timeStr = if (profile.updatedAt > 0) {
                    "更新于 " + SimpleDateFormat("MM-dd HH:mm", Locale.getDefault()).format(Date(profile.updatedAt * 1000))
                } else "本地配置"
                Text(
                    text = timeStr,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            Row(verticalAlignment = Alignment.CenterVertically) {
                if (profile.type == "remote" && profile.url.isNotBlank()) {
                    IconButton(onClick = onRefresh, enabled = !refreshing) {
                        if (refreshing) {
                            CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                        } else {
                            Icon(Icons.Rounded.Refresh, "刷新订阅", modifier = Modifier.size(19.dp), tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
                IconButton(onClick = onDelete) {
                    Icon(Icons.Rounded.DeleteOutline, "删除", modifier = Modifier.size(19.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = profile.enabled, onCheckedChange = onToggle)
            }
        }

        if (profile.total > 0) {
            val used = (profile.upload + profile.download).coerceAtLeast(0L)
            val ratio = (used.toFloat() / profile.total.toFloat()).coerceIn(0f, 1f)
            LinearProgressIndicator(
                progress = { ratio },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(5.dp)
                    .clip(RoundedCornerShape(3.dp)),
            )
            Text(
                text = "流量：${fmtTraffic(used)} / ${fmtTraffic(profile.total)}",
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun RulesAndGroupsSubTab(
    state: FerryUiState,
    onAddGroup: () -> Unit,
    onEditGroup: (CustomGroupItem) -> Unit,
    onAddRule: () -> Unit,
    onEditRule: (RouteRuleItem) -> Unit,
    onPickService: (ServicePresetItem) -> Unit,
    onToast: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()

    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        // Section 1: Auto Region & Custom Groups
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("节点分组管理", style = MaterialTheme.typography.titleMedium)
                OutlinedButton(
                    onClick = onAddGroup,
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                    modifier = Modifier.height(32.dp),
                ) {
                    Icon(Icons.Rounded.Add, null, modifier = Modifier.size(15.dp))
                    Spacer(Modifier.width(3.dp))
                    Text("新建组", style = MaterialTheme.typography.labelMedium)
                }
            }

            InsetGroupedCard {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 11.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Icon(Icons.Rounded.AutoAwesome, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(19.dp))
                        Column {
                            Text("自动按地区分组", style = MaterialTheme.typography.titleSmall)
                            Text("跨订阅聚合香港 / 日本 / 新加坡 / 美国等", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    Switch(
                        checked = state.autoRegionGroups,
                        onCheckedChange = { v ->
                            scope.launch {
                                FerryRepository.setAutoRegionGroups(v)
                                    .onSuccess { onToast(if (v) "已开启自动地区分组" else "已关闭自动地区分组") }
                                    .onFailure { onToast(it.message ?: "切换失败") }
                            }
                        },
                    )
                }

                state.customGroups.forEach { cg ->
                    InsetDivider()
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { onEditGroup(cg) }
                            .padding(horizontal = 16.dp, vertical = 11.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                Text(cg.name, style = MaterialTheme.typography.titleSmall)
                                Icon(Icons.Rounded.Edit, null, modifier = Modifier.size(13.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Text(
                                text = "${if (cg.type == "url-test") "自动测速" else "手动选点"} · 筛选：${cg.filter.ifBlank { "全部节点" }}",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        IconButton(onClick = {
                            scope.launch {
                                FerryRepository.deleteCustomGroup(cg.id)
                                    .onSuccess { onToast("已删除组 ${cg.name}") }
                                    .onFailure { onToast(it.message ?: "删除失败") }
                            }
                        }) {
                            Icon(Icons.Rounded.DeleteOutline, "删除组", modifier = Modifier.size(19.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            }
        }

        // Section 2: Custom Routing Rules
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("自定义分流规则 (${state.customRoutes.size})", style = MaterialTheme.typography.titleMedium)
                OutlinedButton(
                    onClick = onAddRule,
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                    modifier = Modifier.height(32.dp),
                ) {
                    Icon(Icons.Rounded.Add, null, modifier = Modifier.size(15.dp))
                    Spacer(Modifier.width(3.dp))
                    Text("添加规则", style = MaterialTheme.typography.labelMedium)
                }
            }

            if (state.customRoutes.isEmpty()) {
                InsetGroupedCard {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(20.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = "暂无自定义规则，点右上角添加。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            } else {
                InsetGroupedCard {
                    state.customRoutes.forEachIndexed { idx, rule ->
                        if (idx > 0) InsetDivider()
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable { onEditRule(rule) }
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                Text(
                                    text = rule.value,
                                    style = MaterialTheme.typography.titleSmall.copy(fontFamily = FontFamily.Monospace),
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Text(
                                        text = rule.type,
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                    )
                                    Text("→", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    Text(
                                        text = rule.target,
                                        style = MaterialTheme.typography.labelSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        color = when (rule.target) {
                                            "DIRECT" -> FerryGreen
                                            "REJECT" -> FerryRed
                                            else -> MaterialTheme.colorScheme.primary
                                        },
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                if (rule.note.isNotBlank()) {
                                    Text(
                                        text = rule.note,
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            IconButton(onClick = {
                                scope.launch {
                                    FerryRepository.deleteRouteRule(rule.id)
                                        .onSuccess { onToast("已删除规则 ${rule.value}") }
                                        .onFailure { onToast(it.message ?: "删除失败") }
                                }
                            }) {
                                Icon(Icons.Rounded.DeleteOutline, "删除规则", modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Switch(
                                checked = rule.enabled,
                                onCheckedChange = { v ->
                                    scope.launch { FerryRepository.toggleRouteRule(rule.id, v) }
                                },
                            )
                        }
                    }
                }
            }
        }

        // Section 3: One-Tap Built-in Service Routes
        if (state.servicePresets.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("热门服务一键分流", style = MaterialTheme.typography.titleMedium)
                InsetGroupedCard {
                    state.servicePresets.forEachIndexed { idx, svc ->
                        if (idx > 0) InsetDivider()
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable { onPickService(svc) }
                                .padding(horizontal = 16.dp, vertical = 12.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(svc.name, style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = svc.desc,
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            Spacer(Modifier.width(8.dp))
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(
                                    text = svc.target.ifBlank { "默认" },
                                    style = MaterialTheme.typography.labelMedium,
                                    color = if (svc.target.isBlank()) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary,
                                    maxLines = 1,
                                )
                                Icon(Icons.Rounded.ChevronRight, null, modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun NativeNodeCard(
    node: ProxyNodeItem,
    selected: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val selectedBg = lerp(
        MaterialTheme.colorScheme.surface,
        MaterialTheme.colorScheme.primaryContainer,
        0.55f,
    )
    val borderColor by animateColorAsState(
        if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
        animationSpec = tween(200),
        label = "nodeBorder",
    )
    val bgColor by animateColorAsState(
        if (selected) selectedBg else MaterialTheme.colorScheme.surface,
        animationSpec = tween(200),
        label = "nodeBg",
    )

    Surface(
        modifier = modifier
            .springClickable(pressedScale = 0.97f, onClick = onClick),
        shape = RoundedCornerShape(16.dp),
        color = bgColor,
        tonalElevation = 0.dp,
        shadowElevation = 0.dp,
        border = BorderStroke(if (selected) 1.5.dp else 0.8.dp, borderColor),
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 11.dp),
            verticalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = node.name,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (selected) {
                    Spacer(Modifier.width(4.dp))
                    Icon(
                        Icons.Rounded.CheckCircle,
                        null,
                        tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.size(15.dp),
                    )
                }
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = node.type.ifBlank { "Proxy" },
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                )
                val isTimeout = node.delay == -1
                val validDelay = node.delay in 1..65534
                val (delayText, delayColor, delayBg) = when {
                    isTimeout -> Triple("超时", FerryRed, FerryRed.copy(alpha = 0.12f))
                    !validDelay -> Triple("--", MaterialTheme.colorScheme.onSurfaceVariant, Color.Transparent)
                    node.delay < 180 -> Triple("${node.delay} ms", FerryGreen, FerryGreen.copy(alpha = 0.12f))
                    node.delay < 450 -> Triple("${node.delay} ms", FerryAmberDeep, FerryAmberDeep.copy(alpha = 0.12f))
                    else -> Triple("${node.delay} ms", FerryRed, FerryRed.copy(alpha = 0.12f))
                }
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .background(delayBg)
                        .padding(horizontal = if (validDelay || isTimeout) 6.dp else 0.dp, vertical = 1.dp),
                ) {
                    Text(
                        text = delayText,
                        style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                        color = delayColor,
                    )
                }
            }
        }
    }
}

private fun fmtTraffic(bytes: Long): String {
    val gb = bytes / (1024.0 * 1024.0 * 1024.0)
    return if (gb >= 1.0) String.format(Locale.US, "%.1f GB", gb)
    else String.format(Locale.US, "%.0f MB", bytes / (1024.0 * 1024.0))
}
