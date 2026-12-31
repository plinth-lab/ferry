package com.plinthlab.ferry.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CloudDone
import androidx.compose.material.icons.rounded.CloudSync
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Restore
import androidx.compose.material.icons.rounded.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.core.CloudBackupItem
import com.plinthlab.ferry.core.CloudPullPreview
import com.plinthlab.ferry.core.CloudRemoteSource
import com.plinthlab.ferry.core.CloudSyncConfigState
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.ui.components.CompactSlidingPills
import com.plinthlab.ferry.ui.components.InsetDivider
import com.plinthlab.ferry.ui.components.InsetGroupedCard
import com.plinthlab.ferry.ui.components.SlidingSegmentedBar
import com.plinthlab.ferry.ui.components.springClickable
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CloudSyncSheet(
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()

    var section by remember { mutableIntStateOf(0) } // 0 = 同步与版本, 1 = 存储配置, 2 = 本地备份
    var cfg by remember { mutableStateOf(CloudSyncConfigState()) }
    var sources by remember { mutableStateOf<List<CloudRemoteSource>>(emptyList()) }
    var backups by remember { mutableStateOf<List<CloudBackupItem>>(emptyList()) }
    var busy by remember { mutableStateOf(false) }
    var previewing by remember { mutableStateOf<CloudPullPreview?>(null) }

    fun reloadLocal() {
        scope.launch {
            FerryRepository.loadCloudSyncStatus().onSuccess { b ->
                cfg = b.config
                sources = b.sources
                backups = b.backups
            }
        }
    }

    LaunchedEffect(Unit) { reloadLocal() }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.background,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 680.dp)
                .imePadding()
                .navigationBarsPadding()
                .padding(horizontal = 18.dp)
                .padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column {
                    Text("云同步", style = MaterialTheme.typography.headlineSmall)
                    Text(
                        text = "端到端加密 · WebDAV / S3",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Icon(Icons.Rounded.Lock, null, tint = FerryGreen, modifier = Modifier.size(20.dp))
            }

            SlidingSegmentedBar(
                items = listOf("同步与版本", "后端配置", "本地备份 (${backups.size})"),
                selectedIndex = section,
                onSelect = { section = it },
            )

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                when (section) {
                    0 -> {
                        // Mode Switcher Card: Unified vs Isolated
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
                                    Text("同步模式", style = MaterialTheme.typography.titleSmall)
                                    CompactSlidingPills(
                                        options = listOf("unified" to "统一模式", "isolated" to "隔离模式"),
                                        selected = cfg.mode,
                                        onSelect = { nextMode ->
                                            cfg = cfg.copy(mode = nextMode)
                                            scope.launch {
                                                FerryRepository.saveCloudSyncConfig(cfg)
                                                onToast(if (nextMode == "unified") "已切为统一模式（自动三向合并）" else "已切为隔离模式（仅备份、手动拉取）")
                                            }
                                        },
                                    )
                                }
                                Text(
                                    text = if (cfg.mode == "unified")
                                        "自动与云端双向合并，适合主力设备。"
                                    else
                                        "仅备份本机，绝不自动覆盖；可按需手动拉取其他设备版本。",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                                if (cfg.lastSyncAt > 0) {
                                    Text(
                                        text = "上次同步：v${cfg.lastSyncRev} · ${fmtSyncTime(cfg.lastSyncAt)}",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = FerryGreen,
                                    )
                                }
                                if (cfg.lastSyncError.isNotBlank()) {
                                    Text(
                                        text = "上次错误：${cfg.lastSyncError}",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = FerryRed,
                                    )
                                }
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Button(
                                        enabled = !busy,
                                        onClick = {
                                            if (cfg.endpoint.isBlank() || cfg.passphrase.isBlank()) {
                                                section = 1
                                                onToast("请先填写云存储地址与端到端加密口令")
                                                return@Button
                                            }
                                            busy = true
                                            scope.launch {
                                                FerryRepository.saveCloudSyncConfig(cfg)
                                                FerryRepository.runCloudSyncNow()
                                                    .onSuccess { msg -> onToast(msg); reloadLocal() }
                                                    .onFailure { onToast("同步失败: ${it.message}"); reloadLocal() }
                                                busy = false
                                            }
                                        },
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.weight(1f),
                                    ) {
                                        if (busy) {
                                            CircularProgressIndicator(modifier = Modifier.size(16.dp), color = Color.White, strokeWidth = 2.dp)
                                            Spacer(Modifier.width(6.dp))
                                        } else {
                                            Icon(Icons.Rounded.CloudSync, null, modifier = Modifier.size(17.dp))
                                            Spacer(Modifier.width(6.dp))
                                        }
                                        Text(if (cfg.mode == "unified") "立即三向同步" else "备份并刷新版本")
                                    }
                                    FilledTonalButton(
                                        enabled = !busy,
                                        onClick = {
                                            busy = true
                                            scope.launch {
                                                FerryRepository.refreshCloudSyncSources()
                                                    .onSuccess { list -> sources = list; onToast("已拉取 ${list.size} 个远端来源") }
                                                    .onFailure { onToast(it.message ?: "刷新失败") }
                                                busy = false
                                            }
                                        },
                                        shape = RoundedCornerShape(12.dp),
                                    ) {
                                        Icon(Icons.Rounded.Refresh, null, modifier = Modifier.size(17.dp))
                                    }
                                }
                            }
                        }

                        // Remote Sources & Version Events
                        Text("云端设备与版本事件 (${sources.size})", style = MaterialTheme.typography.titleSmall)
                        if (sources.isEmpty()) {
                            InsetGroupedCard {
                                Text(
                                    text = "尚未获取远端版本列表。\n在「后端配置」填好 WebDAV 或 S3/R2 信息与加密口令后，点击上方同步按钮即可查看各台设备的配置快照与版本事件。",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(16.dp),
                                )
                            }
                        } else {
                            InsetGroupedCard {
                                sources.forEachIndexed { idx, src ->
                                    if (idx > 0) InsetDivider()
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(14.dp),
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            horizontalArrangement = Arrangement.SpaceBetween,
                                            verticalAlignment = Alignment.CenterVertically,
                                        ) {
                                            Column(modifier = Modifier.weight(1f)) {
                                                Row(
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                ) {
                                                    Text(src.name, style = MaterialTheme.typography.titleSmall)
                                                    Surface(
                                                        shape = RoundedCornerShape(6.dp),
                                                        color = if (src.kind == "unified") MaterialTheme.colorScheme.primaryContainer
                                                        else MaterialTheme.colorScheme.surfaceVariant,
                                                    ) {
                                                        Text(
                                                            text = if (src.kind == "unified") "统一池 v${src.rev}" else "${src.platform.ifBlank { "device" }} · v${src.rev}",
                                                            style = MaterialTheme.typography.labelSmall,
                                                            color = if (src.kind == "unified") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                                                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                                                        )
                                                    }
                                                }
                                                Text(
                                                    text = "${src.profiles} 订阅 · ${src.rules} 规则 · ${src.groups} 自定义组 · ${fmtSyncTime(src.updatedAt)}",
                                                    style = MaterialTheme.typography.labelSmall,
                                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                )
                                            }
                                            if (!src.isSelf) {
                                                OutlinedButton(
                                                    enabled = !busy,
                                                    onClick = {
                                                        busy = true
                                                        scope.launch {
                                                            FerryRepository.previewCloudSyncPull(src.sourceId)
                                                                .onSuccess { previewing = it }
                                                                .onFailure { onToast("读取远端快照失败: ${it.message}") }
                                                            busy = false
                                                        }
                                                    },
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                                    modifier = Modifier.height(32.dp),
                                                ) {
                                                    Text("预览拉取", style = MaterialTheme.typography.labelSmall)
                                                }
                                            } else {
                                                Text("本机", style = MaterialTheme.typography.labelSmall, color = FerryGreen)
                                            }
                                        }
                                        if (src.summary.isNotBlank()) {
                                            Text(src.summary, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                        }
                                        if (src.events.isNotEmpty()) {
                                            Surface(
                                                shape = RoundedCornerShape(10.dp),
                                                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f),
                                            ) {
                                                Column(
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .padding(10.dp),
                                                    verticalArrangement = Arrangement.spacedBy(4.dp),
                                                ) {
                                                    src.events.take(4).forEach { ev ->
                                                        Text(
                                                            text = "v${ev.rev} · ${ev.deviceName} · ${ev.summary} (${fmtSyncTime(ev.timestamp)})",
                                                            style = MaterialTheme.typography.labelSmall,
                                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                        )
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // Pull Diff Preview Confirmation Panel
                        previewing?.let { prev ->
                            Surface(
                                shape = RoundedCornerShape(18.dp),
                                color = MaterialTheme.colorScheme.surface,
                                border = BorderStroke(1.2.dp, MaterialTheme.colorScheme.primary),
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
                                        Text("从「${prev.sourceName}」拉取确认", style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
                                        Text(
                                            text = "远端 ${prev.remoteProfiles}订阅/${prev.remoteRules}规则",
                                            style = MaterialTheme.typography.labelSmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                    if (prev.localOnlyProfiles > 0 || prev.localOnlyRules > 0 || prev.localOnlyGroups > 0) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            Icon(Icons.Rounded.WarningAmber, null, tint = FerryAmberDeep, modifier = Modifier.size(16.dp))
                                            Text(
                                                text = "本机独有 ${prev.localOnlyProfiles} 订阅 / ${prev.localOnlyRules} 规则 / ${prev.localOnlyGroups} 组；拉取前会自动备份本机。",
                                                style = MaterialTheme.typography.labelSmall,
                                                color = FerryAmberDeep,
                                            )
                                        }
                                    }
                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Button(
                                            enabled = !busy,
                                            onClick = {
                                                busy = true
                                                scope.launch {
                                                    FerryRepository.applyCloudSyncPull(prev.sourceId, "merge")
                                                        .onSuccess { msg -> onToast(msg); previewing = null; reloadLocal() }
                                                        .onFailure { onToast("合并失败: ${it.message}") }
                                                    busy = false
                                                }
                                            },
                                            modifier = Modifier.weight(1f),
                                            shape = RoundedCornerShape(10.dp),
                                        ) { Text("智能合并") }
                                        OutlinedButton(
                                            enabled = !busy,
                                            onClick = {
                                                busy = true
                                                scope.launch {
                                                    FerryRepository.applyCloudSyncPull(prev.sourceId, "overwrite")
                                                        .onSuccess { msg -> onToast(msg); previewing = null; reloadLocal() }
                                                        .onFailure { onToast("覆盖失败: ${it.message}") }
                                                    busy = false
                                                }
                                            },
                                            modifier = Modifier.weight(1f),
                                            shape = RoundedCornerShape(10.dp),
                                        ) { Text("完全覆盖", color = FerryRed) }
                                    }
                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        FilledTonalButton(
                                            enabled = !busy,
                                            onClick = {
                                                busy = true
                                                scope.launch {
                                                    FerryRepository.applyCloudSyncPull(prev.sourceId, "profiles_only")
                                                        .onSuccess { msg -> onToast(msg); previewing = null; reloadLocal() }
                                                        .onFailure { onToast(it.message ?: "失败") }
                                                    busy = false
                                                }
                                            },
                                            modifier = Modifier.weight(1f),
                                            shape = RoundedCornerShape(10.dp),
                                        ) { Text("仅拉取订阅", style = MaterialTheme.typography.labelSmall) }
                                        FilledTonalButton(
                                            enabled = !busy,
                                            onClick = {
                                                busy = true
                                                scope.launch {
                                                    FerryRepository.applyCloudSyncPull(prev.sourceId, "rules_only")
                                                        .onSuccess { msg -> onToast(msg); previewing = null; reloadLocal() }
                                                        .onFailure { onToast(it.message ?: "失败") }
                                                    busy = false
                                                }
                                            },
                                            modifier = Modifier.weight(1f),
                                            shape = RoundedCornerShape(10.dp),
                                        ) { Text("仅拉取规则", style = MaterialTheme.typography.labelSmall) }
                                    }
                                }
                            }
                        }
                    }

                    1 -> {
                        // Provider Config Form (WebDAV / S3-R2)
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
                                    Text("存储协议", style = MaterialTheme.typography.titleSmall)
                                    CompactSlidingPills(
                                        options = listOf("webdav" to "WebDAV", "s3" to "S3 / R2"),
                                        selected = cfg.provider,
                                        onSelect = { cfg = cfg.copy(provider = it) },
                                    )
                                }

                                OutlinedTextField(
                                    value = cfg.deviceName,
                                    onValueChange = { cfg = cfg.copy(deviceName = it) },
                                    label = { Text("本机显示名称") },
                                    singleLine = true,
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                )

                                OutlinedTextField(
                                    value = cfg.endpoint,
                                    onValueChange = { cfg = cfg.copy(endpoint = it) },
                                    label = { Text(if (cfg.provider == "s3") "S3 / R2 Endpoint URL" else "WebDAV 地址") },
                                    placeholder = { Text(if (cfg.provider == "s3") "https://<account>.r2.cloudflarestorage.com" else "https://dav.jianguoyun.com/dav") },
                                    singleLine = true,
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                )

                                if (cfg.provider == "webdav") {
                                    OutlinedTextField(
                                        value = cfg.username,
                                        onValueChange = { cfg = cfg.copy(username = it) },
                                        label = { Text("WebDAV 用户名") },
                                        singleLine = true,
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                    OutlinedTextField(
                                        value = cfg.password,
                                        onValueChange = { cfg = cfg.copy(password = it) },
                                        label = { Text("应用密码 / Token") },
                                        visualTransformation = PasswordVisualTransformation(),
                                        singleLine = true,
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                } else {
                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        OutlinedTextField(
                                            value = cfg.bucket,
                                            onValueChange = { cfg = cfg.copy(bucket = it) },
                                            label = { Text("Bucket") },
                                            singleLine = true,
                                            shape = RoundedCornerShape(12.dp),
                                            modifier = Modifier.weight(1.2f),
                                        )
                                        OutlinedTextField(
                                            value = cfg.region,
                                            onValueChange = { cfg = cfg.copy(region = it) },
                                            label = { Text("Region") },
                                            singleLine = true,
                                            shape = RoundedCornerShape(12.dp),
                                            modifier = Modifier.weight(0.8f),
                                        )
                                    }
                                    OutlinedTextField(
                                        value = cfg.accessKey,
                                        onValueChange = { cfg = cfg.copy(accessKey = it) },
                                        label = { Text("Access Key ID") },
                                        singleLine = true,
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                    OutlinedTextField(
                                        value = cfg.secretKey,
                                        onValueChange = { cfg = cfg.copy(secretKey = it) },
                                        label = { Text("Secret Access Key") },
                                        visualTransformation = PasswordVisualTransformation(),
                                        singleLine = true,
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                }

                                OutlinedTextField(
                                    value = cfg.prefix,
                                    onValueChange = { cfg = cfg.copy(prefix = it) },
                                    label = { Text("远端目录前缀") },
                                    singleLine = true,
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                )

                                OutlinedTextField(
                                    value = cfg.passphrase,
                                    onValueChange = { cfg = cfg.copy(passphrase = it) },
                                    label = { Text("加密口令（各设备保持一致）") },
                                    visualTransformation = PasswordVisualTransformation(),
                                    singleLine = true,
                                    shape = RoundedCornerShape(12.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                )

                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text("同步当前已选节点（默认关闭）", style = MaterialTheme.typography.bodySmall)
                                    Switch(
                                        checked = cfg.syncSelectedNodes,
                                        onCheckedChange = { cfg = cfg.copy(syncSelectedNodes = it) },
                                    )
                                }

                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    OutlinedButton(
                                        enabled = !busy,
                                        onClick = {
                                            busy = true
                                            scope.launch {
                                                FerryRepository.saveCloudSyncConfig(cfg)
                                                FerryRepository.testCloudSync()
                                                    .onSuccess { onToast("云存储连接验证成功") }
                                                    .onFailure { onToast("连接失败: ${it.message}") }
                                                busy = false
                                            }
                                        },
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.weight(1f),
                                    ) { Text("测试连通性") }
                                    Button(
                                        enabled = !busy,
                                        onClick = {
                                            busy = true
                                            scope.launch {
                                                FerryRepository.saveCloudSyncConfig(cfg.copy(enabled = true))
                                                    .onSuccess { onToast("云同步配置已保存"); section = 0; reloadLocal() }
                                                    .onFailure { onToast("保存失败: ${it.message}") }
                                                busy = false
                                            }
                                        },
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.weight(1f),
                                    ) { Text("保存配置") }
                                }
                            }
                        }
                    }

                    2 -> {
                        // Local Pre-Sync Backups
                        Text(
                            text = "覆盖前自动留存最近 5 份备份，随时一键还原。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        if (backups.isEmpty()) {
                            InsetGroupedCard {
                                Text(
                                    text = "暂无本地安全备份。",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(18.dp),
                                )
                            }
                        } else {
                            InsetGroupedCard {
                                backups.forEachIndexed { idx, bk ->
                                    if (idx > 0) InsetDivider()
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 14.dp, vertical = 12.dp),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(bk.name, style = MaterialTheme.typography.labelMedium.copy(fontFamily = FontFamily.Monospace))
                                            Text(
                                                text = "${bk.profiles} 订阅 · ${bk.rules} 规则 · ${bk.groups} 组 · ${fmtSyncTime(bk.createdAt)}",
                                                style = MaterialTheme.typography.labelSmall,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                        FilledTonalButton(
                                            enabled = !busy,
                                            onClick = {
                                                busy = true
                                                scope.launch {
                                                    FerryRepository.restoreCloudSyncBackup(bk.name)
                                                        .onSuccess { onToast("已回滚至备份 ${bk.name}") }
                                                        .onFailure { onToast("回滚失败: ${it.message}") }
                                                    busy = false
                                                }
                                            },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                                            modifier = Modifier.height(32.dp),
                                        ) {
                                            Icon(Icons.Rounded.Restore, null, modifier = Modifier.size(15.dp))
                                            Spacer(Modifier.width(4.dp))
                                            Text("还原", style = MaterialTheme.typography.labelSmall)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

private fun fmtSyncTime(tsSec: Long): String {
    if (tsSec <= 0L) return "--"
    return SimpleDateFormat("MM-dd HH:mm", Locale.getDefault()).format(Date(tsSec * 1000))
}
