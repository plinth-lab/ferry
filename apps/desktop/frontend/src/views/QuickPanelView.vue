<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  Search, X, Plus, Link2, File as FileIcon, SlidersHorizontal,
  Trash2, Pin, Copy, CornerDownLeft, Check, Pencil, ShieldAlert, Clock, Filter, Zap, RefreshCw,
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
  keyword?: string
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

interface HighlightPart {
  text: string
  hit: boolean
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
const renderLimit = ref(16)

// Search & Filter State
const searchOpen = ref(false)
const filterPopoverOpen = ref(false)
const searchQuery = ref('')
const searchScope = ref<'all' | 'current'>('all')
const filterKind = ref<'all' | 'image' | 'text' | 'link' | 'file'>('all')
const filterApp = ref<string>('')
const filterTime = ref<'all' | 'today' | 'yesterday' | '7d'>('all')
const isComposing = ref(false)

const searchInputRef = ref<HTMLInputElement | null>(null)
const stripRef = ref<HTMLElement | null>(null)
const rootRef = ref<HTMLElement | null>(null)

// Native Meta (macOS WKWebView messageHandler)
const isNativeHost = ref(Boolean((window as any).webkit?.messageHandlers?.ferryQuick))
const nativeMetaSynced = ref(false)
const accessibilityTrusted = ref(true)
const expandTapActive = ref(false)
const expandRuleCount = ref(0)
const expandPopoverOpen = ref(false)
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
  keyword: string
  text: string
} | null>(null)

function showToast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 1800)
}

let pendingBumpItemId: string | null = null
const haystackCache = new WeakMap<QuickClipItem, { bName: string; hay: string }>()

function postNative(payload: Record<string, any>): boolean {
  const w = window as any
  if (w.webkit?.messageHandlers?.ferryQuick?.postMessage) {
    w.webkit.messageHandlers.ferryQuick.postMessage(payload)
    return true
  }
  return false
}

function bumpHistoryLocally(itemId: string) {
  const idx = history.value.findIndex(x => x.id === itemId)
  if (idx > 0) {
    const [moved] = history.value.splice(idx, 1)
    moved.created_at = Date.now()
    history.value.unshift(moved)
  } else if (idx === 0) {
    history.value[0].created_at = Date.now()
  }
}

function upsertItemInPlace(it: QuickClipItem) {
  if (!it || !it.id || !it.kind) return false
  if (it.pinboard_id) {
    const idx = pinned.value.findIndex(x => x.id === it.id)
    if (idx >= 0) {
      pinned.value[idx] = it
    } else {
      pinned.value.unshift(it)
    }
    return true
  }
  const idx = history.value.findIndex(x => x.id === it.id)
  if (idx >= 0) {
    const existing = history.value[idx]
    if (it.created_at > existing.created_at && idx > 0) {
      history.value.splice(idx, 1)
      history.value.unshift(it)
    } else {
      history.value[idx] = it
    }
  } else {
    history.value.unshift(it)
    if (history.value.length > 200) {
      history.value.length = 200
    }
  }
  return true
}

const boardMap = computed(() => {
  const m = new Map<string, Pinboard>()
  for (const b of boards.value) m.set(b.id, b)
  return m
})

const activeBoard = computed<Pinboard | null>(() => {
  if (activeTab.value === 'clipboard') return null
  return boardMap.value.get(activeTab.value) || null
})

const searchTokens = computed<string[]>(() =>
  searchQuery.value
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
)

const hasStructuredFilter = computed(() =>
  filterKind.value !== 'all' ||
  filterApp.value !== '' ||
  filterTime.value !== 'all'
)

const hasActiveFilter = computed(() =>
  searchTokens.value.length > 0 || hasStructuredFilter.value
)

const isGlobalSearchActive = computed(() =>
  (searchOpen.value || hasActiveFilter.value) && searchScope.value === 'all' && boards.value.length > 0
)

// Candidate pool based on current tab or cross-board global search
const scopePool = computed<QuickClipItem[]>(() => {
  if (isGlobalSearchActive.value && hasActiveFilter.value) {
    // Live history first, then pinned items from all pinboards
    return [...history.value, ...pinned.value]
  }
  if (activeTab.value === 'clipboard') return history.value
  return pinned.value.filter(it => it.pinboard_id === activeTab.value)
})

function matchesTimeFilter(ts: number): boolean {
  if (filterTime.value === 'all') return true
  const now = nowTick.value
  const todayStart = new Date(now)
  todayStart.setHours(0, 0, 0, 0)
  const t0 = todayStart.getTime()
  const y0 = t0 - 24 * 3600 * 1000
  if (filterTime.value === 'today') return ts >= t0
  if (filterTime.value === 'yesterday') return ts >= y0 && ts < t0
  if (filterTime.value === '7d') return ts >= now - 7 * 24 * 3600 * 1000
  return true
}

function matchesItemTokens(it: QuickClipItem, tokens: string[]): boolean {
  if (tokens.length === 0) return true
  const bName = it.pinboard_id ? (boardMap.value.get(it.pinboard_id)?.name || '') : ''
  let cached = haystackCache.get(it)
  if (!cached || cached.bName !== bName) {
    const hay = [
      it.title,
      it.keyword,
      it.text,
      it.file_name,
      it.file_path,
      it.source_app,
      it.source_device,
      bName,
    ]
      .filter(Boolean)
      .join(' ')
      .toLowerCase()
    cached = { bName, hay }
    haystackCache.set(it, cached)
  }
  return tokens.every(tok => cached!.hay.includes(tok))
}

const visibleItems = computed<QuickClipItem[]>(() => {
  const tokens = searchTokens.value
  return scopePool.value.filter(it => {
    if (filterKind.value !== 'all' && it.kind !== filterKind.value) return false
    if (filterApp.value) {
      const src = (it.source_app || it.source_device || '').trim()
      if (src !== filterApp.value) return false
    }
    if (!matchesTimeFilter(it.created_at)) return false
    if (!matchesItemTokens(it, tokens)) return false
    return true
  })
})

// Live counts for filter popover pills (computed against current scope + query + app + time, ignoring kind)
const kindCounts = computed(() => {
  const counts = { all: 0, image: 0, text: 0, link: 0, file: 0 }
  if (!filterPopoverOpen.value) return counts
  const tokens = searchTokens.value
  for (const it of scopePool.value) {
    if (filterApp.value) {
      const src = (it.source_app || it.source_device || '').trim()
      if (src !== filterApp.value) continue
    }
    if (!matchesTimeFilter(it.created_at)) continue
    if (!matchesItemTokens(it, tokens)) continue
    counts.all++
    if (it.kind in counts) {
      counts[it.kind as keyof typeof counts]++
    }
  }
  return counts
})

