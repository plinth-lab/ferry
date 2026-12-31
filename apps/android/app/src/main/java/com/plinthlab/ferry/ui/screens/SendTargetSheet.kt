package com.plinthlab.ferry.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.LaptopMac
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Radar
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Send
import androidx.compose.material.icons.rounded.Smartphone
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.connect.FerryCrypto
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import kotlinx.coroutines.launch

data class SendTargetChoice(
    val id: String,
    val name: String,
    val ip: String,
    val port: Int,
    val deviceToken: String?,
    val subtitle: String,
    val inGroup: Boolean,
    val isMobile: Boolean = false,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SendTargetSheet(
    title: String,
    state: FerryUiState,
    onDismiss: () -> Unit,
    onToast: (String) -> Unit,
    onConfirm: (target: SendTargetChoice, encrypted: Boolean, passcode: String) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    LaunchedEffect(Unit) {
        if (state.nearbyPeers.isEmpty()) {
            FerryRepository.scanNearbyPeers()
        }
    }

    val pairedChoices = remember(state.pairedHosts) {
        state.pairedHosts.map { h ->
            SendTargetChoice(
                id = "paired:${h.id}",
                name = h.name,
                ip = h.hostIp,
                port = h.hostPort,
                deviceToken = h.deviceToken,
                subtitle = "${h.groupName} · ${h.hostIp}:${h.hostPort}",
                inGroup = true,
            )
        }
    }

    val nearbyChoices = remember(state.nearbyPeers, state.pairedHosts) {
        val pairedAddrs = state.pairedHosts.map { "${it.hostIp}:${it.hostPort}" }.toSet()
        state.nearbyPeers
            .filterNot { "${it.ip}:${it.port}" in pairedAddrs }
            .map { p ->
                SendTargetChoice(
                    id = "nearby:${p.id}",
                    name = p.name,
                    ip = p.ip,
                    port = p.port,
                    deviceToken = null,
                    subtitle = "附近 · ${p.platform} · ${p.ip}:${p.port}",
                    inGroup = false,
                    isMobile = p.platform.equals("Android", true) || p.platform.equals("iOS", true),
                )
            }
    }

    var selectedId by remember(pairedChoices, nearbyChoices, state.activeHostId) {
        mutableStateOf(
            pairedChoices.firstOrNull { it.id == "paired:${state.activeHostId}" }?.id
                ?: pairedChoices.firstOrNull()?.id
                ?: nearbyChoices.firstOrNull()?.id
                ?: ""
        )
    }

    val selected = (pairedChoices + nearbyChoices).firstOrNull { it.id == selectedId }
    var encrypted by remember(selected?.id) { mutableStateOf(selected != null && !selected.inGroup) }
    var passcode by remember { mutableStateOf(FerryCrypto.generatePasscode(6)) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text("互联发送", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text(
                        text = title,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                IconButton(
                    onClick = { scope.launch { FerryRepository.scanNearbyPeers() } },
                    enabled = !state.scanningNearby,
                ) {
                    if (state.scanningNearby) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                    } else {
                        Icon(Icons.Rounded.Refresh, "扫描附近")
                    }
                }
            }

            if (pairedChoices.isNotEmpty()) {
                Text("已配对设备", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                pairedChoices.forEach { item ->
                    TargetChoiceRow(
                        item = item,
                        selected = selectedId == item.id,
                        onClick = {
                            selectedId = item.id
                            encrypted = false
                        },
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Icon(Icons.Rounded.Radar, null, modifier = Modifier.size(15.dp), tint = MaterialTheme.colorScheme.primary)
                    Text("附近设备 (${nearbyChoices.size})", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (nearbyChoices.isEmpty()) {
                Text(
                    text = if (state.scanningNearby) "正在扫描局域网..." else "未发现未配对的附近 Ferry 设备",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                nearbyChoices.forEach { item ->
                    TargetChoiceRow(
                        item = item,
                        selected = selectedId == item.id,
                        onClick = {
                            selectedId = item.id
                            encrypted = true
                        },
                    )
                }
            }

            // Optional AES-256-GCM Encryption + Passcode
            Surface(
                shape = RoundedCornerShape(12.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
            ) {
                Column(modifier = Modifier.fillMaxWidth().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Icon(Icons.Rounded.Lock, null, modifier = Modifier.size(16.dp), tint = MaterialTheme.colorScheme.primary)
                            Text("AES-256 加密传输（需提取码）", style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
                        }
                        Switch(checked = encrypted, onCheckedChange = { encrypted = it })
                    }
                    if (encrypted) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            OutlinedTextField(
                                value = passcode,
                                onValueChange = { passcode = it.take(8) },
                                placeholder = { Text("4-8 位提取码") },
                                singleLine = true,
                                shape = RoundedCornerShape(10.dp),
                                modifier = Modifier.weight(1f),
                            )
                            IconButton(
                                onClick = {
                                    FerryRepository.copyToAndroidClipboard(passcode)
                                    onToast("已复制提取码：$passcode")
                                },
                            ) {
                                Icon(Icons.Rounded.ContentCopy, "复制提取码")
                            }
                        }
                    }
                }
            }

            Button(
                enabled = selected != null && (!encrypted || passcode.isNotBlank()),
                onClick = {
                    val t = selected ?: return@Button
                    onConfirm(t, encrypted, if (encrypted) passcode.trim() else "")
                },
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier.fillMaxWidth().height(46.dp),
            ) {
                Icon(Icons.Rounded.Send, null, modifier = Modifier.size(17.dp))
                Spacer(Modifier.width(6.dp))
                Text(
                    text = if (selected != null) "发送到 ${selected.name}" else "请先选择或配对设备",
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun TargetChoiceRow(
    item: SendTargetChoice,
    selected: Boolean,
    onClick: () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = if (selected) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.45f) else MaterialTheme.colorScheme.surface,
        border = BorderStroke(
            width = if (selected) 1.5.dp else 1.dp,
            color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
        ),
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(34.dp)
                    .clip(RoundedCornerShape(9.dp))
                    .background(MaterialTheme.colorScheme.surfaceVariant),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (item.isMobile) Icons.Rounded.Smartphone else Icons.Rounded.LaptopMac,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                    tint = if (item.inGroup) FerryGreen else FerryAmberDeep,
                )
            }
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(item.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    text = item.subtitle,
                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (selected) {
                Icon(Icons.Rounded.CheckCircle, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
            }
        }
    }
}
