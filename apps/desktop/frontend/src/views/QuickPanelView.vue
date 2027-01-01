<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  Search, X, Plus, Image as ImageIcon, FileText, Link2, File as FileIcon,
  Trash2, Pin, Copy, CornerDownLeft, Check, Pencil, ShieldAlert, Clock, Filter,
} from 'lucide-vue-next'
import { api, apiURL, fmtBytes, initApiOrigin } from '../api/ferry'

interface Pinboard {
  id: string
  name: string
  color: string
  order: number
  shared_group_id?: string
  created_at: number
}

interface QuickClipItem {
  id: string
  kind: 'text' | 'link' | 'image' | 'file'
  title?: string
  text?: string
  char_count?: number
  image_id?: string
  width?: number
  height?: number
  file_name?: string
  file_path?: string
  file_size?: number
  source_app?: string
  source_bundle_id?: string
  source_icon_id?: string
  source_device?: string
  group_id?: string
  pinboard_id?: string
  created_at: number
}

interface SourceAppInfo {
  name: string
  icon_id?: string
  count: number
}

const BOARD_COLORS: Array<{ id: string; hex: string; label: string }> = [
  { id: 'red', hex: '#EF4444', label: '红' },
  { id: 'orange', hex: '#F97316', label: '橙' },
  { id: 'yellow', hex: '#EAB308', label: '黄' },
  { id: 'green', hex: '#22C55E', label: '绿' },
  { id: 'blue', hex: '#3B82F6', label: '蓝' },
  { id: 'purple', hex: '#A855F7', label: '紫' },
  { id: 'pink', hex: '#EC4899', label: '粉' },
  { id: 'gray', hex: '#64748B', label: '灰' },
]

function colorHex(id?: string): string {
  return BOARD_COLORS.find(c => c.id === id)?.hex || '#3B82F6'
}

// State
const boards = ref<Pinboard[]>([])
const history = ref<QuickClipItem[]>([])
const pinned = ref<QuickClipItem[]>([])
const sourceApps = ref<SourceAppInfo[]>([])
const activeTab = ref<string>('clipboard') // 'clipboard' | board.id
const selectedIdx = ref(0)

// Search & Filter
const searchOpen = ref(false)
const searchQuery = ref('')
const filterKind = ref<'all' | 'image' | 'text' | 'link' | 'file'>('all')
const filterApp = ref<string>('')
const filterTime = ref<'all' | 'today' | '7d'>('all')
const searchInputRef = ref<HTMLInputElement | null>(null)
const stripRef = ref<HTMLElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)

// Native Meta (macOS WKWebView messageHandler)
const accessibilityTrusted = ref(true)
const hotkeyLabel = ref('⇧⌘V')
const nowTick = ref(Date.now())
const toastMsg = ref('')
let toastTimer: number | null = null

// Inline rename for pinboards
const renamingBoardId = ref<string | null>(null)
const renameDraft = ref('')
const renameInputRef = ref<HTMLInputElement | null>(null)

// Drag & Drop state
const draggingItemId = ref<string | null>(null)
const dragOverBoardId = ref<string | null>(null)

// Context Menus
const boardMenu = ref<{ x: number; y: number; board: Pinboard } | null>(null)
const cardMenu = ref<{ x: number; y: number; item: QuickClipItem } | null>(null)

// Edit / Add snippet modal
const editModal = ref<{
  mode: 'edit' | 'create'
  itemId?: string
  boardId?: string
  title: string
  text: string
} | null>(null)

function showToast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 1800)
}

function postNative(payload: Record<string, any>): boolean {
  const w = window as any
  if (w.webkit?.messageHandlers?.ferryQuick?.postMessage) {
    w.webkit.messageHandlers.ferryQuick.postMessage(payload)
    return true
  }
  return false
}

const activeBoard = computed<Pinboard | null>(() => {
  if (activeTab.value === 'clipboard') return null
  return boards.value.find(b => b.id === activeTab.value) || null
})

const hasActiveFilter = computed(() =>
  searchQuery.value.trim() !== '' ||
  filterKind.value !== 'all' ||
  filterApp.value !== '' ||
  filterTime.value !== 'all'
)

