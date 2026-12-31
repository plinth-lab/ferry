package com.plinthlab.ferry.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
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
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.LocalPendingOffer
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.launch

@Composable
fun IncomingOfferDialog(
    offer: LocalPendingOffer,
    queueCount: Int,
    onToast: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var passcode by remember(offer.id) { mutableStateOf("") }
    var busy by remember(offer.id) { mutableStateOf(false) }
    var errorText by remember(offer.id) { mutableStateOf("") }

    AlertDialog(
        onDismissRequest = { /* Explicit accept/reject required */ },
        title = {
            Text(
                text = when {
                    queueCount > 1 -> "收到文件（待确认 $queueCount 项）"
                    offer.inGroup -> "组内文件传输确认"
                    else -> "非组内设备发来文件 · 二次确认"
                },
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                // Sender info + badges
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = "来自 ${offer.fromDeviceName}",
                            style = MaterialTheme.typography.titleSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        if (offer.fromIp.isNotBlank()) {
                            Text(
                                text = "(${offer.fromIp})",
                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        DetailPill(
                            text = if (offer.inGroup) offer.fromGroupName.ifBlank { "已授权组" }
                            else if (offer.firstContact) "陌生设备 · 首次接触" else "非组内设备",
                            color = if (offer.inGroup) FerryGreen else FerryAmberDeep,
                        )
                        if (offer.encrypted) {
                            DetailPill("AES-256 加密", MaterialTheme.colorScheme.primary)
                        }
                    }
                }

                // File batch preview
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f))
                        .padding(10.dp)
                        .heightIn(max = 140.dp)
                        .verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = "共 ${offer.files.size} 个文件 · ${fmtOfferBytes(offer.totalSize)}（拒绝则 0 字节传输）",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    offer.files.take(6).forEach { f ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                text = f.name,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            Text(
                                text = fmtOfferBytes(f.size),
                                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace),
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    if (offer.files.size > 6) {
                        Text(
                            text = "... 还有 ${offer.files.size - 6} 个文件",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }

                // Passcode input when encrypted
                if (offer.encrypted) {
                    OutlinedTextField(
                        value = passcode,
                        onValueChange = {
                            passcode = it.take(8)
                            errorText = ""
                        },
                        label = { Text("输入解密提取码") },
                        placeholder = { Text("4-8 位提取码", maxLines = 1) },
                        singleLine = true,
                        shape = RoundedCornerShape(10.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                if (errorText.isNotEmpty()) {
                    Text(errorText, style = MaterialTheme.typography.labelSmall, color = FerryRed)
                }

                // Action row
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    if (!offer.inGroup) {
                        TextButton(
                            enabled = !busy,
                            onClick = {
                                busy = true
                                scope.launch {
                                    FerryRepository.rejectLocalOffer(offer.id, ignoreSender = true)
                                    onToast("已拒绝并忽略该设备本次会话")
                                    busy = false
                                }
                            },
                        ) {
                            Text("忽略", color = FerryRed, style = MaterialTheme.typography.labelMedium)
                        }
                    }
                    OutlinedButton(
                        enabled = !busy,
                        onClick = {
                            busy = true
                            scope.launch {
                                FerryRepository.rejectLocalOffer(offer.id, ignoreSender = false)
                                onToast("已拒绝接收")
                                busy = false
                            }
                        },
                        shape = RoundedCornerShape(10.dp),
                        modifier = Modifier.weight(1f),
                    ) {
                        Text("拒绝")
                    }
                    Button(
                        enabled = !busy,
                        onClick = {
                            if (offer.encrypted && passcode.isBlank()) {
                                errorText = "请输入发送方提供的提取码"
                                return@Button
                            }
                            busy = true
                            scope.launch {
                                FerryRepository.acceptLocalOffer(offer.id, passcode = passcode)
                                    .onSuccess {
                                        onToast(if (offer.encrypted) "已确认，正在解密接收..." else "已同意接收")
                                    }
                                    .onFailure {
                                        errorText = it.message ?: "确认失败"
                                    }
                                busy = false
                            }
                        },
                        shape = RoundedCornerShape(10.dp),
                        modifier = Modifier.weight(1.3f),
                    ) {
                        Text(if (offer.encrypted) "解密接收" else "同意接收", maxLines = 1)
                    }
                }
            }
        },
        confirmButton = {},
    )
}

private fun fmtOfferBytes(n: Long): String {
    if (n <= 0) return "0 B"
    val kb = 1024.0
    val mb = kb * 1024.0
    val gb = mb * 1024.0
    return when {
        n >= gb -> String.format("%.2f GB", n / gb)
        n >= mb -> String.format("%.1f MB", n / mb)
        n >= kb -> String.format("%.0f KB", n / kb)
        else -> "$n B"
    }
}
