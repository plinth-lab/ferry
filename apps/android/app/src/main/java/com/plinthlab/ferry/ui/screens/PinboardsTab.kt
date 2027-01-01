package com.plinthlab.ferry.ui.screens

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Bolt
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.automirrored.rounded.DriveFileMove
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.Image
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.PushPin
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.core.PinboardEntry
import com.plinthlab.ferry.core.QuickClipEntry
import com.plinthlab.ferry.expand.TextExpandEngine
import com.plinthlab.ferry.ui.theme.FerryAmberDeep
import com.plinthlab.ferry.ui.theme.FerryGreen
import com.plinthlab.ferry.ui.theme.FerryRed
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

data class PinboardColorDef(
    val id: String,
    val label: String,
    val color: Color,
)

val PINBOARD_COLORS = listOf(
    PinboardColorDef("red", "红", Color(0xFFEF4444)),
    PinboardColorDef("orange", "橙", Color(0xFFF97316)),
    PinboardColorDef("yellow", "黄", Color(0xFFEAB308)),
    PinboardColorDef("green", "绿", Color(0xFF22C55E)),
    PinboardColorDef("blue", "蓝", Color(0xFF3B82F6)),
    PinboardColorDef("purple", "紫", Color(0xFFA855F7)),
    PinboardColorDef("pink", "粉", Color(0xFFEC4899)),
    PinboardColorDef("gray", "灰", Color(0xFF64748B)),
)

fun pinboardColorFor(id: String?): Color =
    PINBOARD_COLORS.firstOrNull { it.id == id }?.color ?: Color(0xFF3B82F6)