const visibleItems = computed<QuickClipItem[]>(() => {
  const base = activeTab.value === 'clipboard'
    ? history.value
    : pinned.value.filter(it => it.pinboard_id === activeTab.value)

  const kw = searchQuery.value.trim().toLowerCase()
  const now = nowTick.value
  const startOfToday = new Date(now)
  startOfToday.setHours(0, 0, 0, 0)
  const todayMs = startOfToday.getTime()
  const weekMs = now - 7 * 24 * 3600 * 1000

  return base.filter(it => {
    if (filterKind.value !== 'all' && it.kind !== filterKind.value) return false
    if (filterApp.value) {
      const src = (it.source_app || it.source_device || '').trim()
      if (src !== filterApp.value) return false
    }
    if (filterTime.value === 'today' && it.created_at < todayMs) return false
    if (filterTime.value === '7d' && it.created_at < weekMs) return false
    if (kw) {
      const hay = [it.title, it.text, it.file_name, it.file_path, it.source_app, it.source_device]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

watch(visibleItems, (list) => {
  if (selectedIdx.value >= list.length) {
    selectedIdx.value = Math.max(0, list.length - 1)
  }
})

watch(activeTab, () => {
  selectedIdx.value = 0
  nextTick(() => {
    if (stripRef.value) stripRef.value.scrollLeft = 0
  })
})

async function loadState() {
  try {
    const snap = await api<{
      boards: Pinboard[]
      history: QuickClipItem[]
      pinned: QuickClipItem[]
      source_apps: SourceAppInfo[]
    }>('/api/connect/quick/state')
    boards.value = snap.boards || []
    history.value = snap.history || []
    pinned.value = snap.pinned || []
    sourceApps.value = snap.source_apps || []
    if (activeTab.value !== 'clipboard' && !boards.value.some(b => b.id === activeTab.value)) {
      activeTab.value = 'clipboard'
    }
    nowTick.value = Date.now()
  } catch {}
}

function formatRelTime(ts: number): string {
  if (!ts) return ''
  const diff = Math.max(0, Math.floor((nowTick.value - ts) / 1000))
  if (diff < 15) return '刚刚'
  if (diff < 60) return `${diff} 秒前`
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  const d = new Date(ts)
  return `${d.getMonth() + 1}/${d.getDate()} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function kindLabel(kind: string): string {
  switch (kind) {
    case 'image': return '图片'
    case 'link': return '链接'
    case 'file': return '文件'
    default: return '文本'
  }
}

function extractDomain(raw?: string): string {
  if (!raw) return ''
  try {
    return new URL(raw.trim()).hostname
  } catch {
    return ''
  }
}

function imageSrc(id?: string): string {
  if (!id) return ''
  return apiURL(`/api/connect/quick/images/${encodeURIComponent(id)}`)
}

function iconSrc(id?: string): string {
  if (!id) return ''
  return apiURL(`/api/connect/quick/icons/${encodeURIComponent(id)}`)
}

function cardHeaderColor(item: QuickClipItem): string {
  if (activeBoard.value) return colorHex(activeBoard.value.color)
  switch (item.kind) {
    case 'image': return '#0284C7'
    case 'link': return '#2563EB'
    case 'file': return '#0D9488'
    default: return '#2563EB'
  }
}

async function triggerCardAction(item: QuickClipItem, mode: 'paste' | 'copy') {
  const payload = {
    action: mode,
    kind: item.kind,
    text: item.text || '',
    imageUrl: item.image_id ? imageSrc(item.image_id) : '',
    filePath: item.file_path || '',
  }
  if (postNative(payload)) {
    return
  }
  // Browser preview fallback
  if (item.text) {
    try {
      await navigator.clipboard.writeText(item.text)
      showToast(mode === 'paste' ? '已写入剪贴板（桌面端将自动粘贴）' : '已复制')
    } catch {
      showToast('复制失败')
    }
  }
}

function closeMenus() {
  boardMenu.value = null
  cardMenu.value = null
}

function toggleSearch(force?: boolean) {
  const next = typeof force === 'boolean' ? force : !searchOpen.value
  searchOpen.value = next
  if (next) {
    nextTick(() => searchInputRef.value?.focus())
  } else {
    resetFilters()
  }
}

function resetFilters() {
  searchQuery.value = ''
  filterKind.value = 'all'
  filterApp.value = ''
  filterTime.value = 'all'
}

async function createBoardInline() {
  closeMenus()
  try {
    const res = await api<{ board: Pinboard }>('/api/connect/quick/boards', {
      method: 'POST',
      body: JSON.stringify({ name: '未命名' }),
    })
    await loadState()
    if (res.board?.id) {
      activeTab.value = res.board.id
      startRenameBoard(res.board)
    }
  } catch (e: any) {
    showToast(e.message || '创建失败')
  }
}

function startRenameBoard(board: Pinboard) {
  closeMenus()
  renamingBoardId.value = board.id
  renameDraft.value = board.name
  nextTick(() => {
    renameInputRef.value?.focus()
    renameInputRef.value?.select()
  })
}

async function commitRenameBoard() {
  const id = renamingBoardId.value
  if (!id) return
  const name = renameDraft.value.trim()
  renamingBoardId.value = null
  if (!name) return
  try {
    await api(`/api/connect/quick/boards/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ name }),
    })
    await loadState()
  } catch (e: any) {
    showToast(e.message || '重命名失败')
  }
}

