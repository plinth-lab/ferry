package com.plinthlab.ferry

import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.ContentPasteGo
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material.icons.rounded.Forum
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.plinthlab.ferry.connect.ChatMessageEntry
import com.plinthlab.ferry.core.AppInspector
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.ui.components.SlidingSegmentedBar
import com.plinthlab.ferry.ui.screens.DetailPill
import com.plinthlab.ferry.ui.screens.QuickPinboardsOverlayContent
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryTheme
import kotlinx.coroutines.launch
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * Lightweight QQ-style overlay chat popup triggered from the persistent Ferry notification
 * or ConnectScreen without pulling the user away from their current foreground app.
 */
class QuickChatActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            FerryTheme {
                QuickChatOverlay(
                    onDismiss = { finish() },
                    onOpenFullConnect = {
                        startActivity(
                            Intent(this, MainActivity::class.java).apply {
                                putExtra(MainActivity.EXTRA_OPEN_TAB, 2)
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                            }
                        )
                        finish()
                    },
                    onToast = { msg -> Toast.makeText(this, msg, Toast.LENGTH_SHORT).show() },
                )
            }
        }
    }
}

@Composable
private fun QuickChatOverlay(
    onDismiss: () -> Unit,
    onOpenFullConnect: () -> Unit,
    onToast: (String) -> Unit,
) {
    val state by FerryRepository.state.collectAsState()
    val scope = rememberCoroutineScope()
    var overlayTab by remember { mutableIntStateOf(0) } // 0 = 消息, 1 = 收藏板
    var draft by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    val listState = rememberLazyListState()
    val newestMsgId = state.chatMessages.firstOrNull()?.id
    LaunchedEffect(newestMsgId) {
        if (newestMsgId != null && listState.firstVisibleItemIndex <= 2) {
            listState.animateScrollToItem(0)
        }
    }

    LaunchedEffect(Unit) {
        FerryRepository.refreshLocalReceiverState()
        FerryRepository.refreshQuickPanelState()
        FerryRepository.refreshChatMessages(state.activeChatGroupId)
        if (state.paired) FerryRepository.refreshDesktopAll()
    }

    val groupChoices = remember(state.localGroups) {
        buildList {
            val hasPersonal = state.localGroups.any { it.id == "personal" }
            if (!hasPersonal) add("personal" to "我的设备")
            state.localGroups.forEach { add(it.id to it.name) }
            add("nearby" to "附近临时")
        }
    }

    val activeGid = state.activeChatGroupId.ifBlank { "personal" }

    // Transparent full-screen scrim: tapping outside dismisses instantly
    Box(
        modifier = Modifier
            .fillMaxSize()
            .imePadding()
            .clickable(
                indication = null,
                interactionSource = remember { MutableInteractionSource() },
                onClick = onDismiss,
            )
            .padding(horizontal = 14.dp, vertical = 32.dp),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Surface(
            shape = RoundedCornerShape(24.dp),
            color = MaterialTheme.colorScheme.surface,
            shadowElevation = 12.dp,
            border = BorderStroke(0.8.dp, MaterialTheme.colorScheme.outlineVariant),
            modifier = Modifier
                .fillMaxWidth()
                .fillMaxHeight(0.68f)
                .clickable(
                    indication = null,
                    interactionSource = remember { MutableInteractionSource() },
                    onClick = {},
                ),
        ) {
            Column(
                modifier = Modifier.fillMaxSize().padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                // Header
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Box(
                            modifier = Modifier
                                .size(30.dp)
                                .clip(CircleShape)
                                .background(MaterialTheme.colorScheme.primaryContainer),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(Icons.Rounded.Forum, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(16.dp))
                        }
                        Column {
                            Text("Ferry 快捷消息", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                            Text(
                                text = if (state.desktopOnline) "${state.hostName} 在线" else "局域网消息与剪切板流",
                                style = MaterialTheme.typography.labelSmall,
                                color = if (state.desktopOnline) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    Row {
                        IconButton(onClick = onOpenFullConnect, modifier = Modifier.size(32.dp)) {
                            Icon(Icons.AutoMirrored.Rounded.OpenInNew, "进入主界面", modifier = Modifier.size(17.dp))
                        }
                        IconButton(onClick = onDismiss, modifier = Modifier.size(32.dp)) {
                            Icon(Icons.Rounded.Close, "关闭", modifier = Modifier.size(18.dp))
                        }
                    }
                }

                SlidingSegmentedBar(
                    items = listOf(
                        "消息",
                        "收藏板 (${state.quickPinned.size})",
                    ),
                    selectedIndex = overlayTab,
                    onSelect = { overlayTab = it },
                )

                if (overlayTab == 1) {
                    val activeGroupName = groupChoices.firstOrNull { it.first == activeGid }?.second ?: "我的设备"
                    Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
                        QuickPinboardsOverlayContent(
                            state = state,
                            activeChatGroupId = activeGid,
                            activeChatGroupName = activeGroupName,
                            onCopiedAndDismiss = { msg ->
                                onToast(msg)
                                onDismiss()
                            },
                            onToast = onToast,
                        )
                    }
                } else {
                // Group Pills
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 30.dp)
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    groupChoices.forEach { (gid, gName) ->
                        val selected = gid == activeGid
                        Surface(
                            shape = RoundedCornerShape(10.dp),
                            color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant,
                            modifier = Modifier
                                .heightIn(min = 28.dp)
                                .clickable { FerryRepository.selectChatGroup(gid) },
                        ) {
                            Box(
                                contentAlignment = Alignment.Center,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                            ) {
                                Text(
                                    text = gName,
                                    style = MaterialTheme.typography.labelSmall,
                                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                    color = if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }

                // Message Stream (newest at bottom)
                LazyColumn(
                    state = listState,
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                    reverseLayout = true,
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (state.chatMessages.isEmpty()) {
                        item {
                            Box(
                                modifier = Modifier.fillMaxWidth().padding(vertical = 36.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = "本组暂无消息，发送文字或复制剪切板即可同步",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    } else {
                        items(state.chatMessages, key = { it.id }) { msg ->
                            QuickChatBubble(
                                msg = msg,
                                onCopy = {
                                    FerryRepository.copyToAndroidClipboard(it)
                                    onToast("已复制到剪切板")
                                },
                            )
                        }
                    }
                }

                // Compact WeChat-style Bottom Composer
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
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
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                                    maxLines = 1,
                                )
                            }
                            BasicTextField(
                                value = draft,
                                onValueChange = { draft = it },
                                maxLines = 3,
                                textStyle = MaterialTheme.typography.bodySmall.copy(color = MaterialTheme.colorScheme.onSurface),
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
                                val t = draft
                                sending = true
                                scope.launch {
                                    FerryRepository.sendChatMessage(activeGid, t, syncClipboard = activeGid != "nearby")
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
        }
    }
}

@Composable
private fun QuickChatBubble(
    msg: ChatMessageEntry,
    onCopy: (String) -> Unit,
) {
    val timeStr = remember(msg.createdAt) {
        if (msg.createdAt <= 0L) "" else SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(msg.createdAt))
    }
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
        border = BorderStroke(0.6.dp, MaterialTheme.colorScheme.outlineVariant),
        modifier = Modifier
            .fillMaxWidth()
            .clickable(enabled = msg.kind != "file" && msg.text.isNotBlank()) { onCopy(msg.text) },
    ) {
        Column(modifier = Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Text(msg.senderName, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
                    if (msg.kind == "clipboard") {
                        DetailPill("剪切板", MaterialTheme.colorScheme.primary)
                    } else if (msg.kind == "file") {
                        DetailPill("文件", FerryGreen)
                    }
                }
                Text(timeStr, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (msg.kind == "file" && msg.fileBatch != null) {
                val first = msg.fileBatch.files.firstOrNull()
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Icon(Icons.Rounded.Description, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(16.dp))
                    Text(
                        text = first?.name ?: "临时文件卡片",
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    val stLabel = when (msg.fileBatch.status) {
                        "downloaded" -> if (first?.existsOnDisk == false && !first.localPath.isBlank()) "本地已清理" else "已接收"
                        "rejected" -> "已拒绝"
                        "expired" -> "已失效"
                        else -> "临时分享"
                    }
                    Text(stLabel, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.Bottom,
                ) {
                    Text(
                        text = msg.text,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 4,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Spacer(Modifier.width(6.dp))
                    Icon(Icons.Rounded.ContentCopy, "复制", modifier = Modifier.size(13.dp), tint = MaterialTheme.colorScheme.primary)
                }
            }
        }
    }
}