private const val BOARD_FILTER_ALL = "__ALL_PINNED__"
private const val BOARD_FILTER_HISTORY = "__HISTORY__"

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PinboardsTab(
    state: FerryUiState,
    externalAddTrigger: Int = 0,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val haptics = LocalHapticFeedback.current
    val lifecycleOwner = LocalLifecycleOwner.current

    var selectedBoardFilter by remember { mutableStateOf(BOARD_FILTER_ALL) }
    var searchQuery by remember { mutableStateOf("") }
    var expandEnabled by remember { mutableStateOf(TextExpandEngine.isServiceEnabled(context)) }

    // Dialog & Sheet states
    var showExpandSheet by remember { mutableStateOf(false) }
    var editingBoard by remember { mutableStateOf<PinboardEntry?>(null) }
    var showCreateBoardDialog by remember { mutableStateOf(false) }
    var showAddSnippetDialog by remember { mutableStateOf(false) }
    var editingClip by remember { mutableStateOf<QuickClipEntry?>(null) }
    var movingClip by remember { mutableStateOf<QuickClipEntry?>(null) }
    var sendingClip by remember { mutableStateOf<QuickClipEntry?>(null) }
    var previewImageId by remember { mutableStateOf<String?>(null) }

    // Refresh Pinboards & Accessibility status on resume
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                expandEnabled = TextExpandEngine.isServiceEnabled(context)
                FerryRepository.refreshQuickPanelState()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    LaunchedEffect(Unit) {
        FerryRepository.refreshQuickPanelState()
        expandEnabled = TextExpandEngine.isServiceEnabled(context)
    }

    LaunchedEffect(externalAddTrigger) {
        if (externalAddTrigger > 0) {
            showAddSnippetDialog = true
        }
    }

    // Reset filter if active board was deleted
    LaunchedEffect(state.pinboards) {
        if (selectedBoardFilter != BOARD_FILTER_ALL &&
            selectedBoardFilter != BOARD_FILTER_HISTORY &&
            state.pinboards.none { it.id == selectedBoardFilter }
        ) {
            selectedBoardFilter = BOARD_FILTER_ALL
        }
    }

    val boardMap = remember(state.pinboards) { state.pinboards.associateBy { it.id } }
    val activeCustomBoard = remember(selectedBoardFilter, boardMap) { boardMap[selectedBoardFilter] }
    val keywordRuleCount = remember(state.quickPinned) {
        state.quickPinned.count { it.keyword.trim().length >= 2 && it.text.isNotBlank() }
    }

    val visibleItems = remember(state.quickPinned, state.quickHistory, selectedBoardFilter, searchQuery) {
        val base = when (selectedBoardFilter) {
            BOARD_FILTER_ALL -> state.quickPinned
            BOARD_FILTER_HISTORY -> state.quickHistory
            else -> state.quickPinned.filter { it.pinboardId == selectedBoardFilter }
        }
        val tokens = searchQuery.trim().lowercase().split(Regex("\\s+")).filter { it.isNotEmpty() }
        if (tokens.isEmpty()) base
        else base.filter { it.matchesSearchTokens(tokens) }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
    ) {
        // 1. Compact Search Bar + Text-Expand Pill
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            CompactSearchBox(
                query = searchQuery,
                placeholder = "搜索标题、内容、触发词...",
                onQueryChange = { searchQuery = it },
                modifier = Modifier.weight(1f),
            )

            Surface(
                shape = RoundedCornerShape(12.dp),
                color = if (expandEnabled) FerryGreen.copy(alpha = 0.14f) else MaterialTheme.colorScheme.surfaceVariant,
                border = BorderStroke(
                    0.7.dp,
                    if (expandEnabled) FerryGreen.copy(alpha = 0.45f) else MaterialTheme.colorScheme.outlineVariant,
                ),
                modifier = Modifier
                    .height(38.dp)
                    .clickable { showExpandSheet = true },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        Icons.Rounded.Bolt,
                        contentDescription = "打字展开",
                        tint = if (expandEnabled) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = if (expandEnabled) "展开中" else "打字展开",
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        color = if (expandEnabled) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                    )
                }
            }
        }

        // 2. Horizontal Board Pills (全部固定 | Custom Colored Boards | 最近历史 | +分组)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(7.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BoardFilterPill(
                label = "全部 (${state.quickPinned.size})",
                dotColor = null,
                selected = selectedBoardFilter == BOARD_FILTER_ALL,
                onClick = { selectedBoardFilter = BOARD_FILTER_ALL },
            )
            state.pinboards.forEach { b ->
                val count = state.quickPinned.count { it.pinboardId == b.id }
                BoardFilterPill(
                    label = "${b.name} ($count)",
                    dotColor = pinboardColorFor(b.color),
                    selected = selectedBoardFilter == b.id,
                    onClick = { selectedBoardFilter = b.id },
                )
            }
            BoardFilterPill(
                label = "历史 (${state.quickHistory.size})",
                dotColor = null,
                isHistory = true,
                selected = selectedBoardFilter == BOARD_FILTER_HISTORY,
                onClick = { selectedBoardFilter = BOARD_FILTER_HISTORY },
            )
            Surface(
                shape = RoundedCornerShape(10.dp),
                color = MaterialTheme.colorScheme.surface,
                border = BorderStroke(0.7.dp, MaterialTheme.colorScheme.outlineVariant),
                modifier = Modifier.clickable { showCreateBoardDialog = true },
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 9.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Icon(Icons.Rounded.Add, null, modifier = Modifier.size(14.dp), tint = MaterialTheme.colorScheme.primary)
                    Text("分组", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
                }
            }
        }

        // Optional inline bar for active custom board actions (rename / color / delete)
        if (activeCustomBoard != null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 18.dp, vertical = 2.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Box(
                        modifier = Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(pinboardColorFor(activeCustomBoard.color)),
                    )
                    Text(
                        text = activeCustomBoard.name,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    TextButton(
                        onClick = { editingBoard = activeCustomBoard },
                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                        modifier = Modifier.height(28.dp),
                    ) {
                        Icon(Icons.Rounded.Edit, null, modifier = Modifier.size(13.dp))
                        Spacer(Modifier.width(3.dp))
                        Text("编辑分组", style = MaterialTheme.typography.labelSmall)
                    }
                    TextButton(
                        onClick = { showAddSnippetDialog = true },
                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                        modifier = Modifier.height(28.dp),
                    ) {
                        Icon(Icons.Rounded.Add, null, modifier = Modifier.size(13.dp))
                        Spacer(Modifier.width(2.dp))
                        Text("新增片段", style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
        }

        // 3. Cards List
        if (visibleItems.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(horizontal = 24.dp),
                contentAlignment = Alignment.Center,
            ) {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = if (selectedBoardFilter == BOARD_FILTER_HISTORY) Icons.Rounded.History else Icons.Rounded.PushPin,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f),
                        modifier = Modifier.size(36.dp),
                    )
                    Text(
                        text = when {
                            searchQuery.isNotBlank() -> "没有匹配「$searchQuery」的卡片"
                            selectedBoardFilter == BOARD_FILTER_HISTORY -> "暂无本地剪贴历史"
                            else -> "收藏板还是空的"
                        },
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = if (selectedBoardFilter == BOARD_FILTER_HISTORY) {
                            "在电脑或本机复制后，可通过云同步或直接新增常用片段"
                        } else {
                            "支持给常用文本设置触发词（如 ;mail），在任意 App 敲字即可秒展开，并与 macOS 端云同步"
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (selectedBoardFilter != BOARD_FILTER_HISTORY && searchQuery.isBlank()) {
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            FilledTonalButton(onClick = { showAddSnippetDialog = true }) {
                                Icon(Icons.Rounded.Add, null, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(4.dp))
                                Text("新建片段")
                            }
                            if (state.pinboards.isEmpty()) {
                                OutlinedButton(onClick = { showCreateBoardDialog = true }) {
                                    Text("新建分组")
                                }
                            }
                        }
                    }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(visibleItems, key = { it.id }) { clip ->
                    val board = boardMap[clip.pinboardId]
                    PinboardClipCard(
                        clip = clip,
                        board = board,
                        onCopy = {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            copyClipToAndroid(clip, onToast)
                        },
                        onSendToGroup = { sendingClip = clip },
                        onEdit = { editingClip = clip },
                        onMoveBoard = { movingClip = clip },
                        onDelete = {
                            scope.launch {
                                FerryRepository.deleteQuickClip(clip.id)
                                    .onSuccess { onToast("已删除卡片") }
                                    .onFailure { onToast("删除失败: ${it.message}") }
                            }
                        },
                        onPreviewImage = { imgId -> previewImageId = imgId },
                    )
                }
                item { Spacer(Modifier.height(16.dp)) }
            }
        }
    }

    // --- Sheet: Text Expand Accessibility Status & Live Test ---
    if (showExpandSheet) {
        TextExpandGuideSheet(
            enabled = expandEnabled,
            ruleCount = keywordRuleCount,
            onDismiss = { showExpandSheet = false },
            onRefreshStatus = { expandEnabled = TextExpandEngine.isServiceEnabled(context) },
        )
    }

    // --- Sheet: Send Clip to LAN Group ---
    sendingClip?.let { clip ->
        SendClipToGroupSheet(
            state = state,
            clip = clip,
            onDismiss = { sendingClip = null },
            onSent = { groupName ->
                sendingClip = null
                onToast("已发送到「$groupName」")
            },
            onError = { onToast(it) },
        )
    }

    // --- Dialog: Create Board ---
    if (showCreateBoardDialog) {
        PinboardEditorDialog(
            initialBoard = null,
            onDismiss = { showCreateBoardDialog = false },
            onSave = { name, color ->
                scope.launch {
                    FerryRepository.createPinboard(name, color)
                        .onSuccess {
                            showCreateBoardDialog = false
                            onToast("已创建分组「$name」")
                        }
                        .onFailure { onToast("创建失败: ${it.message}") }
                }
            },
            onDelete = null,
        )
    }

    // --- Dialog: Edit Board ---
    editingBoard?.let { b ->
        PinboardEditorDialog(
            initialBoard = b,
            onDismiss = { editingBoard = null },
            onSave = { name, color ->
                scope.launch {
                    FerryRepository.updatePinboard(b.id, name, color)
                        .onSuccess {
                            editingBoard = null
                            onToast("已更新分组")
                        }
                        .onFailure { onToast("更新失败: ${it.message}") }
                }
            },
            onDelete = {
                scope.launch {
                    FerryRepository.deletePinboard(b.id)
                        .onSuccess {
                            editingBoard = null
                            selectedBoardFilter = BOARD_FILTER_ALL
                            onToast("已删除分组「${b.name}」")
                        }
                        .onFailure { onToast("删除失败: ${it.message}") }
                }
            },
        )
    }

    // --- Dialog: Add Snippet ---
    if (showAddSnippetDialog) {
        val defaultBoardId = activeCustomBoard?.id ?: state.pinboards.firstOrNull()?.id.orEmpty()
        SnippetEditorDialog(
            boards = state.pinboards,
            initialBoardId = defaultBoardId,
            initialClip = null,
            onDismiss = { showAddSnippetDialog = false },
            onSave = { boardId, title, text, keyword ->
                scope.launch {
                    var targetBoard = boardId
                    if (targetBoard.isBlank()) {
                        // Zero-friction: auto-create default Pinboard if none exists yet
                        val created = FerryRepository.createPinboard("常用片段", "blue")
                        if (created.isFailure) {
                            onToast("自动创建分组失败: ${created.exceptionOrNull()?.message}")
                            return@launch
                        }
                        targetBoard = FerryRepository.state.value.pinboards.firstOrNull()?.id.orEmpty()
                    }
                    FerryRepository.addQuickSnippet(targetBoard, title, text, keyword)
                        .onSuccess {
                            showAddSnippetDialog = false
                            if (selectedBoardFilter == BOARD_FILTER_HISTORY) {
                                selectedBoardFilter = BOARD_FILTER_ALL
                            }
                            onToast(if (keyword.isNotBlank()) "已保存，触发词 $keyword 已就绪" else "已保存到收藏板")
                        }
                        .onFailure { onToast("保存失败: ${it.message}") }
                }
            },
        )
    }

    // --- Dialog: Edit Clip ---
    editingClip?.let { clip ->
        SnippetEditorDialog(
            boards = state.pinboards,
            initialBoardId = clip.pinboardId,
            initialClip = clip,
            onDismiss = { editingClip = null },
            onSave = { _, title, text, keyword ->
                scope.launch {
                    FerryRepository.updateQuickClip(clip.id, title, text, keyword)
                        .onSuccess {
                            editingClip = null
                            onToast("已更新片段")
                        }
                        .onFailure { onToast("更新失败: ${it.message}") }
                }
            },
        )
    }

    // --- Dialog: Move / Pin to Board ---
    movingClip?.let { clip ->
        AlertDialog(
            onDismissRequest = { movingClip = null },
            title = { Text(if (clip.pinboardId.isBlank()) "固定到分组" else "移动到分组") },
            text = {
                if (state.pinboards.isEmpty()) {
                    Text("当前还没有分组，请先创建一个分组。", style = MaterialTheme.typography.bodySmall)
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        state.pinboards.forEach { b ->
                            Surface(
                                shape = RoundedCornerShape(10.dp),
                                color = if (b.id == clip.pinboardId) {
                                    MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.55f)
                                } else {
                                    MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f)
                                },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        scope.launch {
                                            FerryRepository.pinQuickClip(clip.id, b.id)
                                                .onSuccess {
                                                    movingClip = null
                                                    onToast("已归入「${b.name}」")
                                                }
                                                .onFailure { onToast("操作失败: ${it.message}") }
                                        }
                                    },
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(10.dp)
                                            .clip(CircleShape)
                                            .background(pinboardColorFor(b.color)),
                                    )
                                    Text(b.name, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
                                    if (b.id == clip.pinboardId) {
                                        Icon(Icons.Rounded.Check, null, modifier = Modifier.size(16.dp), tint = MaterialTheme.colorScheme.primary)
                                    }
                                }
                            }
                        }
                    }
                }
            },
            confirmButton = {
                TextButton(onClick = { movingClip = null }) { Text("关闭") }
            },
        )
    }

    // --- Fullscreen Image Preview ---
    previewImageId?.let { imgId ->
        QuickImagePreviewDialog(
            imageId = imgId,
            onDismiss = { previewImageId = null },
            onCopyImage = {
                if (FerryRepository.copyQuickImageToClipboard(imgId)) {
                    onToast("已复制图片到剪贴板")
                } else {
                    onToast("未找到本地缓存图片")
                }
            },
        )
    }
}