async function changeBoardColor(board: Pinboard, color: string) {
  closeMenus()
  try {
    await api(`/api/connect/quick/boards/${encodeURIComponent(board.id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ color }),
    })
    await loadState()
  } catch (e: any) {
    showToast(e.message || '改色失败')
  }
}

async function deleteBoard(board: Pinboard) {
  closeMenus()
  try {
    await api(`/api/connect/quick/boards/${encodeURIComponent(board.id)}`, { method: 'DELETE' })
    if (activeTab.value === board.id) activeTab.value = 'clipboard'
    await loadState()
    showToast(`已删除「${board.name}」`)
  } catch (e: any) {
    showToast(e.message || '删除失败')
  }
}

async function pinItemToBoard(item: QuickClipItem, boardId: string) {
  closeMenus()
  try {
    await api(`/api/connect/quick/items/${encodeURIComponent(item.id)}/pin`, {
      method: 'POST',
      body: JSON.stringify({ board_id: boardId }),
    })
    await loadState()
    const bName = boards.value.find(b => b.id === boardId)?.name || '分组'
    showToast(`已固定到「${bName}」`)
  } catch (e: any) {
    showToast(e.message || '固定失败')
  }
}

async function deleteItem(item: QuickClipItem) {
  closeMenus()
  try {
    await api(`/api/connect/quick/items/${encodeURIComponent(item.id)}`, { method: 'DELETE' })
    await loadState()
  } catch (e: any) {
    showToast(e.message || '删除失败')
  }
}

async function clearHistory() {
  try {
    await api('/api/connect/quick/history', { method: 'DELETE' })
    await loadState()
    showToast('已清空实时剪贴板历史')
  } catch (e: any) {
    showToast(e.message || '清空失败')
  }
}

function openEditModal(item: QuickClipItem) {
  closeMenus()
  editModal.value = {
    mode: 'edit',
    itemId: item.id,
    title: item.title || '',
    text: item.text || '',
  }
}

function openCreateSnippetModal() {
  if (!activeBoard.value) return
  closeMenus()
  editModal.value = {
    mode: 'create',
    boardId: activeBoard.value.id,
    title: '',
    text: '',
  }
}

async function saveEditModal() {
  const m = editModal.value
  if (!m) return
  try {
    if (m.mode === 'create' && m.boardId) {
      if (!m.text.trim()) return showToast('请输入片段内容')
      await api('/api/connect/quick/ingest', {
        method: 'POST',
        body: JSON.stringify({
          pinboard_id: m.boardId,
          title: m.title.trim(),
          text: m.text,
        }),
      })
    } else if (m.mode === 'edit' && m.itemId) {
      await api(`/api/connect/quick/items/${encodeURIComponent(m.itemId)}`, {
        method: 'PATCH',
        body: JSON.stringify({ title: m.title.trim(), text: m.text }),
      })
    }
    editModal.value = null
    await loadState()
  } catch (e: any) {
    showToast(e.message || '保存失败')
  }
}

function onBoardContextMenu(e: MouseEvent, board: Pinboard) {
  e.preventDefault()
  cardMenu.value = null
  const x = Math.min(e.clientX, window.innerWidth - 210)
  const y = Math.min(e.clientY, window.innerHeight - 170)
  boardMenu.value = { x: Math.max(8, x), y: Math.max(8, y), board }
}

function onCardContextMenu(e: MouseEvent, item: QuickClipItem, idx: number) {
  e.preventDefault()
  selectedIdx.value = idx
  boardMenu.value = null
  const x = Math.min(e.clientX, window.innerWidth - 220)
  const y = Math.min(e.clientY, window.innerHeight - 230)
  cardMenu.value = { x: Math.max(8, x), y: Math.max(8, y), item }
}

function onDragStart(e: DragEvent, item: QuickClipItem) {
  draggingItemId.value = item.id
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'copy'
    e.dataTransfer.setData('text/plain', item.id)
  }
}

function onDragEnd() {
  draggingItemId.value = null
  dragOverBoardId.value = null
}

async function onDropOnBoard(e: DragEvent, board: Pinboard) {
  e.preventDefault()
  const itemId = draggingItemId.value || e.dataTransfer?.getData('text/plain')
  draggingItemId.value = null
  dragOverBoardId.value = null
  if (!itemId) return
  const item = [...history.value, ...pinned.value].find(x => x.id === itemId)
  if (item) await pinItemToBoard(item, board.id)
}

function onStripWheel(e: WheelEvent) {
  if (!stripRef.value) return
  if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
    stripRef.value.scrollLeft += e.deltaY
    e.preventDefault()
  }
}

function scrollSelectedIntoView() {
  nextTick(() => {
    const el = stripRef.value?.querySelector(`[data-card-idx="${selectedIdx.value}"]`) as HTMLElement | null
    el?.scrollIntoView({ behavior: 'smooth', inline: 'nearest', block: 'nearest' })
  })
}

function onKeyDown(e: KeyboardEvent) {
  if (editModal.value || renamingBoardId.value) {
    if (e.key === 'Escape') {
      editModal.value = null
      renamingBoardId.value = null
    }
    return
  }

  const target = e.target as HTMLElement | null
  const inInput = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT')

  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') {
    e.preventDefault()
    toggleSearch(true)
    return
  }

  if (e.key === 'Escape') {
    e.preventDefault()
    if (boardMenu.value || cardMenu.value) {
      closeMenus()
    } else if (searchOpen.value) {
      toggleSearch(false)
    } else {
      postNative({ action: 'hide' })
    }
    return
  }

  if (e.key === 'ArrowRight') {
    if (inInput && searchQuery.value.length > 0) return
    e.preventDefault()
    if (visibleItems.value.length > 0) {
      selectedIdx.value = Math.min(visibleItems.value.length - 1, selectedIdx.value + 1)
      scrollSelectedIntoView()
    }
    return
  }
  if (e.key === 'ArrowLeft') {
    if (inInput && searchQuery.value.length > 0) return
    e.preventDefault()
    if (visibleItems.value.length > 0) {
      selectedIdx.value = Math.max(0, selectedIdx.value - 1)
      scrollSelectedIntoView()
    }
    return
  }

  if (e.key === 'Enter') {
    const cur = visibleItems.value[selectedIdx.value]
    if (cur) {
      e.preventDefault()
      triggerCardAction(cur, 'paste')
    }
    return
  }

  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'c' && !inInput) {
    const cur = visibleItems.value[selectedIdx.value]
    if (cur) {
      e.preventDefault()
      triggerCardAction(cur, 'copy')
    }
    return
  }

  if ((e.key === 'Backspace' || e.key === 'Delete') && !inInput) {
    const cur = visibleItems.value[selectedIdx.value]
    if (cur) {
      e.preventDefault()
      deleteItem(cur)
    }
    return
  }

  // Direct type-to-search when not in an input
  if (!inInput && !e.metaKey && !e.ctrlKey && !e.altKey && e.key.length === 1) {
    searchOpen.value = true
    nextTick(() => searchInputRef.value?.focus())
  }
}

let tickTimer: number | null = null

onMounted(async () => {
  document.documentElement.classList.add('quick-panel-mode')
  document.body.classList.add('quick-panel-mode')
  await initApiOrigin()
  await loadState()

  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('click', closeMenus)

  const w = window as any
  w.__ferryQuickOnShow = async () => {
    closeMenus()
    editModal.value = null
    selectedIdx.value = 0
    await loadState()
    postNative({ action: 'getMeta' })
    nextTick(() => {
      if (stripRef.value) stripRef.value.scrollLeft = 0
      rootRef.value?.focus()
    })
  }
  w.__ferryQuickSetMeta = (trusted: boolean, hk: string) => {
    accessibilityTrusted.value = !!trusted
    if (hk) hotkeyLabel.value = hk
  }
  postNative({ action: 'getMeta' })
  tickTimer = window.setInterval(() => { nowTick.value = Date.now() }, 30000)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('click', closeMenus)
  if (tickTimer) clearInterval(tickTimer)
})
</script>

<template>
  <div ref="rootRef" class="qp-shell" tabindex="-1" @click="closeMenus">
    <!-- Top Bar: Search/Filter + Live Clipboard + Colored Pinboards + Add -->
    <header class="qp-topbar">
      <div class="qp-left">
        <button
          class="qp-icon-btn"
          :class="{ active: searchOpen || hasActiveFilter }"
          title="搜索与筛选 (⌘F)"
          @click.stop="toggleSearch()"
        >
          <Search :size="15" />
        </button>

        <template v-if="searchOpen">
          <div class="qp-search-box" @click.stop>
            <input
              ref="searchInputRef"
              v-model="searchQuery"
              class="qp-search-input"
              placeholder="搜索文本、链接、文件名或来源应用..."
            />
            <button v-if="searchQuery" class="qp-clear-x" @click="searchQuery = ''">
              <X :size="12" />
            </button>
          </div>

          <div class="qp-filter-pills" @click.stop>
            <button
              v-for="k in [
                { id: 'all', lbl: '全部' },
                { id: 'image', lbl: '图片' },
                { id: 'text', lbl: '文本' },
                { id: 'link', lbl: '链接' },
                { id: 'file', lbl: '文件' },
              ]"
              :key="k.id"
              class="qp-fpill"
              :class="{ active: filterKind === k.id }"
              @click="filterKind = k.id as any"
            >
              {{ k.lbl }}
            </button>

            <select v-if="sourceApps.length > 0" v-model="filterApp" class="qp-select" title="按来源应用或设备筛选">
              <option value="">全部来源</option>
              <option v-for="app in sourceApps" :key="app.name" :value="app.name">
                {{ app.name }} ({{ app.count }})
              </option>
            </select>

            <select v-model="filterTime" class="qp-select" title="按时间筛选">
              <option value="all">全部时间</option>
              <option value="today">今天</option>
              <option value="7d">近 7 天</option>
            </select>
          </div>
        </template>
      </div>

      <!-- Center Tabs: Collapse to colored dots when search bar is expanded -->
      <nav class="qp-tabs" :class="{ compact: searchOpen }">
        <button
          class="qp-tab"
          :class="{ active: activeTab === 'clipboard' }"
          @click="activeTab = 'clipboard'"
        >
          <span class="qp-dot" style="background: #3B82F6" />
          <span v-if="!searchOpen">剪贴板</span>
        </button>

        <div
          v-for="b in boards"
          :key="b.id"
          class="qp-tab"
          :class="{
            active: activeTab === b.id,
            'drag-over': dragOverBoardId === b.id,
          }"
          :title="b.name + '（右键编辑 / 拖入卡片固定）'"
          @click="activeTab = b.id"
          @contextmenu="onBoardContextMenu($event, b)"
          @dragover.prevent="dragOverBoardId = b.id"
          @dragleave="dragOverBoardId === b.id && (dragOverBoardId = null)"
          @drop="onDropOnBoard($event, b)"
        >
          <span class="qp-dot" :style="{ background: colorHex(b.color) }" />
          <template v-if="renamingBoardId === b.id">
            <input
              ref="renameInputRef"
              v-model="renameDraft"
              class="qp-rename-input"
              @click.stop
              @keydown.enter.prevent="commitRenameBoard"
              @blur="commitRenameBoard"
            />
          </template>
          <span v-else-if="!searchOpen" class="qp-tab-name">{{ b.name }}</span>
        </div>

        <button class="qp-icon-btn qp-add-btn" title="新建固定分组" @click="createBoardInline">
          <Plus :size="15" />
        </button>
      </nav>

      <!-- Right Controls -->
      <div class="qp-right">
        <button
          v-if="!accessibilityTrusted"
          class="qp-ax-pill"
          title="授予辅助功能权限后，双击或回车即可自动粘贴回原窗口"
          @click="postNative({ action: 'requestAccessibility' })"
        >
          <ShieldAlert :size="13" />
          <span>开启自动粘贴</span>
        </button>

        <button
          v-if="activeBoard"
          class="qp-action-pill"
          title="在此分组新增一条常用片段"
          @click="openCreateSnippetModal"
        >
          <Plus :size="13" />
          <span>新片段</span>
        </button>

        <button
          v-else-if="history.length > 0 && !searchOpen"
          class="qp-action-pill muted"
          title="清空实时剪贴板历史（不影响固定分组）"
          @click="clearHistory"
        >
          <Trash2 :size="13" />
          <span>清空</span>
        </button>

        <span v-if="!searchOpen" class="qp-hk mono">{{ hotkeyLabel }}</span>
        <button class="qp-icon-btn" title="关闭 (Esc)" @click="postNative({ action: 'hide' })">
          <X :size="15" />
        </button>
      </div>
    </header>

    <!-- Main Horizontal Card Stream -->
    <main ref="stripRef" class="qp-strip" @wheel="onStripWheel">
      <div v-if="visibleItems.length === 0" class="qp-empty">
        <template v-if="hasActiveFilter">
          <Filter :size="20" class="qp-empty-ico" />
          <span>没有匹配当前筛选条件的剪贴板条目</span>
          <button class="qp-empty-btn" @click="resetFilters">重置筛选</button>
        </template>
        <template v-else-if="activeBoard">
          <Pin :size="20" class="qp-empty-ico" />
          <span>「{{ activeBoard.name }}」暂无固定片段 — 从「剪贴板」拖拽卡片到此分组，或点右上角新建</span>
        </template>
        <template v-else>
          <Clock :size="20" class="qp-empty-ico" />
          <span>暂无剪贴板记录 — 复制任意文本、链接、截图或文件即可自动入流</span>
        </template>
      </div>

      <article
        v-for="(item, idx) in visibleItems"
        :key="item.id"
        :data-card-idx="idx"
        class="qp-card"
        :class="{ selected: idx === selectedIdx, pinned: !!activeBoard }"
        draggable="true"
        @click="selectedIdx = idx"
        @dblclick="triggerCardAction(item, 'paste')"
        @contextmenu="onCardContextMenu($event, item, idx)"
        @dragstart="onDragStart($event, item)"
        @dragend="onDragEnd"
      >
        <!-- Card Header: Live stream shows type + rel-time + app icon; Pinboard shows board color + clean title -->
        <div class="qp-card-head" :style="{ background: cardHeaderColor(item) }">
          <div class="qp-card-head-left">
            <template v-if="activeBoard">
              <span class="qp-card-title">{{ item.title || kindLabel(item.kind) }}</span>
            </template>
            <template v-else>
              <span class="qp-card-kind">{{ kindLabel(item.kind) }}</span>
              <span class="qp-card-time">{{ formatRelTime(item.created_at) }}</span>
            </template>
          </div>
          <div v-if="!activeBoard" class="qp-card-head-right">
            <img
              v-if="item.source_icon_id"
              :src="iconSrc(item.source_icon_id)"
              :alt="item.source_app || ''"
              class="qp-app-icon"
            />
            <span v-else-if="item.source_app || item.source_device" class="qp-app-badge">
              {{ (item.source_app || item.source_device || '').slice(0, 1).toUpperCase() }}
            </span>
          </div>
        </div>

        <!-- Card Body -->
        <div class="qp-card-body" :class="{ 'is-img': item.kind === 'image' }">
          <!-- Image Card with Checkerboard & Resolution Pill -->
          <template v-if="item.kind === 'image' && item.image_id">
            <img :src="imageSrc(item.image_id)" alt="剪贴板图片" class="qp-img-preview" loading="lazy" />
            <span v-if="item.width && item.height" class="qp-res-pill mono">
              {{ item.width }} × {{ item.height }}
            </span>
          </template>

          <!-- Link Card -->
          <template v-else-if="item.kind === 'link'">
            <div class="qp-link-host">
              <Link2 :size="13" />
              <span>{{ extractDomain(item.text) || '链接' }}</span>
            </div>
            <div class="qp-link-url mono">{{ item.text }}</div>
          </template>

          <!-- File Card -->
          <template v-else-if="item.kind === 'file'">
            <div class="qp-file-box">
              <FileIcon :size="26" class="qp-file-ico" />
              <div class="qp-file-name">{{ item.file_name || '文件' }}</div>
              <div v-if="item.file_size" class="qp-file-meta mono">{{ fmtBytes(item.file_size) }}</div>
              <div v-if="item.file_path" class="qp-file-path mono">{{ item.file_path }}</div>
            </div>
          </template>

          <!-- Text Card -->
          <template v-else>
            <div class="qp-text-content">{{ item.text }}</div>
          </template>
        </div>

        <!-- Card Footer -->
        <div class="qp-card-foot">
          <span class="qp-foot-meta">
            <template v-if="item.kind === 'image'">
              {{ item.width && item.height ? `${item.width}×${item.height}` : 'PNG 图片' }}
            </template>
            <template v-else-if="item.kind === 'file'">
              {{ item.file_size ? fmtBytes(item.file_size) : '本地文件' }}
            </template>
            <template v-else>
              {{ item.char_count || (item.text?.length || 0) }} 个字符
            </template>
            <template v-if="!activeBoard && (item.source_app || item.source_device)">
              · {{ item.source_app || item.source_device }}
            </template>
          </span>
          <div class="qp-foot-ops" @click.stop>
            <button class="qp-mini-op" title="仅复制 (⌘C)" @click="triggerCardAction(item, 'copy')">
              <Copy :size="12" />
            </button>
            <button class="qp-mini-op danger" title="删除" @click="deleteItem(item)">
              <Trash2 :size="12" />
            </button>
          </div>
        </div>
      </article>
    </main>

    <!-- Toast Pill -->
    <div v-if="toastMsg" class="qp-toast">{{ toastMsg }}</div>

    <!-- Board Context Menu (Rename / Delete / 8-Color Picker) -->
    <div
      v-if="boardMenu"
      class="qp-ctx-menu"
      :style="{ left: boardMenu.x + 'px', top: boardMenu.y + 'px' }"
      @click.stop
    >
      <button class="qp-ctx-item" @click="startRenameBoard(boardMenu.board)">
        <Pencil :size="13" />
        <span>重命名分组</span>
      </button>
      <div class="qp-ctx-colors">
        <button
          v-for="c in BOARD_COLORS"
          :key="c.id"
          class="qp-color-swatch"
          :class="{ active: boardMenu.board.color === c.id }"
          :style="{ background: c.hex }"
          :title="c.label"
          @click="changeBoardColor(boardMenu.board, c.id)"
        >
          <Check v-if="boardMenu.board.color === c.id" :size="10" color="#fff" />
        </button>
      </div>
      <div class="qp-ctx-sep" />
      <button class="qp-ctx-item danger" @click="deleteBoard(boardMenu.board)">
        <Trash2 :size="13" />
        <span>删除分组</span>
      </button>
    </div>

    <!-- Card Context Menu -->
    <div
      v-if="cardMenu"
      class="qp-ctx-menu"
      :style="{ left: cardMenu.x + 'px', top: cardMenu.y + 'px' }"
      @click.stop
    >
      <button class="qp-ctx-item" @click="triggerCardAction(cardMenu.item, 'paste')">
        <CornerDownLeft :size="13" />
        <span>自动粘贴回原窗口</span>
      </button>
      <button class="qp-ctx-item" @click="triggerCardAction(cardMenu.item, 'copy')">
        <Copy :size="13" />
        <span>仅复制到剪贴板</span>
      </button>
      <button v-if="cardMenu.item.kind === 'text' || cardMenu.item.kind === 'link'" class="qp-ctx-item" @click="openEditModal(cardMenu.item)">
        <Pencil :size="13" />
        <span>编辑标题与内容</span>
      </button>
      <template v-if="boards.length > 0">
        <div class="qp-ctx-sep" />
        <div class="qp-ctx-label">固定到分组</div>
        <button
          v-for="b in boards"
          :key="b.id"
          class="qp-ctx-item"
          @click="pinItemToBoard(cardMenu.item, b.id)"
        >
          <span class="qp-dot" :style="{ background: colorHex(b.color) }" />
          <span>{{ b.name }}</span>
        </button>
      </template>
      <div class="qp-ctx-sep" />
      <button class="qp-ctx-item danger" @click="deleteItem(cardMenu.item)">
        <Trash2 :size="13" />
        <span>删除此条</span>
      </button>
    </div>

    <!-- Lightweight Inline Modal for Creating/Editing Snippet -->
    <div v-if="editModal" class="qp-modal-backdrop" @click.self="editModal = null">
      <div class="qp-modal">
        <div class="qp-modal-head">
          <span>{{ editModal.mode === 'create' ? '新建固定片段' : '编辑片段标题与内容' }}</span>
          <button class="qp-icon-btn" @click="editModal = null"><X :size="14" /></button>
        </div>
        <input v-model="editModal.title" class="qp-modal-input" placeholder="自定义标题（可选，如 SSH 生产机）" />
        <textarea v-model="editModal.text" class="qp-modal-textarea mono" rows="4" placeholder="片段正文或命令..." />
        <div class="qp-modal-foot">
          <button class="qp-action-pill muted" @click="editModal = null">取消</button>
          <button class="qp-action-pill primary" @click="saveEditModal">保存</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style>
html.quick-panel-mode,
body.quick-panel-mode,
html.quick-panel-mode #app {
  margin: 0;
  padding: 0;
  width: 100%;
  height: 100%;
  overflow: hidden;
  background: transparent !important;
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", sans-serif;
  user-select: none;
  -webkit-font-smoothing: antialiased;
}
</style>

<style scoped>
.qp-shell {
  --qp-bg: rgba(244, 246, 250, 0.88);
  --qp-card: #ffffff;
  --qp-border: rgba(15, 23, 42, 0.11);
  --qp-text: #0f172a;
  --qp-muted: #64748b;
  --qp-pill-bg: rgba(15, 23, 42, 0.06);
  --qp-pill-active: rgba(15, 23, 42, 0.12);
  --qp-checker-a: #f1f5f9;
  --qp-checker-b: #e2e8f0;

  width: 100%;
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--qp-bg);
  backdrop-filter: blur(28px) saturate(165%);
  -webkit-backdrop-filter: blur(28px) saturate(165%);
  border-top: 1px solid var(--qp-border);
  color: var(--qp-text);
  outline: none;
  position: relative;
  box-sizing: border-box;
}

@media (prefers-color-scheme: dark) {
  .qp-shell {
    --qp-bg: rgba(24, 26, 32, 0.88);
    --qp-card: #22252e;
    --qp-border: rgba(255, 255, 255, 0.11);
    --qp-text: #f1f5f9;
    --qp-muted: #94a3b8;
    --qp-pill-bg: rgba(255, 255, 255, 0.08);
    --qp-pill-active: rgba(255, 255, 255, 0.17);
    --qp-checker-a: #1e222b;
    --qp-checker-b: #282d39;
  }
}

.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.qp-topbar {
  height: 46px;
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  border-bottom: 1px solid var(--qp-border);
  flex-shrink: 0;
}

.qp-left, .qp-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.qp-icon-btn {
  width: 28px;
  height: 28px;
  border-radius: 7px;
  border: none;
  background: transparent;
  color: var(--qp-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background 0.14s, color 0.14s;
}
.qp-icon-btn:hover, .qp-icon-btn.active {
  background: var(--qp-pill-bg);
  color: var(--qp-text);
}

.qp-search-box {
  display: flex;
  align-items: center;
  background: var(--qp-card);
  border: 1px solid var(--qp-border);
  border-radius: 8px;
  padding: 0 8px;
  height: 28px;
  width: 220px;
}
.qp-search-input {
  flex: 1;
  min-width: 0;
  border: none;
  outline: none;
  background: transparent;
  color: var(--qp-text);
  font-size: 12.5px;
}
.qp-clear-x {
  border: none;
  background: transparent;
  color: var(--qp-muted);
  cursor: pointer;
  display: inline-flex;
  padding: 2px;
}

.qp-filter-pills {
  display: flex;
  align-items: center;
  gap: 4px;
}
.qp-fpill {
  height: 25px;
  padding: 0 9px;
  border-radius: 6px;
  border: none;
  background: var(--qp-pill-bg);
  color: var(--qp-muted);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}
.qp-fpill.active {
  background: #0A84FF;
  color: #fff;
}
.qp-select {
  height: 25px;
  padding: 0 6px;
  border-radius: 6px;
  border: 1px solid var(--qp-border);
  background: var(--qp-card);
  color: var(--qp-text);
  font-size: 11.5px;
  outline: none;
  max-width: 130px;
}

.qp-tabs {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  overflow-x: auto;
  scrollbar-width: none;
}
.qp-tabs::-webkit-scrollbar { display: none; }
.qp-tabs.compact { justify-content: flex-start; }

.qp-tab {
  height: 28px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--qp-muted);
  font-size: 12.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: background 0.14s, color 0.14s, border-color 0.14s;
}
.qp-tabs.compact .qp-tab {
  padding: 0 7px;
}
.qp-tab:hover {
  background: var(--qp-pill-bg);
  color: var(--qp-text);
}
.qp-tab.active {
  background: var(--qp-pill-active);
  color: var(--qp-text);
  font-weight: 600;
}
.qp-tab.drag-over {
  border-color: #0A84FF;
  background: rgba(10, 132, 255, 0.16);
}

.qp-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
}

.qp-rename-input {
  width: 82px;
  height: 20px;
  padding: 0 4px;
  border-radius: 4px;
  border: 1px solid #0A84FF;
  background: var(--qp-card);
  color: var(--qp-text);
  font-size: 12px;
  outline: none;
}

.qp-ax-pill {
  height: 26px;
  padding: 0 9px;
  border-radius: 7px;
  border: none;
  background: rgba(245, 158, 11, 0.18);
  color: #d97706;
  font-size: 11.5px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}
.qp-action-pill {
  height: 26px;
  padding: 0 9px;
  border-radius: 7px;
  border: none;
  background: var(--qp-pill-bg);
  color: var(--qp-text);
  font-size: 11.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}
.qp-action-pill.muted { color: var(--qp-muted); }
.qp-action-pill.primary { background: #0A84FF; color: #fff; }
.qp-hk {
  font-size: 11px;
  color: var(--qp-muted);
  padding: 2px 6px;
  border-radius: 5px;
  background: var(--qp-pill-bg);
}

/* Horizontal Card Strip */
.qp-strip {
  flex: 1;
  min-height: 0;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px 16px;
  overflow-x: auto;
  overflow-y: hidden;
  scroll-behavior: smooth;
}
.qp-strip::-webkit-scrollbar { height: 6px; }
.qp-strip::-webkit-scrollbar-thumb {
  background: rgba(128, 128, 128, 0.28);
  border-radius: 3px;
}

.qp-empty {
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--qp-muted);
  font-size: 13px;
}
.qp-empty-ico { opacity: 0.6; }
.qp-empty-btn {
  padding: 4px 12px;
  border-radius: 7px;
  border: 1px solid var(--qp-border);
  background: var(--qp-card);
  color: var(--qp-text);
  font-size: 12px;
  cursor: pointer;
}

.qp-card {
  width: 238px;
  height: 256px;
  flex-shrink: 0;
  border-radius: 13px;
  background: var(--qp-card);
  border: 1px solid var(--qp-border);
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.08);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  cursor: pointer;
  transition: transform 0.12s, box-shadow 0.12s, border-color 0.12s;
}
.qp-card:hover {
  transform: translateY(-2px);
  box-shadow: 0 8px 22px rgba(0, 0, 0, 0.13);
}
.qp-card.selected {
  border: 2.5px solid #0A84FF;
  box-shadow: 0 0 0 2px rgba(10, 132, 255, 0.25), 0 8px 24px rgba(10, 132, 255, 0.18);
}

.qp-card-head {
  height: 44px;
  padding: 0 11px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: #fff;
  flex-shrink: 0;
}
.qp-card-head-left {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.qp-card-kind, .qp-card-title {
  font-size: 13px;
  font-weight: 700;
  line-height: 1.25;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.qp-card-time {
  font-size: 11px;
  opacity: 0.85;
  line-height: 1.2;
}
.qp-app-icon {
  width: 24px;
  height: 24px;
  border-radius: 6px;
  object-fit: cover;
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.24);
}
.qp-app-badge {
  width: 24px;
  height: 24px;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.22);
  color: #fff;
  font-size: 12px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.qp-card-body {
  flex: 1;
  min-height: 0;
  padding: 10px 11px;
  overflow: hidden;
  position: relative;
  display: flex;
  flex-direction: column;
}
.qp-card-body.is-img {
  padding: 6px;
  align-items: center;
  justify-content: center;
  background-image:
    linear-gradient(45deg, var(--qp-checker-b) 25%, transparent 25%),
    linear-gradient(-45deg, var(--qp-checker-b) 25%, transparent 25%),
    linear-gradient(45deg, transparent 75%, var(--qp-checker-b) 75%),
    linear-gradient(-45deg, transparent 75%, var(--qp-checker-b) 75%);
  background-size: 14px 14px;
  background-position: 0 0, 0 7px, 7px -7px, -7px 0;
  background-color: var(--qp-checker-a);
}

.qp-img-preview {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  border-radius: 6px;
}
.qp-res-pill {
  position: absolute;
  right: 8px;
  bottom: 8px;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.72);
  color: #fff;
  font-size: 10.5px;
  backdrop-filter: blur(6px);
}

.qp-text-content {
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--qp-text);
  white-space: pre-wrap;
  word-break: break-word;
  overflow: hidden;
  display: -webkit-box;
  -webkit-line-clamp: 9;
  -webkit-box-orient: vertical;
}

.qp-link-host {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12.5px;
  font-weight: 700;
  color: #2563EB;
  margin-bottom: 6px;
}
.qp-link-url {
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--qp-muted);
  word-break: break-all;
  overflow: hidden;
  display: -webkit-box;
  -webkit-line-clamp: 7;
  -webkit-box-orient: vertical;
}

.qp-file-box {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 5px;
  text-align: center;
}
.qp-file-ico { color: #0D9488; }
.qp-file-name {
  font-size: 12.5px;
  font-weight: 600;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.qp-file-meta { font-size: 11px; color: var(--qp-muted); }
.qp-file-path {
  font-size: 10.5px;
  color: var(--qp-muted);
  opacity: 0.78;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.qp-card-foot {
  height: 28px;
  padding: 0 10px;
  border-top: 1px solid var(--qp-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-shrink: 0;
}
.qp-foot-meta {
  font-size: 11px;
  color: var(--qp-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.qp-foot-ops {
  display: flex;
  align-items: center;
  gap: 2px;
  opacity: 0;
  transition: opacity 0.14s;
}
.qp-card:hover .qp-foot-ops,
.qp-card.selected .qp-foot-ops {
  opacity: 1;
}
.qp-mini-op {
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--qp-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.qp-mini-op:hover { background: var(--qp-pill-bg); color: var(--qp-text); }
.qp-mini-op.danger:hover { color: #ef4444; }

/* Toast */
.qp-toast {
  position: fixed;
  top: 54px;
  left: 50%;
  transform: translateX(-50%);
  padding: 5px 14px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.88);
  color: #fff;
  font-size: 12px;
  z-index: 60;
  pointer-events: none;
}

/* Context Menu */
.qp-ctx-menu {
  position: fixed;
  min-width: 196px;
  padding: 6px;
  border-radius: 10px;
  background: var(--qp-card);
  border: 1px solid var(--qp-border);
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.22);
  z-index: 80;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.qp-ctx-item {
  width: 100%;
  height: 28px;
  padding: 0 9px;
  border-radius: 6px;
  border: none;
  background: transparent;
  color: var(--qp-text);
  font-size: 12.5px;
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  text-align: left;
}
.qp-ctx-item:hover { background: var(--qp-pill-bg); }
.qp-ctx-item.danger { color: #ef4444; }
.qp-ctx-sep { height: 1px; background: var(--qp-border); margin: 4px 2px; }
.qp-ctx-label { font-size: 11px; color: var(--qp-muted); padding: 2px 9px; }
.qp-ctx-colors {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 8px;
  gap: 5px;
}
.qp-color-swatch {
  width: 18px;
  height: 18px;
  border-radius: 50%;
  border: 2px solid transparent;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  padding: 0;
}
.qp-color-swatch.active {
  border-color: var(--qp-text);
  transform: scale(1.1);
}

/* Modal */
.qp-modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.36);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 90;
}
.qp-modal {
  width: 440px;
  max-width: 92vw;
  background: var(--qp-card);
  border: 1px solid var(--qp-border);
  border-radius: 12px;
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.25);
}
.qp-modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13.5px;
  font-weight: 700;
}
.qp-modal-input, .qp-modal-textarea {
  width: 100%;
  box-sizing: border-box;
  border-radius: 8px;
  border: 1px solid var(--qp-border);
  background: var(--qp-bg);
  color: var(--qp-text);
  padding: 8px 10px;
  font-size: 12.5px;
  outline: none;
}
.qp-modal-input:focus, .qp-modal-textarea:focus {
  border-color: #0A84FF;
}
.qp-modal-foot {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
