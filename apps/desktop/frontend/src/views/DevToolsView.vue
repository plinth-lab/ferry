<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref } from 'vue'
import {
  NButton,
  NCheckbox,
  NInput,
  NModal,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui'
import {
  Check,
  Copy,
  Eye,
  EyeOff,
  FileCode2,
  Layers,
  Lock,
  Pencil,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Square,
  Star,
  Trash2,
  X,
  Zap,
} from 'lucide-vue-next'
import { api } from '../api/ferry'

interface HostsProfile {
  id: string
  name: string
  color?: string
  enabled: boolean
  entries?: Record<string, string>
  raw_text?: string
  updated_at?: number
}

interface SystemHostsInfo {
  path: string
  content: string
  entry_count: number
  truncated?: boolean
  error?: string
}

interface HostsPayload {
  hosts_enabled: boolean
  profiles: HostsProfile[]
  effective_hosts: Record<string, string>
  effective_count: number
  system_hosts?: SystemHostsInfo
}

interface ListeningPort {
  port: number
  protocol: string
  address: string
  exposed: boolean
  pid: number
  ppid?: number
  process: string
  user?: string
  uid: number
  command?: string
  category: string
  is_ferry: boolean
  protected: boolean
  protect_reason?: string
  watched: boolean
}

interface SentinelSlot {
  port: number
  status: 'occupied' | 'free'
  listeners?: ListeningPort[]
}

interface PortSnapshot {
  scanned_at: number
  host_os: string
  listeners: ListeningPort[]
  sentinel: SentinelSlot[]
  ferry_ports: number[]
  total_count: number
  exposed_count: number
  warning?: string
}

const emit = defineEmits<{ (e: 'changed'): void }>()
const msg = useMessage()

const subTab = ref<'hosts' | 'ports'>('hosts')

// ---- Tab 1: Multi-Hosts State ----
const hostsLoading = ref(false)
const hostsBusy = ref(false)
const hostsEnabled = ref(false)
const profiles = ref<HostsProfile[]>([])
const effectiveHosts = ref<Record<string, string>>({})
const systemHosts = ref<SystemHostsInfo | null>(null)
const showSystemHosts = ref(false)

const PROFILE_COLORS = [
  { id: 'blue', hex: '#3B82F6', label: '蓝' },
  { id: 'green', hex: '#22C55E', label: '绿' },
  { id: 'orange', hex: '#F97316', label: '橙' },
  { id: 'purple', hex: '#A855F7', label: '紫' },
  { id: 'red', hex: '#EF4444', label: '红' },
  { id: 'teal', hex: '#14B8A6', label: '青' },
]

function colorHex(id?: string): string {
  return PROFILE_COLORS.find(c => c.id === id)?.hex || '#3B82F6'
}

const editorOpen = ref(false)
const editorSaving = ref(false)
const editorError = ref('')
const draftProfile = ref<{
  id: string
  name: string
  color: string
  enabled: boolean
  raw_text: string
}>({
  id: '',
  name: '',
  color: 'blue',
  enabled: true,
  raw_text: '',
})

const deleteTarget = ref<HostsProfile | null>(null)
const deletingProfile = ref(false)

const effectiveRows = computed(() =>
  Object.entries(effectiveHosts.value || {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([host, ip]) => ({ host, ip }))
)

const activeProfileCount = computed(() => profiles.value.filter(p => p.enabled).length)

const draftParsedLineCount = computed(() => {
  let count = 0
  for (const raw of draftProfile.value.raw_text.split(/\r?\n/)) {
    const clean = raw.replace(/#.*/, '').trim()
    if (!clean) continue
    const parts = clean.split(/\s+/)
    if (parts.length >= 2) count += parts.length - 1
  }
  return count
})

function applyHostsPayload(data: HostsPayload) {
  hostsEnabled.value = !!data.hosts_enabled
  profiles.value = data.profiles || []
  effectiveHosts.value = data.effective_hosts || {}
  if (data.system_hosts) systemHosts.value = data.system_hosts
}

let loadHostsInFlight: Promise<void> | null = null
let hostsLoaded = false

function loadHosts(): Promise<void> {
  if (loadHostsInFlight) return loadHostsInFlight
  hostsLoading.value = true
  loadHostsInFlight = (async () => {
    try {
      const data = await api<HostsPayload>('/api/devtools/hosts')
      applyHostsPayload(data)
      hostsLoaded = true
    } catch (e: any) {
      msg.error(e.message)
    } finally {
      hostsLoading.value = false
      loadHostsInFlight = null
    }
  })()
  return loadHostsInFlight
}

async function toggleGlobalHosts(val: boolean) {
  if (hostsBusy.value) return
  hostsBusy.value = true
  try {
    const data = await api<HostsPayload>('/api/devtools/hosts/toggle', {
      method: 'POST',
      body: JSON.stringify({ enabled: val }),
    })
    applyHostsPayload(data)
    msg.success(val ? '已开启 Hosts 覆写并热重载' : '已关闭 Hosts 覆写')
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    hostsBusy.value = false
  }
}

function openCreateProfile(presetName = '', presetColor = 'blue', presetText = '') {
  editorError.value = ''
  draftProfile.value = {
    id: '',
    name: presetName,
    color: presetColor,
    enabled: true,
    raw_text: presetText || '# 示例：IP  域名（支持多域名与 *.dev.local 通配符）\n127.0.0.1  api.dev.local',
  }
  editorOpen.value = true
}

function openEditProfile(hp: HostsProfile) {
  editorError.value = ''
  const raw = (hp.raw_text || '').trim()
    ? hp.raw_text!
    : Object.entries(hp.entries || {})
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([h, ip]) => `${ip}  ${h}`)
        .join('\n')
  draftProfile.value = {
    id: hp.id,
    name: hp.name,
    color: hp.color || 'blue',
    enabled: hp.enabled,
    raw_text: raw,
  }
  editorOpen.value = true
}

async function saveProfile() {
  const name = draftProfile.value.name.trim()
  if (!name) {
    editorError.value = '请填写环境名称'
    return
  }
  editorSaving.value = true
  editorError.value = ''
  try {
    const data = await api<HostsPayload>('/api/devtools/hosts/profiles', {
      method: 'POST',
      body: JSON.stringify({
        id: draftProfile.value.id || undefined,
        name,
        color: draftProfile.value.color,
        enabled: draftProfile.value.enabled,
        raw_text: draftProfile.value.raw_text,
      }),
    })
    applyHostsPayload(data)
    editorOpen.value = false
    msg.success(`环境「${name}」已保存并热重载`)
    emit('changed')
  } catch (e: any) {
    editorError.value = e.message || '保存失败'
  } finally {
    editorSaving.value = false
  }
}

async function activateProfile(hp: HostsProfile, exclusive: boolean, enabled?: boolean) {
  if (hostsBusy.value) return
  hostsBusy.value = true
  try {
    const data = await api<HostsPayload>(
      `/api/devtools/hosts/profiles/${encodeURIComponent(hp.id)}/activate`,
      {
        method: 'POST',
        body: JSON.stringify(exclusive ? { exclusive: true } : { exclusive: false, enabled }),
      }
    )
    applyHostsPayload(data)
    if (exclusive) {
      msg.success(`已一键切换至「${hp.name}」（生效 ${data.effective_count} 条）`)
    } else {
      msg.success(enabled ? `已叠加启用「${hp.name}」` : `已停用「${hp.name}」`)
    }
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    hostsBusy.value = false
  }
}

async function confirmDeleteProfile() {
  const hp = deleteTarget.value
  if (!hp) return
  deletingProfile.value = true
  try {
    const data = await api<HostsPayload>(
      `/api/devtools/hosts/profiles/${encodeURIComponent(hp.id)}`,
      { method: 'DELETE' }
    )
    applyHostsPayload(data)
    deleteTarget.value = null
    msg.success(`已删除环境「${hp.name}」`)
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    deletingProfile.value = false
  }
}

function previewEntries(hp: HostsProfile): Array<{ host: string; ip: string }> {
  return Object.entries(hp.entries || {})
    .sort(([a], [b]) => a.localeCompare(b))
    .slice(0, 3)
    .map(([host, ip]) => ({ host, ip }))
}

function entryCount(hp: HostsProfile): number {
  return Object.keys(hp.entries || {}).length
}

// ---- Tab 2: Local Port Sentinel State ----
const portsLoading = ref(false)
const portSnap = ref<PortSnapshot | null>(null)
const portSearch = ref('')
const portCategory = ref<'all' | 'watched' | 'exposed' | 'dev' | 'database' | 'ferry'>('all')
const sentinelInput = ref('')
const sentinelBusy = ref(false)
const autoRefresh = ref(false)
let refreshTimer: number | null = null
let viewActive = true
let skipInitialActivate = false
let loadPortsInFlight: Promise<void> | null = null

const killTarget = ref<ListeningPort | null>(null)
const killForce = ref(false)
const killingPid = ref(false)

const QUICK_SENTINEL_PORTS = [3000, 5173, 8080, 3306, 6379]

const watchedPortSet = computed(() => {
  const s = new Set<number>()
  for (const slot of portSnap.value?.sentinel || []) s.add(slot.port)
  return s
})

const filteredListeners = computed<ListeningPort[]>(() => {
  const list = portSnap.value?.listeners || []
  const q = portSearch.value.trim().toLowerCase()
  return list.filter(l => {
    if (portCategory.value === 'watched' && !l.watched) return false
    if (portCategory.value === 'exposed' && !l.exposed) return false
    if (portCategory.value === 'dev' && l.category !== 'dev' && l.category !== 'web') return false
    if (portCategory.value === 'database' && l.category !== 'database') return false
    if (portCategory.value === 'ferry' && !l.is_ferry) return false
    if (!q) return true
    return (
      String(l.port).includes(q) ||
      String(l.pid).includes(q) ||
      (l.process || '').toLowerCase().includes(q) ||
      (l.command || '').toLowerCase().includes(q) ||
      (l.address || '').toLowerCase().includes(q) ||
      (l.user || '').toLowerCase().includes(q)
    )
  })
})

function categoryLabel(cat: string): string {
  switch (cat) {
    case 'ferry': return 'Ferry'
    case 'dev': return '开发'
    case 'web': return 'Web'
    case 'database': return '数据库'
    case 'system': return '系统'
    default: return '其他'
  }
}

function categoryTagType(cat: string): 'info' | 'success' | 'warning' | 'error' | 'default' {
  switch (cat) {
    case 'ferry': return 'info'
    case 'dev': return 'success'
    case 'web': return 'success'
    case 'database': return 'warning'
    default: return 'default'
  }
}

function loadPorts(silent = false): Promise<void> {
  if (loadPortsInFlight) return loadPortsInFlight
  if (!silent) portsLoading.value = true
  loadPortsInFlight = (async () => {
    try {
      portSnap.value = await api<PortSnapshot>('/api/devtools/ports')
    } catch (e: any) {
      if (!silent) msg.error(e.message)
    } finally {
      if (!silent) portsLoading.value = false
      loadPortsInFlight = null
    }
  })()
  return loadPortsInFlight
}

async function toggleWatchPort(port: number) {
  if (sentinelBusy.value) return
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    msg.warning('请输入 1-65535 之间的有效端口号')
    return
  }
  sentinelBusy.value = true
  const isWatched = watchedPortSet.value.has(port)
  try {
    const res = await api<{ snapshot?: PortSnapshot }>('/api/devtools/ports/sentinel', {
      method: 'POST',
      body: JSON.stringify(isWatched ? { remove: port } : { add: port }),
    })
    if (res.snapshot) portSnap.value = res.snapshot
    else await loadPorts(true)
    msg.success(isWatched ? `已取消关注 :${port}` : `已将 :${port} 加入哨兵关注`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    sentinelBusy.value = false
  }
}

async function addSentinelFromInput() {
  const num = Number(sentinelInput.value.trim())
  if (!Number.isInteger(num) || num < 1 || num > 65535) {
    msg.warning('请输入 1-65535 之间的端口号')
    return
  }
  sentinelInput.value = ''
  if (watchedPortSet.value.has(num)) {
    portSearch.value = String(num)
    return
  }
  await toggleWatchPort(num)
}

function openKillConfirm(l: ListeningPort) {
  if (l.protected) {
    msg.warning(l.protect_reason || '受保护进程，禁止终止')
    return
  }
  killForce.value = false
  killTarget.value = l
}

async function confirmKillProcess() {
  const target = killTarget.value
  if (!target) return
  killingPid.value = true
  try {
    const res = await api<{ snapshot?: PortSnapshot }>('/api/devtools/ports/kill', {
      method: 'POST',
      body: JSON.stringify({
        pid: target.pid,
        port: target.port,
        force: killForce.value,
      }),
    })
    if (res.snapshot) portSnap.value = res.snapshot
    else await loadPorts(true)
    killTarget.value = null
    msg.success(`已向 ${target.process} (PID ${target.pid}, :${target.port}) 发送${killForce.value ? '强制终止' : '优雅停止'}信号`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    killingPid.value = false
  }
}

async function copyText(text: string, tip: string) {
  try {
    await navigator.clipboard.writeText(text)
    msg.success(tip)
  } catch {
    msg.error('复制失败')
  }
}

function switchTab(next: 'hosts' | 'ports') {
  subTab.value = next
  if (next === 'ports' && !portSnap.value) {
    loadPorts()
  } else if (next === 'hosts' && !hostsLoaded) {
    loadHosts()
  }
}

function syncRefreshTimer() {
  if (refreshTimer !== null) {
    window.clearInterval(refreshTimer)
    refreshTimer = null
  }
  if (autoRefresh.value && viewActive) {
    refreshTimer = window.setInterval(() => {
      if (!document.hidden && subTab.value === 'ports') {
        loadPorts(true)
      }
    }, 5000)
  }
}

function onToggleAutoRefresh(val: boolean) {
  autoRefresh.value = val
  syncRefreshTimer()
  if (val && subTab.value === 'ports') {
    loadPorts(true)
  }
}

onMounted(() => {
  viewActive = true
  skipInitialActivate = true
  if (subTab.value === 'hosts') loadHosts()
  else loadPorts()
  syncRefreshTimer()
})

onActivated(() => {
  if (skipInitialActivate) {
    skipInitialActivate = false
    return
  }
  viewActive = true
  syncRefreshTimer()
  if (subTab.value === 'hosts') loadHosts()
  else loadPorts(true)
})

onDeactivated(() => {
  viewActive = false
  skipInitialActivate = false
  syncRefreshTimer()
})

onUnmounted(() => {
  viewActive = false
  skipInitialActivate = false
  syncRefreshTimer()
})
</script>

<template>
  <div class="dt-page">
    <!-- Top Segmented Switcher -->
    <div class="dt-head-bar">
      <div class="seg-tabs">
        <button class="seg-btn" data-testid="devtools-tab-hosts" :class="{ active: subTab === 'hosts' }" @click="switchTab('hosts')">
          <Layers :size="14" />
          <span>Hosts 环境切换</span>
          <span class="seg-count">{{ activeProfileCount }}/{{ profiles.length }}</span>
        </button>
        <button class="seg-btn" data-testid="devtools-tab-ports" :class="{ active: subTab === 'ports' }" @click="switchTab('ports')">
          <Radio :size="14" />
          <span>本地端口哨兵</span>
          <span v-if="portSnap" class="seg-count">{{ portSnap.total_count }}</span>
        </button>
      </div>

      <div v-if="subTab === 'hosts'" class="row-gap">
        <div class="inline-switch">
          <span class="muted">Hosts 覆写</span>
          <NSwitch data-testid="devtools-hosts-toggle" :value="hostsEnabled" :loading="hostsBusy" size="small" @update:value="toggleGlobalHosts" />
        </div>
        <NButton data-testid="devtools-hosts-system-btn" size="small" secondary @click="showSystemHosts = !showSystemHosts">
          <template #icon>
            <EyeOff v-if="showSystemHosts" :size="13" />
            <Eye v-else :size="13" />
          </template>
          系统 Hosts
        </NButton>
        <NButton data-testid="devtools-hosts-create-btn" size="small" type="primary" @click="openCreateProfile()">
          <template #icon><Plus :size="13" /></template>
          新建环境
        </NButton>
      </div>

      <div v-else class="row-gap">
        <div class="inline-switch">
          <span class="muted">5s 刷新</span>
          <NSwitch data-testid="devtools-ports-autorefresh-toggle" :value="autoRefresh" size="small" @update:value="onToggleAutoRefresh" />
        </div>
        <NButton data-testid="devtools-ports-scan-btn" size="small" secondary :loading="portsLoading" @click="loadPorts()">
          <template #icon><RefreshCw :size="13" /></template>
          立即扫描
        </NButton>
      </div>
    </div>

    <!-- ==================== TAB 1: MULTI-HOSTS ==================== -->
    <template v-if="subTab === 'hosts'">
      <!-- Quick starter strip when no profiles exist yet -->
      <div v-if="!hostsLoading && profiles.length === 0" class="card empty-card">
        <div class="empty-title">暂无多套 Hosts 环境</div>
        <div class="muted" style="margin-bottom: 12px">
          通过 Ferry 内核 DNS 热注入 Hosts，零 root 修改系统 <span class="mono">/etc/hosts</span>，支持一键独占切换或多组叠加生效。
        </div>
        <div class="row-gap" style="justify-content: center; flex-wrap: wrap">
          <NButton size="small" type="primary" @click="openCreateProfile('本地联调', 'blue', '127.0.0.1  api.dev.local\n127.0.0.1  web.dev.local')">
            <template #icon><Plus :size="13" /></template>
            创建「本地联调」
          </NButton>
          <NButton size="small" secondary @click="openCreateProfile('测试环境', 'orange', '192.168.1.100  api.dev.local\n192.168.1.100  *.test.local')">
            创建「测试环境」
          </NButton>
          <NButton size="small" secondary @click="openCreateProfile('预发环境', 'purple', '10.0.10.20  api.dev.local')">
            创建「预发环境」
          </NButton>
        </div>
      </div>

      <!-- Profiles Grid -->
      <div v-else class="env-grid">
        <div
          v-for="hp in profiles"
          :key="hp.id"
          class="env-card"
          :class="{ active: hostsEnabled && hp.enabled }"
        >
          <div class="env-top">
            <div class="env-title-row">
              <span class="env-dot" :style="{ background: colorHex(hp.color) }" />
              <span class="env-name">{{ hp.name }}</span>
              <NTag size="tiny" :bordered="false" :type="hostsEnabled && hp.enabled ? 'success' : 'default'">
                {{ hostsEnabled && hp.enabled ? '生效中' : hp.enabled ? '已勾选(总开关关)' : '未启用' }}
              </NTag>
            </div>
            <NSwitch
              size="small"
              :value="hp.enabled"
              :disabled="hostsBusy"
              title="多环境叠加开关"
              @update:value="(v: boolean) => activateProfile(hp, false, v)"
            />
          </div>

          <div class="env-preview mono">
            <div v-if="entryCount(hp) === 0" class="muted">（暂无映射条目）</div>
            <template v-else>
              <div v-for="row in previewEntries(hp)" :key="row.host" class="env-line">
                <span class="env-host">{{ row.host }}</span>
                <span class="muted">→</span>
                <span class="env-ip">{{ row.ip }}</span>
              </div>
              <div v-if="entryCount(hp) > 3" class="muted" style="font-size: 11px">
                + 其余 {{ entryCount(hp) - 3 }} 条映射
              </div>
            </template>
          </div>

          <div class="env-foot">
            <span class="muted" style="font-size: 11.5px">{{ entryCount(hp) }} 条映射</span>
            <div class="row-gap">
              <NButton
                size="tiny"
                :type="hostsEnabled && hp.enabled && activeProfileCount === 1 ? 'success' : 'primary'"
                secondary
                :disabled="hostsBusy"
                title="仅启用此环境并停用其他环境"
                @click="activateProfile(hp, true)"
              >
                <template #icon>
                  <Check v-if="hostsEnabled && hp.enabled && activeProfileCount === 1" :size="12" />
                  <Zap v-else :size="12" />
                </template>
                {{ hostsEnabled && hp.enabled && activeProfileCount === 1 ? '当前环境' : '一键切换' }}
              </NButton>
              <NButton size="tiny" quaternary title="编辑规则" @click="openEditProfile(hp)">
                <template #icon><Pencil :size="12" /></template>
              </NButton>
              <NButton size="tiny" quaternary type="error" title="删除环境" @click="deleteTarget = hp">
                <template #icon><Trash2 :size="12" /></template>
              </NButton>
            </div>
          </div>
        </div>
      </div>

      <!-- Effective Merged Hosts Preview -->
      <div class="card">
        <div class="card-head">
          <div class="row-gap">
            <div class="card-title">当前内核生效映射</div>
            <NTag size="tiny" :bordered="false" :type="hostsEnabled && effectiveRows.length > 0 ? 'success' : 'default'">
              {{ hostsEnabled ? `已生效 ${effectiveRows.length} 条` : '覆写已关闭' }}
            </NTag>
          </div>
          <span class="muted" style="font-size: 11.5px">多组同时开启时，靠后环境覆盖同名域名；系统 /etc/hosts 始终保留</span>
        </div>

        <div v-if="!hostsEnabled || effectiveRows.length === 0" class="empty-inline">
          {{ hostsEnabled ? '当前没有启用的 Hosts 映射条目。' : 'Hosts 覆写总开关已关闭，仅使用系统 /etc/hosts。' }}
        </div>
        <div v-else class="eff-grid mono">
          <div v-for="row in effectiveRows" :key="row.host" class="eff-row">
            <span class="eff-host">{{ row.host }}</span>
            <span class="muted">→</span>
            <span class="eff-ip">{{ row.ip }}</span>
          </div>
        </div>
      </div>

      <!-- Collapsible Read-Only System /etc/hosts -->
      <div v-if="showSystemHosts && systemHosts" class="card">
        <div class="card-head">
          <div class="row-gap">
            <FileCode2 :size="14" />
            <div class="card-title">系统 Hosts（只读预览）</div>
            <NTag size="tiny" :bordered="false" class="mono">{{ systemHosts.path }}</NTag>
            <NTag size="tiny" :bordered="false">{{ systemHosts.entry_count }} 条</NTag>
          </div>
          <NButton size="tiny" quaternary @click="showSystemHosts = false">收起</NButton>
        </div>
        <div v-if="systemHosts.error" class="muted">读取失败：{{ systemHosts.error }}</div>
        <pre v-else class="sys-hosts-pre mono">{{ systemHosts.content }}</pre>
      </div>
    </template>

    <!-- ==================== TAB 2: PORT SENTINEL ==================== -->
    <template v-else>
      <!-- Watched Sentinel Strip -->
      <div class="card">
        <div class="card-head">
          <div class="row-gap">
            <div class="card-title">哨兵关注端口</div>
            <NTag size="tiny" :bordered="false">{{ portSnap?.sentinel?.length || 0 }} 个</NTag>
          </div>
          <div class="row-gap">
            <NInput
              v-model:value="sentinelInput"
              size="tiny"
              placeholder="添加端口号，如 3000"
              style="width: 150px"
              @keyup.enter="addSentinelFromInput"
            />
            <NButton data-testid="devtools-ports-watch-btn" size="tiny" type="primary" :loading="sentinelBusy" @click="addSentinelFromInput">
              <template #icon><Plus :size="12" /></template>
              关注
            </NButton>
          </div>
        </div>

        <div class="sentinel-strip">
          <div
            v-for="slot in portSnap?.sentinel || []"
            :key="slot.port"
            class="sentinel-pill"
            :class="slot.status"
            @click="portSearch = String(slot.port)"
          >
            <span class="s-dot" :class="slot.status" />
            <span class="mono s-port">:{{ slot.port }}</span>
            <span v-if="slot.status === 'occupied' && slot.listeners?.length" class="s-proc">
              {{ slot.listeners[0].process }} ({{ slot.listeners[0].pid }})
            </span>
            <span v-else class="muted">空闲</span>
            <button
              class="s-del"
              title="取消关注"
              @click.stop="toggleWatchPort(slot.port)"
            >
              <X :size="11" />
            </button>
          </div>

          <div v-if="(portSnap?.sentinel?.length || 0) === 0" class="muted" style="font-size: 12px">
            快速关注常用端口：
          </div>
          <button
            v-for="qp in QUICK_SENTINEL_PORTS.filter(p => !watchedPortSet.has(p))"
            :key="qp"
            class="quick-port-chip mono"
            @click="toggleWatchPort(qp)"
          >
            + :{{ qp }}
          </button>
        </div>
      </div>

      <!-- Listening Ports Table -->
      <div class="card">
        <div class="port-toolbar">
          <NInput
            v-model:value="portSearch"
            size="small"
            clearable
            placeholder="搜索端口 / 进程名 / PID / 命令行..."
            style="max-width: 280px"
          >
            <template #prefix><Search :size="13" /></template>
          </NInput>

          <div class="filter-chips">
            <button class="f-chip" :class="{ active: portCategory === 'all' }" @click="portCategory = 'all'">
              全部 ({{ portSnap?.total_count || 0 }})
            </button>
            <button class="f-chip" :class="{ active: portCategory === 'watched' }" @click="portCategory = 'watched'">
              已关注
            </button>
            <button class="f-chip" :class="{ active: portCategory === 'exposed' }" @click="portCategory = 'exposed'">
              LAN 外露 ({{ portSnap?.exposed_count || 0 }})
            </button>
            <button class="f-chip" :class="{ active: portCategory === 'dev' }" @click="portCategory = 'dev'">
              开发 / Web
            </button>
            <button class="f-chip" :class="{ active: portCategory === 'database' }" @click="portCategory = 'database'">
              数据库
            </button>
            <button class="f-chip" :class="{ active: portCategory === 'ferry' }" @click="portCategory = 'ferry'">
              Ferry
            </button>
          </div>
        </div>

        <div v-if="portSnap?.warning" class="empty-inline">{{ portSnap.warning }}</div>
        <div v-else-if="filteredListeners.length === 0" class="empty-inline">
          未匹配到监听中的本地 TCP 端口。
        </div>
        <div v-else class="port-table-wrap">
          <table class="port-table">
            <thead>
              <tr>
                <th style="width: 175px">端口与绑定</th>
                <th style="width: 185px">进程 / PID</th>
                <th>命令行</th>
                <th style="width: 112px; text-align: right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="l in filteredListeners" :key="`${l.port}-${l.protocol}-${l.address}-${l.pid}`">
                <td>
                  <div class="port-cell">
                    <button
                      class="star-btn"
                      :class="{ on: l.watched }"
                      :title="l.watched ? '取消哨兵关注' : '加入哨兵关注'"
                      @click="toggleWatchPort(l.port)"
                    >
                      <Star :size="13" :fill="l.watched ? 'currentColor' : 'none'" />
                    </button>
                    <span class="mono port-num">:{{ l.port }}</span>
                    <NTag size="tiny" :bordered="false" :type="l.exposed ? 'warning' : 'default'">
                      {{ l.exposed ? 'LAN' : '本机' }}
                    </NTag>
                  </div>
                  <div class="muted mono sub-line">{{ l.address }} · {{ l.protocol }}</div>
                </td>
                <td>
                  <div class="proc-cell">
                    <span class="proc-name">{{ l.process || 'unknown' }}</span>
                    <NTag size="tiny" :bordered="false" :type="categoryTagType(l.category)">
                      {{ categoryLabel(l.category) }}
                    </NTag>
                  </div>
                  <div class="muted mono sub-line">PID {{ l.pid }}<span v-if="l.user"> · {{ l.user }}</span></div>
                </td>
                <td>
                  <div class="cmd-cell mono" :title="l.command || l.process">
                    {{ l.command || '--' }}
                  </div>
                </td>
                <td style="text-align: right">
                  <div class="row-gap" style="justify-content: flex-end">
                    <NButton
                      size="tiny"
                      quaternary
                      title="复制进程与端口信息"
                      @click="copyText(`lsof -i :${l.port} # ${l.process} (PID ${l.pid})`, `已复制 :${l.port} 诊断命令`)"
                    >
                      <template #icon><Copy :size="12" /></template>
                    </NButton>
                    <NButton
                      v-if="l.protected"
                      size="tiny"
                      quaternary
                      disabled
                      :title="l.protect_reason || '受保护进程'"
                    >
                      <template #icon><Lock :size="12" /></template>
                      保护
                    </NButton>
                    <NButton
                      v-else
                      size="tiny"
                      secondary
                      type="error"
                      title="优雅停止该进程 (SIGTERM)"
                      @click="openKillConfirm(l)"
                    >
                      <template #icon><Square :size="11" /></template>
                      停止
                    </NButton>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- Hosts Profile Editor Modal -->
    <NModal v-model:show="editorOpen" preset="card" :title="draftProfile.id ? '编辑 Hosts 环境' : '新建 Hosts 环境'" style="width: 560px; max-width: 92vw">
      <div class="modal-form">
        <div class="modal-row">
          <div style="flex: 1">
            <div class="field-label">环境名称</div>
            <NInput v-model:value="draftProfile.name" size="small" placeholder="例如：本地联调 / 测试服 / 预发" />
          </div>
          <div>
            <div class="field-label">标签色</div>
            <div class="color-dots">
              <button
                v-for="c in PROFILE_COLORS"
                :key="c.id"
                class="color-dot-btn"
                :class="{ active: draftProfile.color === c.id }"
                :style="{ background: c.hex }"
                :title="c.label"
                @click="draftProfile.color = c.id"
              />
            </div>
          </div>
        </div>

        <div>
          <div class="field-label-row">
            <span class="field-label">Hosts 规则（标准格式，支持 # 注释与 *.domain 通配符）</span>
            <span class="muted mono" style="font-size: 11px">预计 {{ draftParsedLineCount }} 条</span>
          </div>
          <NInput
            v-model:value="draftProfile.raw_text"
            type="textarea"
            :autosize="{ minRows: 7, maxRows: 14 }"
            class="mono"
            placeholder="127.0.0.1  api.dev.local&#10;192.168.31.10  *.staging.local"
          />
        </div>

        <div class="modal-row" style="justify-content: space-between; align-items: center">
          <div class="row-gap">
            <NSwitch v-model:value="draftProfile.enabled" size="small" />
            <span class="muted" style="font-size: 12px">保存后立即启用该环境</span>
          </div>
          <div class="row-gap">
            <NButton size="small" quaternary :disabled="editorSaving" @click="editorOpen = false">取消</NButton>
            <NButton data-testid="devtools-hosts-save-btn" size="small" type="primary" :loading="editorSaving" @click="saveProfile">保存并热重载</NButton>
          </div>
        </div>

        <div v-if="editorError" class="err-banner">{{ editorError }}</div>
      </div>
    </NModal>

    <!-- Delete Profile Confirm Modal -->
    <NModal :show="!!deleteTarget" preset="card" title="删除 Hosts 环境" style="width: 400px; max-width: 90vw" @update:show="(v: boolean) => { if (!v) deleteTarget = null }">
      <div class="muted" style="margin-bottom: 14px; line-height: 1.6">
        确定删除环境 <strong>{{ deleteTarget?.name }}</strong>？如果该环境当前正在生效，删除后内核将自动热重载。
      </div>
      <div class="row-gap" style="justify-content: flex-end">
        <NButton size="small" quaternary :disabled="deletingProfile" @click="deleteTarget = null">取消</NButton>
        <NButton size="small" type="error" :loading="deletingProfile" @click="confirmDeleteProfile">确认删除</NButton>
      </div>
    </NModal>

    <!-- Kill Port Process Confirm Modal -->
    <NModal :show="!!killTarget" preset="card" title="停止监听进程？" style="width: 440px; max-width: 92vw" @update:show="(v: boolean) => { if (!v) killTarget = null }">
      <div v-if="killTarget" class="kill-confirm-body">
        <div class="kill-summary">
          <span class="mono" style="font-weight: 700">:{{ killTarget.port }}</span>
          <span>{{ killTarget.process }}</span>
          <span class="muted mono">PID {{ killTarget.pid }}</span>
        </div>
        <div v-if="killTarget.command" class="kill-cmd mono">{{ killTarget.command }}</div>
        <div class="muted" style="font-size: 12px; line-height: 1.5">
          默认发送优雅停止信号（<span class="mono">SIGTERM</span>），并在后台二次核验 <span class="mono">(PID, Port)</span> 匹配后才执行。
        </div>
        <NCheckbox v-model:checked="killForce" size="small">
          强制终止（SIGKILL，仅在进程无响应时勾选）
        </NCheckbox>
        <div class="row-gap" style="justify-content: flex-end; margin-top: 6px">
          <NButton size="small" quaternary :disabled="killingPid" @click="killTarget = null">取消</NButton>
          <NButton size="small" type="error" :loading="killingPid" @click="confirmKillProcess">
            {{ killForce ? '强制终止' : '确认停止' }}
          </NButton>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.dt-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.dt-head-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}
.seg-tabs {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--card-bg, rgba(128, 128, 128, 0.1));
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.18));
  gap: 3px;
}
.seg-btn {
  border: none;
  background: transparent;
  color: inherit;
  padding: 5px 11px;
  border-radius: 7px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  opacity: 0.72;
  transition: all 0.14s ease;
}
.seg-btn.active {
  background: var(--accent-soft, rgba(59, 130, 246, 0.16));
  color: var(--accent, #0a84ff);
  opacity: 1;
}
.seg-count {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 99px;
  background: rgba(128, 128, 128, 0.16);
}
.inline-switch {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}
.row-gap {
  display: flex;
  align-items: center;
  gap: 6px;
}
.card {
  background: var(--card-bg, rgba(128, 128, 128, 0.06));
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.16));
  border-radius: 12px;
  padding: 13px 15px;
}
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
  flex-wrap: wrap;
}
.card-title {
  font-weight: 700;
  font-size: 13.5px;
}
.empty-card {
  text-align: center;
  padding: 26px 18px;
}
.empty-title {
  font-size: 14px;
  font-weight: 700;
  margin-bottom: 6px;
}
.empty-inline {
  font-size: 12.5px;
  opacity: 0.65;
  padding: 6px 0;
}
.muted {
  opacity: 0.65;
}
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

