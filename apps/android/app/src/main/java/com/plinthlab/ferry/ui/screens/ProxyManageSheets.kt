package com.plinthlab.ferry.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Layers
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.material.icons.rounded.CloudQueue
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.rounded.PhoneAndroid
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Sync
import com.plinthlab.ferry.PairedHost
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.core.CustomGroupItem
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.ProfileSummary
import com.plinthlab.ferry.core.RouteRuleItem
import com.plinthlab.ferry.core.ServicePresetItem
import com.plinthlab.ferry.core.SyncPreviewInfo
import com.plinthlab.ferry.ui.components.CompactSlidingPills
import com.plinthlab.ferry.ui.components.SlidingSegmentedBar
import com.plinthlab.ferry.ui.components.springClickable
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SyncConfirmSheet(
    preview: SyncPreviewInfo,
    busy: Boolean,
    onDismiss: () -> Unit,
    onConfirm: (strategy: String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val hasLocalOnly = preview.localOnlyProfiles > 0 || preview.localOnlyRules > 0 || preview.localOnlyGroups > 0

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Text("确认配置同步方式", style = MaterialTheme.typography.headlineSmall)
            Text(
                text = "来源：${preview.hostName.ifBlank { "已配对设备" }} · 共 ${preview.remoteProfiles} 份订阅 · ${preview.remoteRules} 条规则 · ${preview.remoteGroups} 个自定义组",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            if (hasLocalOnly) {
                Surface(
                    shape = RoundedCornerShape(14.dp),
                    color = FerryAmberDeep.copy(alpha = 0.10f),
                    border = BorderStroke(0.8.dp, FerryAmberDeep.copy(alpha = 0.35f)),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(Icons.Rounded.WarningAmber, null, tint = FerryAmberDeep, modifier = Modifier.size(20.dp))
                        Text(
                            text = "检测到手机本地独有配置（${preview.localOnlyProfiles} 份订阅 / ${preview.localOnlyRules} 条规则 / ${preview.localOnlyGroups} 个组），建议选择「智能合并」避免误删。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                }
            }

            // Option 1: Smart Merge (Recommended)
            Surface(
                shape = RoundedCornerShape(18.dp),
                color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.45f),
                border = BorderStroke(1.2.dp, MaterialTheme.colorScheme.primary),
                modifier = Modifier
                    .fillMaxWidth()
                    .springClickable(enabled = !busy) { onConfirm("merge") },
            ) {
                Row(
                    modifier = Modifier.padding(16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(40.dp)
                            .clip(CircleShape)
                            .background(MaterialTheme.colorScheme.primary),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (busy) {
                            CircularProgressIndicator(modifier = Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp)
                        } else {
                            Icon(Icons.Rounded.Layers, null, tint = Color.White, modifier = Modifier.size(20.dp))
                        }
                    }
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text("智能合并（推荐）", style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.primary)
                        Text(
                            text = "按 ID / 链接并入来源设备的最新配置，完整保留本机独有的订阅、规则与已选节点。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }

            // Option 2: Full Overwrite
            Surface(
                shape = RoundedCornerShape(18.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
                border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outline),
                modifier = Modifier
                    .fillMaxWidth()
                    .springClickable(enabled = !busy) { onConfirm("overwrite") },
            ) {
                Row(
                    modifier = Modifier.padding(16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(40.dp)
                            .clip(CircleShape)
                            .background(FerryRed.copy(alpha = 0.14f)),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Rounded.AutoAwesome, null, tint = FerryRed, modifier = Modifier.size(20.dp))
                    }
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text("完全覆盖本机配置", style = MaterialTheme.typography.titleSmall, color = FerryRed)
                        Text(
                            text = "清空本机差异项，使订阅、规则与自定义组与来源设备保持 100% 一致（与云同步统一模式一致）。",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AddSubscriptionSheet(
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    var tab by remember { mutableIntStateOf(0) } // 0 = URL, 1 = YAML
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    var yaml by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Text("添加节点订阅", style = MaterialTheme.typography.headlineSmall)
            SlidingSegmentedBar(
                items = listOf("订阅链接 URL", "粘贴 YAML 配置"),
                selectedIndex = tab,
                onSelect = { tab = it },
            )
            OutlinedTextField(
                value = name,
                onValueChange = { name = it },
                label = { Text("订阅名称（留空自动识别）") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )
            if (tab == 0) {
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    label = { Text("Clash / Mihomo 订阅链接") },
                    placeholder = { Text("https://...") },
                    maxLines = 3,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth(),
                )
            } else {
                OutlinedTextField(
                    value = yaml,
                    onValueChange = { yaml = it },
                    label = { Text("YAML 配置全文") },
                    placeholder = { Text("proxies:\n  - name: ...") },
                    minLines = 4,
                    maxLines = 8,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            Button(
                enabled = !busy && ((tab == 0 && url.isNotBlank()) || (tab == 1 && yaml.isNotBlank())),
                onClick = {
                    busy = true
                    scope.launch {
                        val res = if (tab == 0) {
                            FerryRepository.addRemoteSubscription(name, url)
                        } else {
                            FerryRepository.importProfileYAML(name, yaml)
                        }
                        res.onSuccess {
                            onToast("订阅导入成功")
                            onDismiss()
                        }.onFailure {
                            onToast("导入失败: ${it.message}")
                        }
                        busy = false
                    }
                },
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                if (busy) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp)
                    Spacer(Modifier.width(8.dp))
                }
                Text(if (busy) "拉取并校验配置..." else "确认导入", style = MaterialTheme.typography.titleSmall)
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AddCustomGroupSheet(
    editing: CustomGroupItem? = null,
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf(editing?.name.orEmpty()) }
    var type by remember { mutableStateOf(editing?.type ?: "select") }
    var filter by remember { mutableStateOf(editing?.filter.orEmpty()) }
    var exclude by remember { mutableStateOf(editing?.exclude.orEmpty()) }
    var includeDirect by remember { mutableStateOf(editing?.includeDirect ?: false) }
    var busy by remember { mutableStateOf(false) }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(if (editing == null) "新建自定义节点组" else "编辑自定义节点组", style = MaterialTheme.typography.headlineSmall)
            OutlinedTextField(
                value = name,
                onValueChange = { name = it },
                label = { Text("分组名称（如：AI 专用 / 日港低延迟）") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("分组类型", style = MaterialTheme.typography.titleSmall)
                CompactSlidingPills(
                    options = listOf("select" to "手动选点", "url-test" to "自动测速"),
                    selected = type,
                    onSelect = { type = it },
                )
            }
            OutlinedTextField(
                value = filter,
                onValueChange = { filter = it },
                label = { Text("节点关键词 / 正则筛选") },
                placeholder = { Text("例如：日本|JP|东京|US") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = exclude,
                onValueChange = { exclude = it },
                label = { Text("排除关键词（可选）") },
                placeholder = { Text("例如：倍率|到期|剩余") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("包含 DIRECT 直连选项", style = MaterialTheme.typography.bodyMedium)
                Switch(checked = includeDirect, onCheckedChange = { includeDirect = it })
            }
            Button(
                enabled = !busy && name.isNotBlank(),
                onClick = {
                    busy = true
                    scope.launch {
                        FerryRepository.upsertCustomGroup(
                            id = editing?.id.orEmpty(),
                            name = name,
                            type = type,
                            filter = filter,
                            exclude = exclude,
                            includeDirect = includeDirect,
                            enabled = editing?.enabled ?: true,
                        ).onSuccess {
                            onToast(if (editing == null) "已创建自定义组：$name" else "已更新自定义组：$name")
                            onDismiss()
                        }.onFailure { onToast("创建失败: ${it.message}") }
                        busy = false
                    }
                },
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                Text(if (busy) "保存中..." else "保存并生效", style = MaterialTheme.typography.titleSmall)
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AddRouteRuleSheet(
    availableTargets: List<String>,
    editing: RouteRuleItem? = null,
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    var ruleType by remember { mutableStateOf(editing?.type ?: "DOMAIN-SUFFIX") }
    var value by remember { mutableStateOf(editing?.value.orEmpty()) }
    var target by remember { mutableStateOf(editing?.target ?: "PROXY") }
    var note by remember { mutableStateOf(editing?.note.orEmpty()) }
    var busy by remember { mutableStateOf(false) }

    val types = listOf(
        "DOMAIN-SUFFIX" to "域名后缀",
        "DOMAIN" to "精确域名",
        "DOMAIN-KEYWORD" to "关键词",
        "IP-CIDR" to "IP 段",
    )

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(if (editing == null) "添加自定义分流规则" else "编辑分流规则", style = MaterialTheme.typography.headlineSmall)

            // Rule Type Chips
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                types.forEach { (code, label) ->
                    val active = ruleType == code
                    Surface(
                        shape = RoundedCornerShape(12.dp),
                        color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant,
                        modifier = Modifier.clickable { ruleType = code },
                    ) {
                        Text(
                            text = label,
                            style = MaterialTheme.typography.labelMedium,
                            color = if (active) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                        )
                    }
                }
            }

            OutlinedTextField(
                value = value,
                onValueChange = { value = it },
                label = { Text(if (ruleType == "IP-CIDR") "IP / CIDR（如 10.0.0.0/8）" else "域名或关键词（如 openai.com）") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )

            // Target Outbound Selector
            Text("出口目标", style = MaterialTheme.typography.titleSmall)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                availableTargets.forEach { t ->
                    val active = target == t
                    Surface(
                        shape = RoundedCornerShape(12.dp),
                        color = if (active) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
                        border = if (active) BorderStroke(1.dp, MaterialTheme.colorScheme.primary) else null,
                        modifier = Modifier.clickable { target = t },
                    ) {
                        Text(
                            text = t,
                            style = MaterialTheme.typography.labelMedium,
                            color = if (active) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                        )
                    }
                }
            }

            OutlinedTextField(
                value = note,
                onValueChange = { note = it },
                label = { Text("备注（可选）") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )

            Button(
                enabled = !busy && value.isNotBlank(),
                onClick = {
                    busy = true
                    scope.launch {
                        FerryRepository.upsertRouteRule(
                            id = editing?.id.orEmpty(),
                            type = ruleType,
                            value = value,
                            target = target,
                            note = note,
                            enabled = editing?.enabled ?: true,
                        ).onSuccess {
                            onToast("规则已生效：$value → $target")
                            onDismiss()
                        }.onFailure { onToast("保存失败: ${it.message}") }
                        busy = false
                    }
                },
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                Text(if (busy) "应用中..." else "保存规则", style = MaterialTheme.typography.titleSmall)
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ServiceTargetPickerSheet(
    service: ServicePresetItem,
    availableTargets: List<String>,
    onDismiss: () -> Unit,
    onSelectTarget: (String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(service.name, style = MaterialTheme.typography.headlineSmall)
            Text(service.desc, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(4.dp))
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                val options = listOf("" to "跟随全局分流策略（默认）") + availableTargets.map { it to it }
                options.forEach { (key, label) ->
                    val selected = service.target == key
                    Surface(
                        shape = RoundedCornerShape(14.dp),
                        color = if (selected) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.55f)
                        else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f),
                        border = if (selected) BorderStroke(1.dp, MaterialTheme.colorScheme.primary) else null,
                        modifier = Modifier
                            .fillMaxWidth()
                            .springClickable {
                                onSelectTarget(key)
                                onDismiss()
                            },
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 14.dp, vertical = 12.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = label,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                            )
                            if (selected) {
                                Icon(Icons.Rounded.CheckCircle, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                            }
                        }
                    }
                }
            }
        }
    }
}


@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EditSubscriptionSheet(
    profile: ProfileSummary,
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf(profile.name) }
    var prefix by remember { mutableStateOf(profile.prefix) }
    var url by remember { mutableStateOf(profile.url) }
    var busy by remember { mutableStateOf(false) }

    ModalBottomSheet(
        onDismissRequest = { if (!busy) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("编辑订阅信息", style = MaterialTheme.typography.headlineSmall)
                if (profile.isPrimary) {
                    Surface(
                        shape = RoundedCornerShape(8.dp),
                        color = FerryGreen.copy(alpha = 0.14f),
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(Icons.Rounded.Star, null, tint = FerryGreen, modifier = Modifier.size(14.dp))
                            Text("当前主订阅", style = MaterialTheme.typography.labelSmall, color = FerryGreen)
                        }
                    }
                }
            }

            OutlinedTextField(
                value = name,
                onValueChange = { name = it },
                label = { Text("订阅备注名称") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )

            OutlinedTextField(
                value = prefix,
                onValueChange = { prefix = it },
                label = { Text("多订阅节点前缀（可选，防止重名）") },
                placeholder = { Text("例如：东京VPS / 机场A") },
                singleLine = true,
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth(),
            )

            if (profile.type == "remote") {
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    label = { Text("远程订阅链接 URL") },
                    maxLines = 3,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            if (!profile.isPrimary) {
                OutlinedButton(
                    enabled = !busy,
                    onClick = {
                        busy = true
                        scope.launch {
                            FerryRepository.setActiveProfile(profile.id)
                                .onSuccess {
                                    onToast("已将「${profile.name}」设为主订阅")
                                    onDismiss()
                                }
                                .onFailure { onToast("切换主订阅失败: ${it.message}") }
                            busy = false
                        }
                    },
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(44.dp),
                ) {
                    Icon(Icons.Rounded.Star, null, modifier = Modifier.size(17.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("设为主订阅（决定默认策略组与规则骨架）", style = MaterialTheme.typography.labelMedium)
                }
            }

            Button(
                enabled = !busy && name.isNotBlank(),
                onClick = {
                    busy = true
                    scope.launch {
                        FerryRepository.updateProfileMeta(profile.id, name, prefix, url)
                            .onSuccess {
                                onToast("订阅信息已更新")
                                onDismiss()
                            }
                            .onFailure { onToast("更新失败: ${it.message}") }
                        busy = false
                    }
                },
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                Text(if (busy) "保存中..." else "保存修改", style = MaterialTheme.typography.titleSmall)
            }
        }
    }
}


@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ConfigSyncHubSheet(
    state: FerryUiState,
    onDismiss: () -> Unit,
    onPickHost: (PairedHost) -> Unit,
    onOpenCloudSync: () -> Unit,
    onOpenScan: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text("配置同步", style = MaterialTheme.typography.headlineSmall)
            Text(
                text = "选择来源设备或云端，统一支持「智能合并」与「完全覆盖」两种策略。",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            // 1. Local Device Config Summary
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
                border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(MaterialTheme.colorScheme.primaryContainer),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Rounded.PhoneAndroid, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                    }
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = "本机配置（${state.localDeviceName.ifBlank { "当前设备" }}）",
                            style = MaterialTheme.typography.titleSmall,
                        )
                        Text(
                            text = "${state.profiles.size} 份订阅 · ${state.customGroups.size} 个自定义组 · ${state.customRoutes.size} 条规则",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }

            // 2. Paired LAN Devices (Multi-Host)
            Text(
                text = "局域网已配对设备 (${state.pairedHosts.size})",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (state.pairedHosts.isEmpty()) {
                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = MaterialTheme.colorScheme.surface,
                    border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
                    modifier = Modifier.fillMaxWidth().springClickable { onOpenScan() },
                ) {
                    Row(
                        modifier = Modifier.padding(14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(Icons.Rounded.QrCodeScanner, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                        Column(modifier = Modifier.weight(1f)) {
                            Text("暂未配对其他设备", style = MaterialTheme.typography.titleSmall)
                            Text("扫码配对电脑或另一台设备即可互拉配置", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            } else {
                state.pairedHosts.forEach { host ->
                    val online = state.pairedHostOnlineMap[host.id] ?: (host.id == state.activeHostId && state.desktopOnline)
                    val allowed = host.allowConfigSync
                    Surface(
                        shape = RoundedCornerShape(16.dp),
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(
                            width = if (online && allowed) 1.dp else 0.8.dp,
                            color = if (online && allowed) MaterialTheme.colorScheme.primary.copy(alpha = 0.5f) else MaterialTheme.colorScheme.outlineVariant,
                        ),
                        modifier = Modifier
                            .fillMaxWidth()
                            .springClickable(enabled = !state.syncingBundle && allowed) { onPickHost(host) },
                    ) {
                        Row(
                            modifier = Modifier.padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(38.dp)
                                    .clip(CircleShape)
                                    .background(if (online) FerryGreen.copy(alpha = 0.14f) else MaterialTheme.colorScheme.surfaceVariant),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    Icons.Rounded.LaptopMac,
                                    null,
                                    tint = if (online) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(host.name, style = MaterialTheme.typography.titleSmall)
                                    Text(
                                        text = if (online) "在线" else "离线",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = if (online) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                Text(
                                    text = "${host.hostIp}:${host.hostPort} · ${host.groupName}" + if (!allowed) "（该分组未开配置同步）" else "",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            if (allowed) {
                                Icon(Icons.Rounded.Sync, "拉取配置", tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                            }
                        }
                    }
                }
            }

            // 3. Encrypted Cloud Sync (WebDAV / S3)
            Text(
                text = "加密云端（WebDAV / S3）",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.38f),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.55f)),
                modifier = Modifier.fillMaxWidth().springClickable { onOpenCloudSync() },
            ) {
                Row(
                    modifier = Modifier.padding(14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(MaterialTheme.colorScheme.primary),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Rounded.CloudQueue, null, tint = Color.White, modifier = Modifier.size(20.dp))
                    }
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text("云端同步（WebDAV / S3）", style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
                        Text(
                            text = "端到端加密拉取或推送云端快照，共用合并 / 覆盖规则",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        }
    }
}