/**
 * Ultra-compact Pinboards content embedded inside QuickChatActivity floating overlay.
 * Single tap on any card copies immediately and closes the overlay; right send icon posts directly to active chat group.
 */
@Composable
fun QuickPinboardsOverlayContent(
    state: FerryUiState,
    activeChatGroupId: String,
    activeChatGroupName: String,
    onCopiedAndDismiss: (String) -> Unit,
    onToast: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val haptics = LocalHapticFeedback.current
    var selectedBoard by remember { mutableStateOf(BOARD_FILTER_ALL) }
    var query by remember { mutableStateOf("") }

    val boardMap = remember(state.pinboards) { state.pinboards.associateBy { it.id } }
    val items = remember(state.quickPinned, state.quickHistory, selectedBoard, query) {
        val base = when (selectedBoard) {
            BOARD_FILTER_ALL -> state.quickPinned
            BOARD_FILTER_HISTORY -> state.quickHistory
            else -> state.quickPinned.filter { it.pinboardId == selectedBoard }
        }
        val tokens = query.trim().lowercase().split(Regex("\\s+")).filter { it.isNotEmpty() }
        if (tokens.isEmpty()) base else base.filter { it.matchesSearchTokens(tokens) }
    }

    Column(
        modifier = Modifier.fillMaxSize(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        CompactSearchBox(
            query = query,
            placeholder = "搜收藏板 / 触发词，点卡片即复制...",
            onQueryChange = { query = it },
            modifier = Modifier.fillMaxWidth(),
        )

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            BoardFilterPill(
                label = "全部",
                dotColor = null,
                selected = selectedBoard == BOARD_FILTER_ALL,
                onClick = { selectedBoard = BOARD_FILTER_ALL },
            )
            state.pinboards.forEach { b ->
                BoardFilterPill(
                    label = b.name,
                    dotColor = pinboardColorFor(b.color),
                    selected = selectedBoard == b.id,
                    onClick = { selectedBoard = b.id },
                )
            }
            BoardFilterPill(
                label = "历史",
                dotColor = null,
                isHistory = true,
                selected = selectedBoard == BOARD_FILTER_HISTORY,
                onClick = { selectedBoard = BOARD_FILTER_HISTORY },
            )
        }

        if (items.isEmpty()) {
            Box(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = if (query.isNotBlank()) "未找到匹配卡片" else "暂无收藏片段，可在主界面「互联 → 收藏板」新增或云同步",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        } else {
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                items(items, key = { it.id }) { clip ->
                    val accent = pinboardColorFor(boardMap[clip.pinboardId]?.color)
                    Surface(
                        shape = RoundedCornerShape(13.dp),
                        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.52f),
                        border = BorderStroke(0.6.dp, MaterialTheme.colorScheme.outlineVariant),
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                val ok = copyClipSilent(clip)
                                if (ok) {
                                    onCopiedAndDismiss("已复制「${clip.displayHeadline()}」")
                                } else {
                                    onToast("该卡片暂无可复制内容")
                                }
                            },
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .width(3.dp)
                                    .height(34.dp)
                                    .clip(RoundedCornerShape(2.dp))
                                    .background(if (clip.pinboardId.isNotBlank()) accent else MaterialTheme.colorScheme.outline),
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Text(
                                        text = clip.displayHeadline(),
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f, fill = false),
                                    )
                                    if (clip.keyword.isNotBlank()) {
                                        KeywordBadge(clip.keyword)
                                    }
                                }
                                if (clip.kind == "image") {
                                    Text(
                                        text = if (clip.width > 0 && clip.height > 0) "图片 ${clip.width}×${clip.height}" else "图片卡片",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                    )
                                } else if (clip.text.isNotBlank() && clip.title.isNotBlank()) {
                                    Text(
                                        text = clip.text.replace('\n', ' '),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            if (clip.text.isNotBlank()) {
                                IconButton(
                                    onClick = {
                                        val expanded = TextExpandEngine.expandVariables(clip.text) {
                                            FerryRepository.readAndroidClipboard()
                                        }
                                        scope.launch {
                                            FerryRepository.sendChatMessage(
                                                groupId = activeChatGroupId,
                                                text = expanded,
                                                syncClipboard = activeChatGroupId != "nearby",
                                            ).onSuccess {
                                                onToast("已发送到「$activeChatGroupName」")
                                            }.onFailure {
                                                onToast(it.message ?: "发送失败")
                                            }
                                        }
                                    },
                                    modifier = Modifier.size(32.dp),
                                ) {
                                    Icon(
                                        Icons.AutoMirrored.Rounded.Send,
                                        contentDescription = "发送到 $activeChatGroupName",
                                        tint = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.size(16.dp),
                                    )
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
private fun PinboardClipCard(
    clip: QuickClipEntry,
    board: PinboardEntry?,
    onCopy: () -> Unit,
    onSendToGroup: () -> Unit,
    onEdit: () -> Unit,
    onMoveBoard: () -> Unit,
    onDelete: () -> Unit,
    onPreviewImage: (String) -> Unit,
) {
    var menuExpanded by remember { mutableStateOf(false) }
    val accentColor = if (board != null) pinboardColorFor(board.color) else MaterialTheme.colorScheme.outline
    val timeLabel = remember(clip.createdAt) { formatClipTime(clip.createdAt) }

    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surface,
        border = BorderStroke(0.7.dp, MaterialTheme.colorScheme.outlineVariant),
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onCopy() },
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(IntrinsicSize.Min),
        ) {
            // Colored left strip spanning full card height
            Box(
                modifier = Modifier
                    .width(4.dp)
                    .fillMaxHeight()
                    .background(accentColor),
            )

            Column(
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                // Header: Title / Kind + Keyword Badge + Board Name + Time
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    if (clip.kind == "link") {
                        Icon(Icons.Rounded.Link, null, modifier = Modifier.size(14.dp), tint = MaterialTheme.colorScheme.primary)
                    } else if (clip.kind == "image") {
                        Icon(Icons.Rounded.Image, null, modifier = Modifier.size(14.dp), tint = accentColor)
                    }

                    Text(
                        text = clip.title.ifBlank {
                            when (clip.kind) {
                                "link" -> "网页链接"
                                "image" -> "图片片段"
                                "file" -> clip.fileName.ifBlank { "文件" }
                                else -> "文本片段"
                            }
                        },
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )

                    if (clip.keyword.isNotBlank()) {
                        KeywordBadge(clip.keyword)
                    }

                    Spacer(Modifier.weight(1f))

                    if (timeLabel.isNotBlank()) {
                        Text(
                            text = timeLabel,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }

                // Body: Image Thumbnail OR Text/Link Content
                if (clip.kind == "image" && clip.imageId.isNotBlank()) {
                    val bmp by produceState<Bitmap?>(initialValue = null, key1 = clip.imageId) {
                        value = withContext(Dispatchers.IO) {
                            val path = FerryRepository.quickImagePath(clip.imageId)
                            decodeSampledBitmap(path, reqWidth = 640, reqHeight = 360)
                        }
                    }
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 76.dp, max = 148.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f))
                            .clickable { onPreviewImage(clip.imageId) },
                        contentAlignment = Alignment.Center,
                    ) {
                        if (bmp != null) {
                            Image(
                                bitmap = bmp!!.asImageBitmap(),
                                contentDescription = "收藏图片",
                                contentScale = ContentScale.Fit,
                                modifier = Modifier.fillMaxSize().padding(4.dp),
                            )
                        } else {
                            Text(
                                text = "本地图片未缓存",
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        if (clip.width > 0 && clip.height > 0) {
                            Surface(
                                shape = RoundedCornerShape(6.dp),
                                color = Color.Black.copy(alpha = 0.62f),
                                modifier = Modifier
                                    .align(Alignment.BottomEnd)
                                    .padding(6.dp),
                            ) {
                                Text(
                                    text = "${clip.width}×${clip.height}",
                                    style = MaterialTheme.typography.labelSmall,
                                    fontFamily = FontFamily.Monospace,
                                    color = Color.White,
                                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                )
                            }
                        }
                    }
                } else {
                    val bodyText = clip.text.ifBlank { clip.fileName }
                    if (bodyText.isNotBlank()) {
                        Text(
                            text = bodyText,
                            style = MaterialTheme.typography.bodySmall,
                            color = if (clip.kind == "link") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.88f),
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }

                // Bottom Meta & Actions
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    val metaParts = buildList {
                        board?.name?.takeIf { it.isNotBlank() }?.let { add(it) }
                        clip.sourceDevice.takeIf { it.isNotBlank() }?.let { add(it) }
                        if (clip.kind != "image" && clip.charCount > 0) add("${clip.charCount} 字")
                    }
                    Text(
                        text = metaParts.joinToString(" · "),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )

                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Surface(
                            shape = RoundedCornerShape(8.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.7f),
                            modifier = Modifier.clickable { onCopy() },
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(3.dp),
                            ) {
                                Icon(Icons.Rounded.ContentCopy, null, modifier = Modifier.size(13.dp))
                                Text("复制", style = MaterialTheme.typography.labelSmall)
                            }
                        }

                        if (clip.text.isNotBlank()) {
                            Surface(
                                shape = RoundedCornerShape(8.dp),
                                color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.65f),
                                modifier = Modifier.clickable { onSendToGroup() },
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(3.dp),
                                ) {
                                    Icon(
                                        Icons.AutoMirrored.Rounded.Send,
                                        null,
                                        modifier = Modifier.size(12.dp),
                                        tint = MaterialTheme.colorScheme.primary,
                                    )
                                    Text(
                                        "发群聊",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.primary,
                                        fontWeight = FontWeight.Medium,
                                    )
                                }
                            }
                        }

                        Box {
                            IconButton(
                                onClick = { menuExpanded = true },
                                modifier = Modifier.size(28.dp),
                            ) {
                                Icon(
                                    Icons.Rounded.MoreVert,
                                    contentDescription = "更多",
                                    modifier = Modifier.size(16.dp),
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            DropdownMenu(
                                expanded = menuExpanded,
                                onDismissRequest = { menuExpanded = false },
                            ) {
                                if (clip.kind != "image") {
                                    DropdownMenuItem(
                                        text = { Text("编辑标题 / 触发词") },
                                        leadingIcon = { Icon(Icons.Rounded.Edit, null, modifier = Modifier.size(18.dp)) },
                                        onClick = {
                                            menuExpanded = false
                                            onEdit()
                                        },
                                    )
                                }
                                DropdownMenuItem(
                                    text = { Text(if (clip.pinboardId.isBlank()) "固定到分组" else "移动到分组") },
                                    leadingIcon = { Icon(Icons.AutoMirrored.Rounded.DriveFileMove, null, modifier = Modifier.size(18.dp)) },
                                    onClick = {
                                        menuExpanded = false
                                        onMoveBoard()
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text("删除", color = FerryRed) },
                                    leadingIcon = { Icon(Icons.Rounded.DeleteOutline, null, tint = FerryRed, modifier = Modifier.size(18.dp)) },
                                    onClick = {
                                        menuExpanded = false
                                        onDelete()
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

@Composable
private fun KeywordBadge(keyword: String) {
    Surface(
        shape = RoundedCornerShape(6.dp),
        color = MaterialTheme.colorScheme.primary.copy(alpha = 0.12f),
        border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.35f)),
    ) {
        Text(
            text = keyword,
            style = MaterialTheme.typography.labelSmall,
            fontFamily = FontFamily.Monospace,
            fontWeight = FontWeight.SemiBold,
            color = MaterialTheme.colorScheme.primary,
            maxLines = 1,
            modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
        )
    }
}

@Composable
private fun CompactSearchBox(
    query: String,
    placeholder: String,
    onQueryChange: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.65f),
        border = BorderStroke(0.6.dp, MaterialTheme.colorScheme.outlineVariant),
        modifier = modifier.height(38.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxSize().padding(horizontal = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                Icons.Rounded.Search,
                contentDescription = null,
                modifier = Modifier.size(16.dp),
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                if (query.isEmpty()) {
                    Text(
                        text = placeholder,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.72f),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = query,
                    onValueChange = onQueryChange,
                    singleLine = true,
                    textStyle = MaterialTheme.typography.bodySmall.copy(color = MaterialTheme.colorScheme.onSurface),
                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (query.isNotEmpty()) {
                Icon(
                    Icons.Rounded.Close,
                    contentDescription = "清空",
                    modifier = Modifier
                        .size(16.dp)
                        .clickable { onQueryChange("") },
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun BoardFilterPill(
    label: String,
    dotColor: Color?,
    selected: Boolean,
    isHistory: Boolean = false,
    onClick: () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(10.dp),
        color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.7f),
        modifier = Modifier.clickable(onClick = onClick),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            if (dotColor != null) {
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(if (selected) Color.White else dotColor),
                )
            } else if (isHistory) {
                Icon(
                    Icons.Rounded.History,
                    contentDescription = null,
                    modifier = Modifier.size(12.dp),
                    tint = if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                color = if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SendClipToGroupSheet(
    state: FerryUiState,
    clip: QuickClipEntry,
    onDismiss: () -> Unit,
    onSent: (String) -> Unit,
    onError: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var busyGroupId by remember { mutableStateOf("") }

    val groups = remember(state.localGroups) {
        buildList {
            val personal = state.localGroups.firstOrNull { it.id == "personal" }
            add("personal" to (personal?.name?.ifBlank { "我的设备" } ?: "我的设备"))
            state.localGroups
                .filterNot { it.id == "personal" || it.id == "nearby" }
                .forEach { add(it.id to it.name) }
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text("发送片段到局域网群聊", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
            Text(
                text = clip.text.replace('\n', ' '),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            HorizontalDivider()
            groups.forEach { (gid, name) ->
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(enabled = busyGroupId.isEmpty()) {
                            busyGroupId = gid
                            val expanded = TextExpandEngine.expandVariables(clip.text) {
                                FerryRepository.readAndroidClipboard()
                            }
                            scope.launch {
                                FerryRepository.sendChatMessage(gid, expanded, syncClipboard = gid != "nearby")
                                    .onSuccess { onSent(name) }
                                    .onFailure {
                                        busyGroupId = ""
                                        onError(it.message ?: "发送失败")
                                    }
                            }
                        },
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(Icons.Rounded.Groups, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                        Text(name, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, modifier = Modifier.weight(1f))
                        Text(
                            text = if (busyGroupId == gid) "发送中..." else "发送",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.primary,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }
            Spacer(Modifier.height(12.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TextExpandGuideSheet(
    enabled: Boolean,
    ruleCount: Int,
    onDismiss: () -> Unit,
    onRefreshStatus: () -> Unit,
) {
    val context = LocalContext.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var sandboxText by remember { mutableStateOf("") }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 18.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Icon(
                        Icons.Rounded.Bolt,
                        null,
                        tint = if (enabled) FerryGreen else FerryAmberDeep,
                        modifier = Modifier.size(22.dp),
                    )
                    Column {
                        Text("轻量打字展开 (Texpand 风格)", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                        Text(
                            text = if (enabled) "无障碍服务已开启 · 已加载 $ruleCount 条触发词" else "未开启无障碍服务 · 已配置 $ruleCount 条触发词",
                            style = MaterialTheme.typography.labelSmall,
                            color = if (enabled) FerryGreen else MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }

            Surface(
                shape = RoundedCornerShape(12.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth().padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Text("工作原理与隐私保护", style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
                    Text(
                        text = "• 在任意输入法中敲出触发词（推荐 ; 或 / 开头，如 ;mail）自动原位展开\n" +
                            "• 支持动态变量：{{date}}（今日日期）、{{time}}（当前时间）、{{clipboard}}（当前剪贴板）\n" +
                            "• 自动跳过所有密码输入框，不联网、不上传任何打字记录",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }

            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                Button(
                    onClick = {
                        TextExpandEngine.openAccessibilitySettings(context)
                        onRefreshStatus()
                    },
                    modifier = Modifier.weight(1f),
                ) {
                    Icon(Icons.Rounded.Settings, null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(4.dp))
                    Text(if (enabled) "管理无障碍服务" else "去开启无障碍")
                }
                OutlinedButton(
                    onClick = { TextExpandEngine.openAppDetailsSettings(context) },
                ) {
                    Text("允许受限设置")
                }
            }

            Text(
                text = "Android 13+ 侧载提示：如无障碍开关呈灰色，先点右侧「允许受限设置」→ 右上角更多菜单开启「允许受限设置」后再返回开启。",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            // Instant local test sandbox (works even before Accessibility is enabled!)
            OutlinedTextField(
                value = sandboxText,
                onValueChange = { raw ->
                    val match = TextExpandEngine.matchSuffix(raw)
                    if (match != null) {
                        val expanded = TextExpandEngine.expandVariables(match.rule.template) {
                            FerryRepository.readAndroidClipboard()
                        }
                        sandboxText = raw.substring(0, match.startIndex) + expanded
                    } else {
                        sandboxText = raw
                    }
                },
                label = { Text("站内试打测试框（实时体验触发词展开）") },
                placeholder = {
                    val sampleKw = TextExpandEngine.currentRules().firstOrNull()?.keyword ?: ";mail"
                    Text("试试输入 $sampleKw")
                },
                singleLine = false,
                maxLines = 3,
                modifier = Modifier.fillMaxWidth(),
            )

            Spacer(Modifier.height(10.dp))
        }
    }
}

@Composable
private fun PinboardEditorDialog(
    initialBoard: PinboardEntry?,
    onDismiss: () -> Unit,
    onSave: (name: String, color: String) -> Unit,
    onDelete: (() -> Unit)?,
) {
    var name by remember { mutableStateOf(initialBoard?.name.orEmpty()) }
    var colorId by remember { mutableStateOf(initialBoard?.color ?: "blue") }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (initialBoard == null) "新建收藏分组" else "编辑收藏分组") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text("分组名称") },
                    placeholder = { Text("如：工作常用 / 指令 / 话术") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("标识颜色", style = MaterialTheme.typography.labelMedium)
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        PINBOARD_COLORS.forEach { c ->
                            val selected = colorId == c.id
                            Box(
                                modifier = Modifier
                                    .size(28.dp)
                                    .clip(CircleShape)
                                    .background(c.color)
                                    .clickable { colorId = c.id },
                                contentAlignment = Alignment.Center,
                            ) {
                                if (selected) {
                                    Icon(Icons.Rounded.Check, null, tint = Color.White, modifier = Modifier.size(16.dp))
                                }
                            }
                        }
                    }
                }
            }
        },
        dismissButton = {
            Row {
                if (onDelete != null) {
                    TextButton(onClick = onDelete) {
                        Text("删除分组", color = FerryRed)
                    }
                }
                TextButton(onClick = onDismiss) { Text("取消") }
            }
        },
        confirmButton = {
            Button(
                enabled = name.trim().isNotEmpty(),
                onClick = { onSave(name.trim(), colorId) },
            ) {
                Text("保存")
            }
        },
    )
}

@Composable
private fun SnippetEditorDialog(
    boards: List<PinboardEntry>,
    initialBoardId: String,
    initialClip: QuickClipEntry?,
    onDismiss: () -> Unit,
    onSave: (boardId: String, title: String, text: String, keyword: String) -> Unit,
) {
    var boardId by remember { mutableStateOf(initialBoardId) }
    var title by remember { mutableStateOf(initialClip?.title.orEmpty()) }
    var keyword by remember { mutableStateOf(initialClip?.keyword.orEmpty()) }
    var text by remember { mutableStateOf(initialClip?.text.orEmpty()) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (initialClip == null) "新建收藏片段" else "编辑片段") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (initialClip == null && boards.isNotEmpty()) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        boards.forEach { b ->
                            BoardFilterPill(
                                label = b.name,
                                dotColor = pinboardColorFor(b.color),
                                selected = boardId == b.id,
                                onClick = { boardId = b.id },
                            )
                        }
                    }
                }

                OutlinedTextField(
                    value = title,
                    onValueChange = { title = it },
                    label = { Text("标题（可选）") },
                    placeholder = { Text("如：公司邮箱 / 常用命令") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )

                OutlinedTextField(
                    value = keyword,
                    onValueChange = { keyword = it.replace("\n", "").take(32) },
                    label = { Text("打字展开触发词（可选）") },
                    placeholder = { Text("如 ;mail 或 /ip（推荐符号开头）") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )

                OutlinedTextField(
                    value = text,
                    onValueChange = { text = it },
                    label = { Text("片段内容") },
                    placeholder = { Text("输入常用文本、链接或带变量模板...") },
                    minLines = 3,
                    maxLines = 6,
                    modifier = Modifier.fillMaxWidth(),
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("插入变量:", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    listOf("{{date}}" to "日期", "{{time}}" to "时间", "{{clipboard}}" to "剪贴板").forEach { (token, label) ->
                        Surface(
                            shape = RoundedCornerShape(7.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            modifier = Modifier.clickable { text += token },
                        ) {
                            Text(
                                text = "+$label",
                                style = MaterialTheme.typography.labelSmall,
                                modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp),
                            )
                        }
                    }
                }
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消") }
        },
        confirmButton = {
            Button(
                enabled = text.isNotBlank(),
                onClick = { onSave(boardId, title.trim(), text, keyword.trim()) },
            ) {
                Text("保存")
            }
        },
    )
}

@Composable
private fun QuickImagePreviewDialog(
    imageId: String,
    onDismiss: () -> Unit,
    onCopyImage: () -> Unit,
) {
    val bmp by produceState<Bitmap?>(initialValue = null, key1 = imageId) {
        value = withContext(Dispatchers.IO) {
            val path = FerryRepository.quickImagePath(imageId)
            decodeSampledBitmap(path, reqWidth = 1440, reqHeight = 1440)
        }
    }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Color.Black.copy(alpha = 0.9f))
                .clickable { onDismiss() },
        ) {
            if (bmp != null) {
                Image(
                    bitmap = bmp!!.asImageBitmap(),
                    contentDescription = "图片预览",
                    contentScale = ContentScale.Fit,
                    modifier = Modifier.fillMaxSize().padding(18.dp),
                )
            }
            Row(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .navigationBarsPadding()
                    .padding(bottom = 24.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                FilledTonalButton(onClick = onCopyImage) {
                    Icon(Icons.Rounded.ContentCopy, null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(4.dp))
                    Text("复制图片")
                }
                OutlinedButton(onClick = onDismiss) {
                    Text("关闭", color = Color.White)
                }
            }
        }
    }
}

private fun QuickClipEntry.matchesSearchTokens(tokens: List<String>): Boolean {
    val haystack = listOf(title, text, keyword, fileName, sourceApp, sourceDevice)
        .joinToString("\n")
        .lowercase()
    return tokens.all { haystack.contains(it) }
}

private fun QuickClipEntry.displayHeadline(): String {
    if (title.isNotBlank()) return title
    if (kind == "image") return "图片卡片"
    if (kind == "file") return fileName.ifBlank { "文件" }
    return text.replace('\n', ' ').trim().take(28).ifBlank { "空白片段" }
}

private fun copyClipSilent(clip: QuickClipEntry): Boolean {
    if (clip.kind == "image" && clip.imageId.isNotBlank()) {
        return FerryRepository.copyQuickImageToClipboard(clip.imageId)
    }
    val raw = clip.text.ifBlank { clip.fileName }
    if (raw.isBlank()) return false
    val expanded = TextExpandEngine.expandVariables(raw) {
        FerryRepository.readAndroidClipboard()
    }
    FerryRepository.copyToAndroidClipboard(expanded)
    return true
}

private fun copyClipToAndroid(clip: QuickClipEntry, onToast: (String) -> Unit) {
    if (copyClipSilent(clip)) {
        onToast(if (clip.kind == "image") "已复制图片到剪贴板" else "已复制到剪贴板")
    } else {
        onToast("暂无可复制内容")
    }
}

private fun formatClipTime(ts: Long): String {
    if (ts <= 0L) return ""
    val diff = System.currentTimeMillis() - ts
    return when {
        diff < 60_000L -> "刚刚"
        diff < 3_600_000L -> "${diff / 60_000L}分钟前"
        diff < 86_400_000L -> SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(ts))
        else -> SimpleDateFormat("MM-dd", Locale.getDefault()).format(Date(ts))
    }
}

private fun decodeSampledBitmap(path: String, reqWidth: Int, reqHeight: Int): Bitmap? {
    if (path.isBlank()) return null
    val f = File(path)
    if (!f.exists()) return null
    return runCatching {
        val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(path, opts)
        var inSampleSize = 1
        if (opts.outHeight > reqHeight || opts.outWidth > reqWidth) {
            val halfH = opts.outHeight / 2
            val halfW = opts.outWidth / 2
            while ((halfH / inSampleSize) >= reqHeight && (halfW / inSampleSize) >= reqWidth) {
                inSampleSize *= 2
            }
        }
        val decodeOpts = BitmapFactory.Options().apply { this.inSampleSize = inSampleSize }
        BitmapFactory.decodeFile(path, decodeOpts)
    }.getOrNull()
}