/* Multi-Hosts cards */
.env-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 10px;
}
.env-card {
  background: var(--card-bg, rgba(128, 128, 128, 0.06));
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.18));
  border-radius: 12px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  transition: border-color 0.15s ease;
}
.env-card.active {
  border-color: rgba(34, 197, 94, 0.45);
}
.env-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.env-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.env-dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  flex-shrink: 0;
}
.env-name {
  font-weight: 700;
  font-size: 13.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.env-preview {
  font-size: 11.5px;
  line-height: 1.55;
  padding: 8px 10px;
  border-radius: 8px;
  background: rgba(128, 128, 128, 0.07);
  min-height: 58px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.env-line {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow: hidden;
}
.env-host {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.env-ip {
  opacity: 0.8;
  flex-shrink: 0;
}
.env-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.eff-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 6px 14px;
  font-size: 12px;
}
.eff-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border-radius: 6px;
  background: rgba(128, 128, 128, 0.06);
}
.eff-host {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.eff-ip {
  opacity: 0.85;
  margin-left: auto;
  flex-shrink: 0;
}
.sys-hosts-pre {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  max-height: 220px;
  overflow: auto;
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(128, 128, 128, 0.08);
  white-space: pre-wrap;
  word-break: break-all;
}

/* Port Sentinel */
.sentinel-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
}
.sentinel-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 9px;
  border-radius: 8px;
  font-size: 12px;
  cursor: pointer;
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.2));
  background: rgba(128, 128, 128, 0.07);
}
.sentinel-pill.occupied {
  border-color: rgba(245, 158, 11, 0.42);
  background: rgba(245, 158, 11, 0.11);
}
.sentinel-pill.free {
  border-color: rgba(34, 197, 94, 0.3);
  background: rgba(34, 197, 94, 0.08);
}
.s-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}
.s-dot.occupied { background: #f59e0b; }
.s-dot.free { background: #22c55e; }
.s-port { font-weight: 700; }
.s-proc { font-size: 11.5px; opacity: 0.85; }
.s-del {
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.55;
  cursor: pointer;
  padding: 0 2px;
  display: inline-flex;
  align-items: center;
}
.s-del:hover { opacity: 1; }
.quick-port-chip {
  border: 1px dashed var(--border-color, rgba(128, 128, 128, 0.35));
  background: transparent;
  color: inherit;
  opacity: 0.7;
  font-size: 11.5px;
  padding: 3px 8px;
  border-radius: 7px;
  cursor: pointer;
}
.quick-port-chip:hover { opacity: 1; }

.port-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}
.filter-chips {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
}
.f-chip {
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.2));
  background: transparent;
  color: inherit;
  padding: 3px 9px;
  border-radius: 7px;
  font-size: 11.5px;
  cursor: pointer;
  opacity: 0.75;
}
.f-chip.active {
  background: var(--accent-soft, rgba(59, 130, 246, 0.16));
  border-color: rgba(59, 130, 246, 0.4);
  color: var(--accent, #0a84ff);
  opacity: 1;
  font-weight: 600;
}

.port-table-wrap {
  overflow-x: auto;
}
.port-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12.5px;
}
.port-table th {
  text-align: left;
  font-size: 11.5px;
  font-weight: 600;
  opacity: 0.65;
  padding: 6px 8px;
  border-bottom: 1px solid var(--border-color, rgba(128, 128, 128, 0.16));
}
.port-table td {
  padding: 8px;
  border-bottom: 1px solid var(--border-color, rgba(128, 128, 128, 0.1));
  vertical-align: middle;
}
.port-table tr:last-child td {
  border-bottom: none;
}
.port-cell, .proc-cell {
  display: flex;
  align-items: center;
  gap: 6px;
}
.star-btn {
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.4;
  cursor: pointer;
  padding: 2px;
  display: inline-flex;
  align-items: center;
}
.star-btn.on {
  color: #f59e0b;
  opacity: 1;
}
.port-num {
  font-weight: 700;
  font-size: 13px;
}
.proc-name {
  font-weight: 600;
  max-width: 120px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sub-line {
  font-size: 11px;
  margin-top: 2px;
}
.cmd-cell {
  font-size: 11.5px;
  opacity: 0.8;
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* Modal */
.modal-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.modal-row {
  display: flex;
  gap: 12px;
}
.field-label {
  font-size: 12px;
  font-weight: 600;
  margin-bottom: 5px;
  opacity: 0.85;
}
.field-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 5px;
}
.color-dots {
  display: flex;
  align-items: center;
  gap: 7px;
  height: 28px;
}
.color-dot-btn {
  width: 18px;
  height: 18px;
  border-radius: 50%;
  border: 2px solid transparent;
  cursor: pointer;
  padding: 0;
}
.color-dot-btn.active {
  box-shadow: 0 0 0 2px #fff, 0 0 0 4px rgba(59, 130, 246, 0.7);
}
.err-banner {
  padding: 8px 10px;
  border-radius: 8px;
  font-size: 12px;
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(239, 68, 68, 0.3);
  color: #ef4444;
}
.kill-confirm-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.kill-summary {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
}
.kill-cmd {
  font-size: 11.5px;
  padding: 7px 9px;
  border-radius: 7px;
  background: rgba(128, 128, 128, 0.08);
  word-break: break-all;
}
</style>