const filterAppInfo = computed(() =>
  sourceApps.value.find(a => a.name === filterApp.value) || null
)

function timeFilterLabel(v: string): string {
  switch (v) {
    case 'today': return '今天'
    case 'yesterday': return '昨天'
    case '7d': return '近 7 天'
    default: return '全部时间'
  }
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function highlightParts(raw?: string): HighlightPart[] {
  if (!raw) return []
  const tokens = searchTokens.value
  if (tokens.length === 0) return [{ text: raw, hit: false }]
  const sorted = [...new Set(tokens)].sort((a, b) => b.length - a.length)
  const re = new RegExp(`(${sorted.map(escapeRegExp).join('|')})`, 'gi')
  const parts = raw.split(re).filter(Boolean)
  const tokSet = new Set(tokens)
  return parts.map(p => ({
    text: p,
    hit: tokSet.has(p.toLowerCase()),
  }))
}

const renderedItems = computed(() => visibleItems.value.slice(0, renderLimit.value))

watch(visibleItems, (list) => {
  if (selectedIdx.value >= list.length) {
    selectedIdx.value = Math.max(0, list.length - 1)
  }
})

watch(activeTab, () => {
  selectedIdx.value = 0
  renderLimit.value = 16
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

function thumbSrc(id?: string): string {
  if (!id) return ''
  return apiURL(`/api/connect/quick/images/${encodeURIComponent(id)}?thumb=1`)
}

function iconSrc(id?: string): string {
  if (!id) return ''
  return apiURL(`/api/connect/quick/icons/${encodeURIComponent(id)}`)
}

function itemPinboard(item: QuickClipItem): Pinboard | null {
  if (!item.pinboard_id) return null
  return boardMap.value.get(item.pinboard_id) || null
}

function cardHeaderColor(item: QuickClipItem): string {
  const pb = itemPinboard(item) || activeBoard.value
  if (pb) return colorHex(pb.color)
  switch (item.kind) {
    case 'image': return '#0284C7'
    case 'link': return '#2563EB'
    case 'file': return '#0D9488'
    default: return '#2563EB'
  }
}

function absoluteImageURL(id?: string): string {
  if (!id) return ''
  const src = imageSrc(id)
  try {
    return new URL(src, window.location.origin).href
  } catch {
    return src
  }
}

async function triggerCardAction(item: QuickClipItem, mode: 'paste' | 'copy') {
  const shouldBump = !item.pinboard_id
  const payload = {
    action: mode,
    kind: item.kind,
    text: item.text || '',
    imageUrl: item.image_id ? absoluteImageURL(item.image_id) : '',
    filePath: item.file_path || '',
    itemId: item.id,
    bump: shouldBump,
  }
  if (postNative(payload)) {
    if (shouldBump) {
      pendingBumpItemId = item.id
    }
    return
  }
  if (shouldBump) {
    bumpHistoryLocally(item.id)
  }
  if (shouldBump) {
    api(`/api/connect/quick/items/${encodeURIComponent(item.id)}/bump`, { method: 'POST' }).catch(() => {})
  }
  // Browser preview fallback
  if (item.kind === 'image' && item.image_id) {
    try {
      const resp = await fetch(absoluteImageURL(item.image_id))
      const blob = await resp.blob()
      const ClipboardItemCtor = (window as any).ClipboardItem
      if (ClipboardItemCtor && navigator.clipboard?.write) {
        await navigator.clipboard.write([new ClipboardItemCtor({ [blob.type || 'image/png']: blob })])
        showToast('已复制图片')
        return
      }
    } catch {}
  }
  const copyTxt = item.text || ''
  if (copyTxt) {
    try {
      await api('/api/connect/quick/ignore-hash', { method: 'POST', body: JSON.stringify({ text: copyTxt }) }).catch(() => {})
      await navigator.clipboard.writeText(copyTxt)
      showToast(mode === 'paste' ? '已写入剪贴板（桌面端将自动粘贴）' : '已复制')
    } catch {
      showToast('复制失败')
    }
  }
}

const localKeywordCount = computed(() =>
  pinned.value.filter(it => (it.keyword || '').trim().length >= 2 && (it.text || '').trim().length > 0).length
)

const displayExpandRuleCount = computed(() =>
  nativeMetaSynced.value ? expandRuleCount.value : localKeywordCount.value
)

const expandStatusMode = computed<'unauthorized' | 'active' | 'inactive'>(() => {
  if (!accessibilityTrusted.value) return 'unauthorized'
  if (expandTapActive.value) return 'active'
  return 'inactive'
})

const showExpandStatusPill = computed(() => {
  if (!accessibilityTrusted.value) return true
  return isNativeHost.value && !searchOpen.value
})

function toggleExpandPopover() {
  const next = !expandPopoverOpen.value
  closeMenus()
  expandPopoverOpen.value = next
  if (next) postNative({ action: 'getMeta' })
}

function triggerOpenAccessibility() {
  postNative({ action: 'requestAccessibility' })
  showToast('请在系统设置 → 辅助功能中勾选 Ferry')
}

function triggerRetryExpandTap() {
  postNative({ action: 'retryExpandTap' })
}

function triggerSyncExpandRules() {
  postNative({ action: 'syncExpandRules' })
  showToast(`已同步 ${displayExpandRuleCount.value} 条触发词`)
}

function closeMenus() {
  boardMenu.value = null
  cardMenu.value = null
  filterPopoverOpen.value = false
  expandPopoverOpen.value = false
}

function toggleSearch(force?: boolean) {
  const next = typeof force === 'boolean' ? force : !searchOpen.value
  searchOpen.value = next
  if (next) {
    nextTick(() => searchInputRef.value?.focus())
  } else {
    filterPopoverOpen.value = false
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
    notifyNativeExpandSync()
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

function notifyNativeExpandSync() {
  try {
    ;(window as any).webkit?.messageHandlers?.ferryQuick?.postMessage({ action: 'syncExpandRules' })
  } catch {}
}

function insertModalVariable(token: string) {
  if (!editModal.value) return
  editModal.value.text += token
}

function openEditModal(item: QuickClipItem) {
  closeMenus()
  editModal.value = {
    mode: 'edit',
    itemId: item.id,
    title: item.title || '',
    keyword: item.keyword || '',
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
    keyword: '',
    text: '',
  }
}

async function saveEditModal() {
  const m = editModal.value
  if (!m) return
  const cleanKw = m.keyword.replace(/[\r\n\t]/g, '').trim().slice(0, 32)
  try {
    if (m.mode === 'create' && m.boardId) {
      if (!m.text.trim()) return showToast('请输入片段内容')
      await api('/api/connect/quick/ingest', {
        method: 'POST',
        body: JSON.stringify({
          pinboard_id: m.boardId,
          title: m.title.trim(),
          keyword: cleanKw,
          text: m.text,
        }),
      })
    } else if (m.mode === 'edit' && m.itemId) {
      await api(`/api/connect/quick/items/${encodeURIComponent(m.itemId)}`, {
        method: 'PATCH',
        body: JSON.stringify({ title: m.title.trim(), keyword: cleanKw, text: m.text }),
      })
    }
    editModal.value = null
    await loadState()
    notifyNativeExpandSync()
    if (cleanKw) showToast(`已保存 · 触发词 ${cleanKw} 已生效`)
  } catch (e: any) {
    showToast(e.message || '保存失败')
  }
}

function onBoardContextMenu(e: MouseEvent, board: Pinboard) {
  e.preventDefault()
  cardMenu.value = null
  filterPopoverOpen.value = false
  expandPopoverOpen.value = false
  const x = Math.min(e.clientX, window.innerWidth - 210)
  const y = Math.min(e.clientY, window.innerHeight - 170)
  boardMenu.value = { x: Math.max(8, x), y: Math.max(8, y), board }
}

function onCardContextMenu(e: MouseEvent, item: QuickClipItem, idx: number) {
  e.preventDefault()
  selectedIdx.value = idx
  boardMenu.value = null
  filterPopoverOpen.value = false
  expandPopoverOpen.value = false
  const x = Math.min(e.clientX, window.innerWidth - 224)
  const y = Math.min(e.clientY, window.innerHeight - 260)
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

function onStripScroll() {
  const el = stripRef.value
  if (!el) return
  if (renderLimit.value < visibleItems.value.length && el.scrollLeft + el.clientWidth >= el.scrollWidth - 420) {
    renderLimit.value = Math.min(visibleItems.value.length, renderLimit.value + 16)
  }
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

function moveSelection(delta: number) {
  if (visibleItems.value.length === 0) return
  selectedIdx.value = Math.max(0, Math.min(visibleItems.value.length - 1, selectedIdx.value + delta))
  if (selectedIdx.value >= renderLimit.value - 4) {
    renderLimit.value = Math.min(visibleItems.value.length, selectedIdx.value + 14)
  }
  scrollSelectedIntoView()
}

function onSearchBackspace(e: KeyboardEvent) {
  if (searchQuery.value.length > 0) return
  // Pop last filter chip when pressing Backspace on empty search input
  if (filterTime.value !== 'all') {
    e.preventDefault()
    filterTime.value = 'all'
  } else if (filterApp.value !== '') {
    e.preventDefault()
    filterApp.value = ''
  } else if (filterKind.value !== 'all') {
    e.preventDefault()
    filterKind.value = 'all'
  }
}

function onKeyDown(e: KeyboardEvent) {
  if (editModal.value || renamingBoardId.value) {
    if (e.key === 'Escape') {
      editModal.value = null
      renamingBoardId.value = null
    }
    return
  }

  // Respect IME composition (e.g., Sogou IME)
  if (isComposing.value || e.isComposing) return

  const target = e.target as HTMLElement | null
  const isSearchInput = target === searchInputRef.value
  const inInput = target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')

  // ⌘F / Ctrl+F -> Focus search
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') {
    e.preventDefault()
    toggleSearch(true)
    return
  }

  // ⌘1 .. ⌘9 (or Ctrl+1..9) -> Instant paste N-th visible card!
  if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key >= '1' && e.key <= '9') {
    const idx = Number(e.key) - 1
    const item = visibleItems.value[idx]
    if (item) {
      e.preventDefault()
      selectedIdx.value = idx
      triggerCardAction(item, 'paste')
      return
    }
  }

  // Smart multi-stage Escape
  if (e.key === 'Escape') {
    e.preventDefault()
    if (boardMenu.value || cardMenu.value || filterPopoverOpen.value || expandPopoverOpen.value) {
      closeMenus()
    } else if (hasActiveFilter.value) {
      resetFilters()
    } else if (searchOpen.value) {
      searchOpen.value = false
      rootRef.value?.focus()
    } else {
      postNative({ action: 'hide' })
    }
    return
  }

  // Tab / Shift+Tab / ArrowDown / ArrowUp -> Always navigate cards even while searching!
  if (e.key === 'Tab' || e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    const delta = (e.key === 'ArrowUp' || (e.key === 'Tab' && e.shiftKey)) ? -1 : 1
    moveSelection(delta)
    return
  }

  // ArrowLeft / ArrowRight -> Navigate cards when outside input OR at search input boundary
  if (e.key === 'ArrowRight') {
    if (isSearchInput && searchInputRef.value) {
      const inp = searchInputRef.value
      const atEnd = inp.selectionStart === inp.value.length && inp.selectionEnd === inp.value.length
      if (!atEnd) return
    } else if (inInput) {
      return
    }
    e.preventDefault()
    moveSelection(1)
    return
  }
  if (e.key === 'ArrowLeft') {
    if (isSearchInput && searchInputRef.value) {
      const inp = searchInputRef.value
      const atStart = inp.selectionStart === 0 && inp.selectionEnd === 0
      if (!atStart) return
    } else if (inInput) {
      return
    }
    e.preventDefault()
    moveSelection(-1)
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

  // Direct type-to-search WITHOUT dropping the first character!
  if (!inInput && !e.metaKey && !e.ctrlKey && !e.altKey) {
    if (e.key.length === 1 && e.key !== ' ') {
      e.preventDefault()
      searchOpen.value = true
      searchQuery.value += e.key
      nextTick(() => {
        const inp = searchInputRef.value
        if (inp) {
          inp.focus()
          inp.setSelectionRange(inp.value.length, inp.value.length)
        }
      })
    } else if (e.key === 'Process') {
      // IME started outside input: open and focus immediately
      searchOpen.value = true
      nextTick(() => searchInputRef.value?.focus())
    }
  }
}

let tickTimer: number | null = null
let sse: EventSource | null = null
let sseReconnectTimer: number | null = null
let sseRefreshTimer: number | null = null
let sseConnected = false

function scheduleBackgroundSync() {
  if (sseRefreshTimer !== null) return
  sseRefreshTimer = window.setTimeout(async () => {
    sseRefreshTimer = null
    await loadState()
  }, 55)
}

function connectLiveSSE() {
  if (sse) {
    try { sse.close() } catch {}
    sse = null
  }
  sseConnected = false
  try {
    const es = new EventSource(apiURL('/api/connect/events'))
    sse = es
    es.addEventListener('ready', () => {
      sseConnected = true
    })
    es.onmessage = (ev) => {
      sseConnected = true
      try {
        const msg = JSON.parse(ev.data)
        if (msg?.type === 'quick_updated') {
          const p = msg.payload
          if (p && typeof p === 'object' && typeof p.id === 'string' && typeof p.kind === 'string') {
            upsertItemInPlace(p as QuickClipItem)
            nowTick.value = Date.now()
          } else {
            scheduleBackgroundSync()
          }
        } else if (msg?.type === 'clipboard_added') {
          scheduleBackgroundSync()
        }
      } catch {}
    }
    es.onerror = () => {
      sseConnected = false
      try { es.close() } catch {}
      sse = null
      if (sseReconnectTimer === null) {
        sseReconnectTimer = window.setTimeout(() => {
          sseReconnectTimer = null
          connectLiveSSE()
        }, 2500)
      }
    }
  } catch {}
}

onMounted(() => {
  document.documentElement.classList.add('quick-panel-mode')
  document.body.classList.add('quick-panel-mode')

  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('click', closeMenus)

  const w = window as any
  const startTick = () => {
    if (tickTimer !== null) return
    tickTimer = window.setInterval(() => { nowTick.value = Date.now() }, 30000)
  }
  const stopTick = () => {
    if (tickTimer !== null) {
      clearInterval(tickTimer)
      tickTimer = null
    }
  }

  // Kick off initial state load immediately while registering native hooks synchronously (zero startup race)
  let initDone = false
  const initPromise = (async () => {
    await initApiOrigin()
    await loadState()
    initDone = true
    connectLiveSSE()
  })()

  w.__ferryQuickOnShow = async (seq?: number) => {
    closeMenus()
    editModal.value = null
    if (!initDone) {
      await initPromise
    }
    if (pendingBumpItemId) {
      bumpHistoryLocally(pendingBumpItemId)
      pendingBumpItemId = null
    }
    selectedIdx.value = 0
    renderLimit.value = 16
    nowTick.value = Date.now()
    startTick()
    if (!sseConnected) {
      await loadState()
      connectLiveSSE()
    }
    await nextTick()
    if (stripRef.value) stripRef.value.scrollLeft = 0
    rootRef.value?.focus()

    let revealed = false
    const notifyReveal = () => {
      if (revealed) return
      revealed = true
      postNative({ action: 'readyToReveal', seq: seq || 0 })
    }
    if (document.hidden) {
      void stripRef.value?.offsetWidth
      notifyReveal()
    } else {
      requestAnimationFrame(notifyReveal)
      window.setTimeout(notifyReveal, 32)
    }
  }
  w.__ferryQuickOnHide = () => {
    closeMenus()
    editModal.value = null
    stopTick()
    if (pendingBumpItemId) {
      bumpHistoryLocally(pendingBumpItemId)
      pendingBumpItemId = null
    }
    selectedIdx.value = 0
    renderLimit.value = 16
    if (stripRef.value) stripRef.value.scrollLeft = 0
  }
  w.__ferryQuickSetMeta = (trusted: boolean, hk: string, tapActive?: boolean, ruleCount?: number) => {
    isNativeHost.value = true
    nativeMetaSynced.value = true
    accessibilityTrusted.value = !!trusted
    if (hk) hotkeyLabel.value = hk
    if (typeof tapActive === 'boolean') {
      expandTapActive.value = tapActive
    } else {
      expandTapActive.value = !!trusted
    }
    if (typeof ruleCount === 'number' && Number.isFinite(ruleCount)) {
      expandRuleCount.value = Math.max(0, Math.floor(ruleCount))
    }
  }
  w.__ferryQuickToast = (m: string) => {
    if (m) showToast(m)
  }
  postNative({ action: 'getMeta' })
  startTick()
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('click', closeMenus)
  if (tickTimer) clearInterval(tickTimer)
  if (sseRefreshTimer) clearTimeout(sseRefreshTimer)
  if (sseReconnectTimer) clearTimeout(sseReconnectTimer)
  if (sse) try { sse.close() } catch {}
})
</script>

<template>
  <div ref="rootRef" class="qp-shell" tabindex="-1" @click="closeMenus">
    <!-- Top Bar: Unified Search + Filter Chips + Live/Pinboards Tabs + Actions -->
    <header class="qp-topbar">
      <div class="qp-left" @click.stop>
        <button
          class="qp-icon-btn"
          :class="{ active: searchOpen || hasActiveFilter }"
          title="搜索与筛选 (⌘F 或直接打字)"
          @click="toggleSearch()"
        >
          <Search :size="15" />
        </button>

        <div v-if="searchOpen" class="qp-search-wrap">
          <div class="qp-search-box" :class="{ focused: searchOpen }">
            <!-- Inline Removable Filter Chips -->
            <button
              v-if="boards.length > 0"
              class="qp-chip scope"
              :title="searchScope === 'all' ? '当前搜索全部剪贴板与固定分组（点击切换仅当前分组）' : '当前仅搜本分组（点击切换全局搜索）'"
              @click="searchScope = searchScope === 'all' ? 'current' : 'all'"
            >
              {{ searchScope === 'all' ? '全局' : (activeBoard?.name || '仅当前') }}
            </button>

            <span v-if="filterKind !== 'all'" class="qp-chip active">
              <span>{{ kindLabel(filterKind) }}</span>
              <button class="qp-chip-x" @click="filterKind = 'all'"><X :size="10" /></button>
            </span>

            <span v-if="filterApp" class="qp-chip active">
              <img v-if="filterAppInfo?.icon_id" :src="iconSrc(filterAppInfo.icon_id)" class="qp-chip-ico" />
              <span>{{ filterApp }}</span>
              <button class="qp-chip-x" @click="filterApp = ''"><X :size="10" /></button>
            </span>

            <span v-if="filterTime !== 'all'" class="qp-chip active">
              <span>{{ timeFilterLabel(filterTime) }}</span>
              <button class="qp-chip-x" @click="filterTime = 'all'"><X :size="10" /></button>
            </span>

            <input
              ref="searchInputRef"
              v-model="searchQuery"
              class="qp-search-input"
              placeholder="搜文字、链接、触发词、文件名（支持多词空格）..."
              @compositionstart="isComposing = true"
              @compositionend="isComposing = false"
              @keydown.backspace="onSearchBackspace"
            />

            <span class="qp-match-count mono" :title="`匹配 ${visibleItems.length} / 共 ${scopePool.length} 条`">
              {{ visibleItems.length }}/{{ scopePool.length }}
            </span>

            <button v-if="hasActiveFilter" class="qp-clear-x" title="清空关键词与筛选" @click="resetFilters">
              <X :size="12" />
            </button>

            <button
              class="qp-funnel-btn"
              :class="{ active: filterPopoverOpen || hasStructuredFilter }"
              title="按类型、来源应用、时间筛选"
              @click="filterPopoverOpen = !filterPopoverOpen"
            >
              <SlidersHorizontal :size="13" />
            </button>
          </div>

          <!-- Frosted Glass Filter Popover -->
          <div v-if="filterPopoverOpen" class="qp-filter-popover" @click.stop>
            <div class="qp-fp-row" v-if="boards.length > 0">
              <span class="qp-fp-label">范围</span>
              <div class="qp-fp-opts">
                <button class="qp-fp-opt" :class="{ active: searchScope === 'all' }" @click="searchScope = 'all'">
                  全部分组（含固定）
                </button>
                <button class="qp-fp-opt" :class="{ active: searchScope === 'current' }" @click="searchScope = 'current'">
                  仅当前（{{ activeBoard?.name || '剪贴板' }}）
                </button>
              </div>
            </div>

            <div class="qp-fp-row">
              <span class="qp-fp-label">类型</span>
              <div class="qp-fp-opts">
                <button
                  v-for="k in [
                    { id: 'all', lbl: '全部', cnt: kindCounts.all },
                    { id: 'image', lbl: '图片', cnt: kindCounts.image },
                    { id: 'text', lbl: '文本', cnt: kindCounts.text },
                    { id: 'link', lbl: '链接', cnt: kindCounts.link },
                    { id: 'file', lbl: '文件', cnt: kindCounts.file },
                  ]"
                  :key="k.id"
                  class="qp-fp-opt"
                  :class="{ active: filterKind === k.id }"
                  @click="filterKind = k.id as any"
                >
                  <span>{{ k.lbl }}</span>
                  <span class="qp-fp-cnt mono">{{ k.cnt }}</span>
                </button>
              </div>
            </div>

            <div class="qp-fp-row" v-if="sourceApps.length > 0">
              <span class="qp-fp-label">来源</span>
              <div class="qp-fp-opts">
                <button class="qp-fp-opt" :class="{ active: filterApp === '' }" @click="filterApp = ''">
                  全部来源
                </button>
                <button
                  v-for="app in sourceApps"
                  :key="app.name"
                  class="qp-fp-opt"
                  :class="{ active: filterApp === app.name }"
                  @click="filterApp = filterApp === app.name ? '' : app.name"
                >
                  <img v-if="app.icon_id" :src="iconSrc(app.icon_id)" class="qp-fp-app-ico" />
                  <span>{{ app.name }}</span>
                  <span class="qp-fp-cnt mono">{{ app.count }}</span>
                </button>
              </div>
            </div>

            <div class="qp-fp-row">
              <span class="qp-fp-label">时间</span>
              <div class="qp-fp-opts">
                <button
                  v-for="t in [
                    { id: 'all', lbl: '全部' },
                    { id: 'today', lbl: '今天' },
                    { id: 'yesterday', lbl: '昨天' },
                    { id: '7d', lbl: '近 7 天' },
                  ]"
                  :key="t.id"
                  class="qp-fp-opt"
                  :class="{ active: filterTime === t.id }"
                  @click="filterTime = t.id as any"
                >
                  {{ t.lbl }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Center Tabs: Smoothly collapse to colored dots when search bar is expanded -->
      <nav class="qp-tabs" :class="{ compact: searchOpen }">
        <button
          class="qp-tab"
          :class="{ active: activeTab === 'clipboard' }"
          title="实时剪贴板"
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
        <div v-if="showExpandStatusPill" class="qp-expand-wrap" @click.stop>
          <button
            class="qp-expand-pill"
            :class="expandStatusMode"
            :title="expandStatusMode === 'active'
              ? `全局打字展开运行中（已加载 ${displayExpandRuleCount} 条触发词）`
              : expandStatusMode === 'unauthorized'
                ? '未授予辅助功能权限：点击查看授权引导'
                : 'CGEventTap 监听未就绪：点击查看状态或重新激活'"
            @click="toggleExpandPopover"
          >
            <ShieldAlert v-if="expandStatusMode === 'unauthorized'" :size="13" />
            <Zap v-else-if="expandStatusMode === 'inactive'" :size="12" />
            <span v-else class="qp-status-dot ok" />
            <span v-if="expandStatusMode === 'unauthorized'">未授权</span>
            <span v-else-if="expandStatusMode === 'inactive'">展开未就绪</span>
            <span v-else>{{ displayExpandRuleCount > 0 ? `展开 ${displayExpandRuleCount}` : '展开运行中' }}</span>
          </button>

          <div v-if="expandPopoverOpen" class="qp-expand-popover">
            <div class="qp-exp-head">
              <div class="qp-exp-title">
                <span class="qp-status-dot" :class="expandStatusMode === 'active' ? 'ok' : 'warn'" />
                <span>
                  {{
                    expandStatusMode === 'active'
                      ? 'CGEventTap 运行中'
                      : expandStatusMode === 'unauthorized'
                        ? '辅助功能未授权'
                        : 'CGEventTap 未就绪'
                  }}
                </span>
              </div>
              <span class="qp-exp-count mono">{{ displayExpandRuleCount }} 条规则</span>
            </div>

            <p v-if="expandStatusMode === 'unauthorized'" class="qp-exp-desc">
              前往 <strong>系统设置 → 隐私与安全性 → 辅助功能</strong> 勾选 <strong>Ferry</strong>，即可启用双击自动粘贴与全局打字展开（自动跳过密码框）。
            </p>
            <p v-else-if="expandStatusMode === 'inactive'" class="qp-exp-desc">
              已检测到辅助功能权限，但键盘事件监听尚未激活。可尝试重新激活，或在系统设置中取消后重新勾选 Ferry。
            </p>
            <p v-else class="qp-exp-desc">
              在任意输入框敲出收藏板触发词（如 <code class="mono">;mail</code>）即自动原位展开；支持 <code class="mono">&#123;&#123;date&#125;&#125;</code>、<code class="mono">&#123;&#123;time&#125;&#125;</code>、<code class="mono">&#123;&#123;clipboard&#125;&#125;</code>，自动跳过密码框。
            </p>

            <div class="qp-exp-actions">
              <template v-if="expandStatusMode === 'unauthorized'">
                <button class="qp-action-pill primary" @click="triggerOpenAccessibility">
                  打开辅助功能设置
                </button>
                <button class="qp-action-pill muted" @click="postNative({ action: 'getMeta' })">
                  <RefreshCw :size="12" />
                  <span>刷新状态</span>
                </button>
              </template>
              <template v-else-if="expandStatusMode === 'inactive'">
                <button class="qp-action-pill primary" @click="triggerRetryExpandTap">
                  <Zap :size="12" />
                  <span>重新激活</span>
                </button>
                <button class="qp-action-pill muted" @click="triggerOpenAccessibility">
                  系统设置
                </button>
              </template>
              <template v-else>
                <button class="qp-action-pill" @click="triggerSyncExpandRules">
                  <RefreshCw :size="12" />
                  <span>同步规则</span>
                </button>
                <button class="qp-action-pill muted" @click="expandPopoverOpen = false">
                  收起
                </button>
              </template>
            </div>
          </div>
        </div>

        <button
          v-if="activeBoard && !searchOpen"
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
    <main ref="stripRef" class="qp-strip" @wheel="onStripWheel" @scroll.passive="onStripScroll">
      <div v-if="visibleItems.length === 0" class="qp-empty">
        <template v-if="hasActiveFilter">
          <Filter :size="20" class="qp-empty-ico" />
          <span>没有匹配当前搜索或筛选条件的条目</span>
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
        v-for="(item, idx) in renderedItems"
        :key="item.id"
        :data-card-idx="idx"
        class="qp-card"
        :class="{ selected: idx === selectedIdx, pinned: !!item.pinboard_id }"
        draggable="true"
        @click="selectedIdx = idx"
        @dblclick="triggerCardAction(item, 'paste')"
        @contextmenu="onCardContextMenu($event, item, idx)"
        @dragstart="onDragStart($event, item)"
        @dragend="onDragEnd"
      >
        <!-- Card Header -->
        <div class="qp-card-head" :style="{ background: cardHeaderColor(item) }">
          <div class="qp-card-head-left">
            <template v-if="itemPinboard(item)">
              <span class="qp-card-title">
                <template v-if="searchTokens.length === 0">{{ item.title || kindLabel(item.kind) }}</template>
                <template v-else v-for="(p, pi) in highlightParts(item.title || kindLabel(item.kind))" :key="pi">
                  <mark v-if="p.hit" class="qp-hl-head">{{ p.text }}</mark>
                  <template v-else>{{ p.text }}</template>
                </template>
              </span>
              <span v-if="isGlobalSearchActive && hasActiveFilter" class="qp-board-tag">
                {{ itemPinboard(item)?.name }}
              </span>
            </template>
            <template v-else>
              <span class="qp-card-kind">{{ kindLabel(item.kind) }}</span>
              <span class="qp-card-time">{{ formatRelTime(item.created_at) }}</span>
            </template>
          </div>

          <div class="qp-card-head-right">
            <span v-if="idx < 9" class="qp-num-badge mono" :title="`按 ⌘${idx + 1} 直接粘贴`">
              ⌘{{ idx + 1 }}
            </span>
            <template v-if="!itemPinboard(item)">
              <img
                v-if="item.source_icon_id"
                :src="iconSrc(item.source_icon_id)"
                :alt="item.source_app || ''"
                class="qp-app-icon"
              />
              <span v-else-if="item.source_app || item.source_device" class="qp-app-badge">
                {{ (item.source_app || item.source_device || '').slice(0, 1).toUpperCase() }}
              </span>
            </template>
          </div>
        </div>

        <!-- Card Body -->
        <div class="qp-card-body" :class="{ 'is-img': item.kind === 'image' }">
          <!-- Image Card with Checkerboard & Resolution Pill -->
          <template v-if="item.kind === 'image' && item.image_id">
            <img :src="thumbSrc(item.image_id)" alt="剪贴板图片" class="qp-img-preview" loading="lazy" decoding="async" />
            <span v-if="item.width && item.height" class="qp-res-pill mono">
              {{ item.width }} × {{ item.height }}
            </span>
          </template>

          <!-- Link Card -->
          <template v-else-if="item.kind === 'link'">
            <div class="qp-link-host">
              <Link2 :size="13" />
              <span>
                <template v-if="searchTokens.length === 0">{{ extractDomain(item.text) || '链接' }}</template>
                <template v-else v-for="(p, pi) in highlightParts(extractDomain(item.text) || '链接')" :key="pi">
                  <mark v-if="p.hit" class="qp-hl">{{ p.text }}</mark>
                  <template v-else>{{ p.text }}</template>
                </template>
              </span>
            </div>
            <div class="qp-link-url mono">
              <template v-if="searchTokens.length === 0">{{ item.text }}</template>
              <template v-else v-for="(p, pi) in highlightParts(item.text)" :key="pi">
                <mark v-if="p.hit" class="qp-hl">{{ p.text }}</mark>
                <template v-else>{{ p.text }}</template>
              </template>
            </div>
          </template>

          <!-- File Card -->
          <template v-else-if="item.kind === 'file'">
            <div class="qp-file-box">
              <FileIcon :size="26" class="qp-file-ico" />
              <div class="qp-file-name">
                <template v-for="(p, pi) in highlightParts(item.file_name || '文件')" :key="pi">
                  <mark v-if="p.hit" class="qp-hl">{{ p.text }}</mark>
                  <template v-else>{{ p.text }}</template>
                </template>
              </div>
              <div v-if="item.file_size" class="qp-file-meta mono">{{ fmtBytes(item.file_size) }}</div>
              <div v-if="item.file_path" class="qp-file-path mono">{{ item.file_path }}</div>
            </div>
          </template>

          <!-- Text Card -->
          <template v-else>
            <div class="qp-text-content">
              <template v-if="searchTokens.length === 0">{{ item.text }}</template>
              <template v-else v-for="(p, pi) in highlightParts(item.text)" :key="pi">
                <mark v-if="p.hit" class="qp-hl">{{ p.text }}</mark>
                <template v-else>{{ p.text }}</template>
              </template>
            </div>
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
            <span
              v-if="item.keyword"
              class="qp-kw-badge mono"
              :title="`全局打字触发词：输入 ${item.keyword} 自动展开`"
            >
              <template v-if="searchTokens.length === 0">{{ item.keyword }}</template>
              <template v-else v-for="(p, pi) in highlightParts(item.keyword)" :key="pi">
                <mark v-if="p.hit" class="qp-hl">{{ p.text }}</mark>
                <template v-else>{{ p.text }}</template>
              </template>
            </span>
            <template v-if="!itemPinboard(item) && (item.source_app || item.source_device)">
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
        <span>编辑标题与触发词</span>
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
          <span>{{ editModal.mode === 'create' ? '新建固定片段' : '编辑片段与打字触发词' }}</span>
          <button class="qp-icon-btn" @click="editModal = null"><X :size="14" /></button>
        </div>
        <div class="qp-modal-row">
          <input v-model="editModal.title" class="qp-modal-input" placeholder="自定义标题（可选，如 公司邮箱）" />
          <input
            v-model="editModal.keyword"
            class="qp-modal-input qp-modal-kw mono"
            maxlength="32"
            placeholder="触发词（如 ;mail）"
            title="任意应用敲出此触发词自动展开（建议 ; 或 / 开头）"
          />
        </div>
        <textarea
          v-model="editModal.text"
          class="qp-modal-textarea mono"
          rows="3"
          placeholder="片段正文或命令（支持 {{date}} {{time}} {{clipboard}}）..."
        />
        <div class="qp-modal-foot">
          <div class="qp-modal-vars">
            <span class="qp-var-lbl">变量:</span>
            <button type="button" class="qp-var-chip" @click="insertModalVariable('{{date}}')">+日期</button>
            <button type="button" class="qp-var-chip" @click="insertModalVariable('{{time}}')">+时间</button>
            <button type="button" class="qp-var-chip" @click="insertModalVariable('{{clipboard}}')">+剪贴板</button>
          </div>
          <div class="qp-modal-actions">
            <button class="qp-action-pill muted" @click="editModal = null">取消</button>
            <button class="qp-action-pill primary" @click="saveEditModal">保存</button>
          </div>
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
  background: #f4f6fa !important;
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", sans-serif;
  user-select: none;
  -webkit-font-smoothing: antialiased;
}
@media (prefers-color-scheme: dark) {
  html.quick-panel-mode, body.quick-panel-mode, html.quick-panel-mode #app { background: #181a20 !important; }
}
</style>

<style scoped>
.qp-shell {
  --qp-bg: #f4f6fa;
  --qp-native-tint: rgba(246, 248, 252, 0.34);
  --qp-card: #ffffff;
  --qp-popover: #ffffff;
  --qp-border: rgba(15, 23, 42, 0.12);
  --qp-text: #0f172a;
  --qp-muted: #64748b;
  --qp-pill-bg: rgba(15, 23, 42, 0.07);
  --qp-pill-active: rgba(15, 23, 42, 0.14);
  --qp-checker-a: #f1f5f9;
  --qp-checker-b: #e2e8f0;

  width: 100%;
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--qp-bg);
  border-top: 1px solid var(--qp-border);
  color: var(--qp-text);
  outline: none;
  position: relative;
  box-sizing: border-box;
}

/* Native macOS NSPanel provides hardware NSVisualEffectView vibrancy behind WKWebView:
   NO CSS backdrop-filter needed (zero GPU blur lag & zero opaque/translucent scroll flicker!) */
.qp-shell.native-glass {
  background: var(--qp-native-tint);
}

@media (prefers-color-scheme: dark) {
  .qp-shell {
    --qp-bg: #181a20;
    --qp-native-tint: rgba(24, 26, 32, 0.32);
    --qp-card: #22252e;
    --qp-popover: #262a34;
    --qp-border: rgba(255, 255, 255, 0.12);
    --qp-text: #f1f5f9;
    --qp-muted: #94a3b8;
    --qp-pill-bg: rgba(255, 255, 255, 0.09);
    --qp-pill-active: rgba(255, 255, 255, 0.18);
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
  position: relative;
  z-index: 40;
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

/* Search Box + Chips + Popover */
.qp-search-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.qp-search-box {
  display: flex;
  align-items: center;
  gap: 5px;
  background: var(--qp-card);
  border: 1px solid var(--qp-border);
  border-radius: 9px;
  padding: 0 6px 0 7px;
  height: 30px;
  min-width: 320px;
  max-width: 560px;
  transition: border-color 0.14s, box-shadow 0.14s;
}
.qp-search-box:focus-within {
  border-color: #0A84FF;
  box-shadow: 0 0 0 2px rgba(10, 132, 255, 0.18);
}

.qp-chip {
  height: 20px;
  padding: 0 6px;
  border-radius: 5px;
  border: none;
  font-size: 11px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  white-space: nowrap;
}
.qp-chip.scope {
  background: var(--qp-pill-bg);
  color: var(--qp-muted);
  cursor: pointer;
}
.qp-chip.scope:hover {
  background: var(--qp-pill-active);
  color: var(--qp-text);
}
.qp-chip.active {
  background: rgba(10, 132, 255, 0.15);
  color: #0A84FF;
}
.qp-chip-ico {
  width: 13px;
  height: 13px;
  border-radius: 3px;
  object-fit: cover;
}
.qp-chip-x {
  border: none;
  background: transparent;
  color: inherit;
  padding: 0;
  display: inline-flex;
  cursor: pointer;
  opacity: 0.75;
}
.qp-chip-x:hover { opacity: 1; }

.qp-search-input {
  flex: 1;
  min-width: 110px;
  border: none;
  outline: none;
  background: transparent;
  color: var(--qp-text);
  font-size: 12.5px;
}

.qp-match-count {
  font-size: 10.5px;
  color: var(--qp-muted);
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--qp-pill-bg);
  flex-shrink: 0;
}

.qp-clear-x, .qp-funnel-btn {
  width: 22px;
  height: 22px;
  border-radius: 5px;
  border: none;
  background: transparent;
  color: var(--qp-muted);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.qp-clear-x:hover, .qp-funnel-btn:hover {
  background: var(--qp-pill-bg);
  color: var(--qp-text);
}
.qp-funnel-btn.active {
  background: #0A84FF;
  color: #fff;
}

/* Frosted Glass Filter Popover */
.qp-filter-popover {
  position: absolute;
  top: 38px;
  left: 0;
  width: 470px;
  max-width: 82vw;
  padding: 11px 12px;
  border-radius: 12px;
  background: var(--qp-popover);
  border: 1px solid var(--qp-border);
  box-shadow: 0 12px 34px rgba(0, 0, 0, 0.22);
  display: flex;
  flex-direction: column;
  gap: 9px;
  z-index: 75;
}
.qp-fp-row {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}
.qp-fp-label {
  width: 32px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--qp-muted);
  line-height: 24px;
  flex-shrink: 0;
}
.qp-fp-opts {
  flex: 1;
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}
.qp-fp-opt {
  height: 24px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid transparent;
  background: var(--qp-pill-bg);
  color: var(--qp-text);
  font-size: 11.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  white-space: nowrap;
}
.qp-fp-opt:hover {
  background: var(--qp-pill-active);
}
.qp-fp-opt.active {
  background: #0A84FF;
  color: #fff;
}
.qp-fp-cnt {
  font-size: 10px;
  opacity: 0.72;
}
.qp-fp-app-ico {
  width: 14px;
  height: 14px;
  border-radius: 3px;
  object-fit: cover;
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

.qp-expand-wrap {
  position: relative;
  display: inline-flex;
  align-items: center;
}
.qp-expand-pill {
  height: 26px;
  padding: 0 9px;
  border-radius: 7px;
  border: 1px solid transparent;
  font-size: 11.5px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  white-space: nowrap;
}
.qp-expand-pill.active {
  background: rgba(34, 197, 94, 0.14);
  border-color: rgba(34, 197, 94, 0.3);
  color: #16a34a;
}
.qp-expand-pill.unauthorized,
.qp-expand-pill.inactive {
  background: rgba(245, 158, 11, 0.16);
  border-color: rgba(245, 158, 11, 0.32);
  color: #d97706;
}
@media (prefers-color-scheme: dark) {
  .qp-expand-pill.active { color: #4ade80; }
  .qp-expand-pill.unauthorized,
  .qp-expand-pill.inactive { color: #fbbf24; }
}
.qp-status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}
.qp-status-dot.ok {
  background: #22c55e;
  box-shadow: 0 0 0 2px rgba(34, 197, 94, 0.22);
}
.qp-status-dot.warn {
  background: #f59e0b;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.24);
}
.qp-expand-popover {
  position: absolute;
  top: 34px;
  right: 0;
  width: 308px;
  max-width: 82vw;
  padding: 11px 12px;
  border-radius: 11px;
  background: var(--qp-popover);
  border: 1px solid var(--qp-border);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.24);
  display: flex;
  flex-direction: column;
  gap: 8px;
  z-index: 80;
}
.qp-exp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.qp-exp-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 700;
  color: var(--qp-text);
}
.qp-exp-count {
  font-size: 11px;
  color: var(--qp-muted);
  padding: 1px 6px;
  border-radius: 5px;
  background: var(--qp-pill-bg);
}
.qp-exp-desc {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--qp-muted);
}
.qp-exp-desc code {
  padding: 0 3px;
  border-radius: 3px;
  background: var(--qp-pill-bg);
  color: var(--qp-text);
}
.qp-exp-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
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
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.07);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  cursor: pointer;
  contain: layout style paint;
}
.qp-card:hover {
  border-color: rgba(10, 132, 255, 0.55);
}
.qp-card.selected {
  border: 2.5px solid #0A84FF;
  box-shadow: 0 0 0 2px rgba(10, 132, 255, 0.22);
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
.qp-card-head-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.qp-card-kind, .qp-card-title {
  font-size: 13px;
  font-weight: 700;
  line-height: 1.25;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.qp-card-time, .qp-board-tag {
  font-size: 10.5px;
  opacity: 0.88;
  line-height: 1.2;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.qp-num-badge {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 4px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.22);
  color: rgba(255, 255, 255, 0.92);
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
  top: 8px;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.72);
  color: #fff;
  font-size: 10.5px;
}

/* Search Highlight Marks */
.qp-hl {
  background: rgba(250, 204, 21, 0.45);
  color: inherit;
  border-radius: 3px;
  padding: 0 1px;
}
.qp-hl-head {
  background: rgba(255, 255, 255, 0.34);
  color: #fff;
  border-radius: 3px;
  padding: 0 2px;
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
  display: inline-flex;
  align-items: center;
  gap: 4px;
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
.qp-kw-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 5px;
  margin-left: 5px;
  border-radius: 5px;
  font-size: 10.5px;
  font-weight: 600;
  color: #0a84ff;
  background: rgba(10, 132, 255, 0.12);
  border: 1px solid rgba(10, 132, 255, 0.28);
  max-width: 96px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: middle;
}
.qp-modal {
  width: 470px;
  max-width: 92vw;
  background: var(--qp-card);
  border: 1px solid var(--qp-border);
  border-radius: 12px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.25);
}
.qp-modal-row {
  display: flex;
  gap: 8px;
}
.qp-modal-kw {
  width: 168px;
  flex-shrink: 0;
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
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.qp-modal-vars {
  display: flex;
  align-items: center;
  gap: 5px;
}
.qp-var-lbl {
  font-size: 11px;
  color: var(--qp-muted);
}
.qp-var-chip {
  border: 1px solid var(--qp-border);
  background: var(--qp-pill-bg);
  color: var(--qp-text);
  border-radius: 6px;
  padding: 2px 7px;
  font-size: 11px;
  cursor: pointer;
}
.qp-var-chip:hover {
  background: var(--qp-pill-active);
}
.qp-modal-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
</style>
