<script setup lang="ts">
import { computed, defineAsyncComponent, KeepAlive, markRaw, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  darkTheme,
  NButton,
  NConfigProvider,
  NDialogProvider,
  NMessageProvider,
  NInput,
  NModal,
  NSwitch,
  NTag,
  type GlobalThemeOverrides,
} from 'naive-ui'
import {
  Activity,
  Bot,
  Bug,
  Cable,
  Cloud,
  Compass,
  Copy,
  FolderKanban,
  Globe,
  Layers,
  Settings,
  ShieldBan,
  Smartphone,
  SunMoon,
  Terminal,
} from 'lucide-vue-next'
import { api, apiURL, fmtBytes, initApiOrigin, wsURL } from './api/ferry'
import { patchSharedEngine, patchSharedSettings, refreshSharedStatus, sharedOnline, sharedStatus } from './store/status'
import ProxiesView from './views/ProxiesView.vue'
import RoutingView from './views/RoutingView.vue'
import ProfilesView from './views/ProfilesView.vue'
import ConnectionsView from './views/ConnectionsView.vue'
import DevicesView from './views/DevicesView.vue'
import SettingsView from './views/SettingsView.vue'

const CaptureView = defineAsyncComponent(() => import('./views/CaptureView.vue'))
const DevToolsView = defineAsyncComponent(() => import('./views/DevToolsView.vue'))
const TunnelView = defineAsyncComponent(() => import('./views/TunnelView.vue'))
const CloudSyncView = defineAsyncComponent(() => import('./views/CloudSyncView.vue'))
const McpView = defineAsyncComponent(() => import('./views/McpView.vue'))

type ViewKey = 'proxies' | 'routing' | 'profiles' | 'connections' | 'devices' | 'cloudsync' | 'capture' | 'devtools' | 'tunnel' | 'mcp' | 'settings'

const isMac = /mac/i.test(navigator.platform || navigator.userAgent)
const sysDark = ref(window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? true)
const themeMode = ref<'system' | 'light' | 'dark'>('system')
const isDark = computed(() => (themeMode.value === 'system' ? sysDark.value : themeMode.value === 'dark'))

const themeOverrides = computed<GlobalThemeOverrides>(() => {
  const accent = isMac ? (isDark.value ? '#0A84FF' : '#007AFF') : (isDark.value ? '#60CDFF' : '#0067C0')
  return {
    common: {
      primaryColor: accent,
      primaryColorHover: accent,
      primaryColorPressed: accent,
      borderRadius: '7px',
    },
  }
})

const DEV_EXPANDED_STORAGE_KEY = 'ferry.sidebar.devExpanded'
function loadDevExpanded(): boolean {
  try {
    return localStorage.getItem(DEV_EXPANDED_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

const activeView = ref<ViewKey>('proxies')
const devExpanded = ref(loadDevExpanded())
watch(devExpanded, (val) => {
  try {
    localStorage.setItem(DEV_EXPANDED_STORAGE_KEY, val ? '1' : '0')
  } catch {}
})
const status = sharedStatus
const online = sharedOnline
const upSpeedText = ref('0 B/s')
const downSpeedText = ref('0 B/s')
const totalUpText = ref('--')
const totalDownText = ref('--')
const memText = ref('--')
const logsOpen = ref(false)
const logs = ref<Array<{ time: string; type: string; payload: string }>>([])
const sysProxyBusy = ref(false)
const tunBusy = ref(false)
const adblockBusy = ref(false)
const tunGuideNotice = ref(false)
const captureClientFilter = ref<{ ip: string; name: string } | null>(null)
const confirmOpen = ref(false)
const confirmTitle = ref('')
const confirmDesc = ref('')
const confirmBtnText = ref('确认')
let confirmAction: (() => Promise<void> | void) | null = null

function askConfirm(title: string, desc: string, btnText: string, action: () => Promise<void> | void) {
  confirmTitle.value = title
  confirmDesc.value = desc
  confirmBtnText.value = btnText
  confirmAction = action
  confirmOpen.value = true
}

async function runConfirm() {
  const fn = confirmAction
  confirmOpen.value = false
  confirmAction = null
  if (fn) await fn()
}

const sockets: WebSocket[] = []

const VIEW_COMPONENTS: Record<ViewKey, any> = {
  proxies: markRaw(ProxiesView),
  routing: markRaw(RoutingView),
  profiles: markRaw(ProfilesView),
  connections: markRaw(ConnectionsView),
  devices: markRaw(DevicesView),
  cloudsync: markRaw(CloudSyncView),
  capture: markRaw(CaptureView),
  devtools: markRaw(DevToolsView),
  tunnel: markRaw(TunnelView),
  mcp: markRaw(McpView),
  settings: markRaw(SettingsView),
}

const VIEW_TITLES: Record<ViewKey, string> = {
  proxies: '节点与测速',
  routing: '域名分流',
  profiles: '订阅配置',
  connections: '活动连接',
  devices: '设备互联',
  cloudsync: '云同步',
  capture: '抓包与断点',
  devtools: '环境与端口',
  tunnel: '内网穿透',
  mcp: 'AI & MCP',
  settings: '设置',
}


interface OfferFileMeta {
  id: string
  name: string
  size: number
}
interface PendingOfferItem {
  id: string
  status: string
  files: OfferFileMeta[]
  total_size: number
  from_device_id: string
  from_device_name: string
  from_platform?: string
  from_ip?: string
  from_group_id?: string
  from_group_name?: string
  in_group: boolean
  first_contact: boolean
  encrypted: boolean
  created_at: number
}
interface PendingTransferItem {
  id: string
  name: string
  size: number
  from_device_id: string
  from_device_name: string
  from_ip?: string
  from_public?: boolean
  created_at: number
}
const pendingOffers = ref<PendingOfferItem[]>([])
const pendingTransfers = ref<PendingTransferItem[]>([])
const pendingBusy = ref(false)
const offerPasscode = ref('')
const offerErr = ref('')
const totalPendingCount = computed(() => pendingOffers.value.length + pendingTransfers.value.length)
const currentOffer = computed(() => pendingOffers.value[0] || null)
const currentPending = computed(() => (currentOffer.value ? null : (pendingTransfers.value[0] || null)))

async function refreshPending() {
  try {
    const res = await api<{ pending_offers?: PendingOfferItem[]; pending_transfers?: PendingTransferItem[] }>('/api/connect/offers')
    if (Array.isArray(res?.pending_offers)) pendingOffers.value = res.pending_offers
    if (Array.isArray(res?.pending_transfers)) pendingTransfers.value = res.pending_transfers
  } catch {}
}

async function resolveOffer(action: 'accept' | 'trust_dev' | 'trust_grp' | 'reject' | 'ignore') {
  const of = currentOffer.value
  if (!of || pendingBusy.value) return
  offerErr.value = ''
  if ((action === 'accept' || action === 'trust_dev' || action === 'trust_grp') && of.encrypted && !offerPasscode.value.trim()) {
    offerErr.value = '请输入发送方提供的解密提取码'
    return
  }
  pendingBusy.value = true
  try {
    if (action === 'reject' || action === 'ignore') {
      await api(`/api/connect/offers/${encodeURIComponent(of.id)}/reject`, {
        method: 'POST',
        body: JSON.stringify({ ignore_sender: action === 'ignore' }),
      })
    } else {
      await api(`/api/connect/offers/${encodeURIComponent(of.id)}/accept`, {
        method: 'POST',
        body: JSON.stringify({
          passcode: offerPasscode.value.trim(),
          trust_device: action === 'trust_dev',
          trust_group: action === 'trust_grp',
        }),
      })
    }
    offerPasscode.value = ''
    pendingOffers.value = pendingOffers.value.filter(x => x.id !== of.id)
    await refreshStatus()
  } catch (e: any) {
    offerErr.value = e?.message || '处理失败'
    await refreshPending()
  } finally {
    pendingBusy.value = false
  }
}

async function resolvePending(action: 'accept' | 'trust' | 'reject') {
  const item = currentPending.value
  if (!item || pendingBusy.value) return
  pendingBusy.value = true
  try {
    if (action === 'reject') {
      await api(`/api/connect/pending/${encodeURIComponent(item.id)}/reject`, { method: 'POST' })
    } else {
      await api(`/api/connect/pending/${encodeURIComponent(item.id)}/accept`, {
        method: 'POST',
        body: JSON.stringify({ trust_device: action === 'trust' }),
      })
    }
    pendingTransfers.value = pendingTransfers.value.filter(p => p.id !== item.id)
    await refreshStatus()
  } catch {
    await refreshPending()
  } finally {
    pendingBusy.value = false
  }
}

async function refreshStatus() {
  await refreshSharedStatus()
}

async function setMode(mode: 'rule' | 'global' | 'direct') {
  if (status.value?.settings?.mode === mode) return
  patchSharedSettings({ mode })
  try {
    await api('/api/settings', { method: 'POST', body: JSON.stringify({ mode }) })
    await refreshStatus()
  } catch {
    await refreshStatus()
  }
}

async function toggleSysProxy(val: boolean) {
  if (sysProxyBusy.value) return
  sysProxyBusy.value = true
  patchSharedSettings({ sysproxy_enabled: val })
  try {
    await api('/api/sysproxy', { method: 'POST', body: JSON.stringify({ enabled: val }) })
    await refreshStatus()
  } catch {
    await refreshStatus()
  } finally {
    sysProxyBusy.value = false
  }
}

async function toggleTopTun(val: boolean) {
  if (!status.value?.engine?.tun_privileged) {
    activeView.value = 'settings'
    tunGuideNotice.value = true
    setTimeout(() => {
      document.getElementById('ferry-tun-card')?.scrollIntoView({ behavior: 'smooth', block: 'center' })
    }, 80)
    setTimeout(() => {
      tunGuideNotice.value = false
    }, 8000)
    return
  }
  if (tunBusy.value) return
  tunBusy.value = true
  patchSharedEngine({ tun_active: val })
  try {
    await api('/api/tun', { method: 'POST', body: JSON.stringify({ enabled: val }) })
    await refreshStatus()
  } catch {
    await refreshStatus()
  } finally {
    tunBusy.value = false
  }
}

function onCaptureDevice(dev: { ip: string; name: string }) {
  captureClientFilter.value = dev
  devExpanded.value = true
  activeView.value = 'capture'
  refreshStatus()
}

async function toggleAdblock(val: boolean) {
  if (adblockBusy.value) return
  adblockBusy.value = true
  patchSharedSettings({ adblock_enabled: val })
  try {
    await api('/api/routing/config', { method: 'POST', body: JSON.stringify({ adblock_enabled: val }) })
    await refreshStatus()
  } catch {
    await refreshStatus()
  } finally {
    adblockBusy.value = false
  }
}

const copiedCmd = ref(false)
async function copyShellProxy() {
  const p = status.value?.settings?.mixed_port || 17890
  const hp = status.value?.settings?.http_port || p
  const sp = status.value?.settings?.socks_port || p
  const h = 'http:' + '//127.0.0.1:' + hp
  const sk = 'socks5:' + '//127.0.0.1:' + sp
  const cmd = `export https_proxy=${h} http_proxy=${h} all_proxy=${sk}`
  try {
    await navigator.clipboard.writeText(cmd)
    copiedCmd.value = true
    setTimeout(() => { copiedCmd.value = false }, 1500)
  } catch {}
}

let themeSwitchRaf1: number | null = null
let themeSwitchRaf2: number | null = null
function clearThemeSwitchClass() {
  if (themeSwitchRaf1 !== null) { cancelAnimationFrame(themeSwitchRaf1); themeSwitchRaf1 = null }
  if (themeSwitchRaf2 !== null) { cancelAnimationFrame(themeSwitchRaf2); themeSwitchRaf2 = null }
  document.documentElement.classList.remove('theme-switching')
}

function cycleTheme() {
  const root = document.documentElement
  if (themeSwitchRaf1 !== null) { cancelAnimationFrame(themeSwitchRaf1); themeSwitchRaf1 = null }
  if (themeSwitchRaf2 !== null) { cancelAnimationFrame(themeSwitchRaf2); themeSwitchRaf2 = null }
  root.classList.add('theme-switching')
  themeMode.value = themeMode.value === 'system' ? 'dark' : themeMode.value === 'dark' ? 'light' : 'system'
  themeSwitchRaf1 = requestAnimationFrame(() => {
    themeSwitchRaf1 = null
    void root.offsetWidth
    themeSwitchRaf2 = requestAnimationFrame(() => {
      themeSwitchRaf2 = null
      root.classList.remove('theme-switching')
    })
  })
}

function openWS(path: string, onMsg: (d: any) => void) {
  let closed = false
  let cur: WebSocket | null = null
  let timer: number | null = null
  const connect = () => {
    if (closed) return
    const ws = new WebSocket(wsURL(path))
    cur = ws
    sockets.push(ws)
    ws.onmessage = (ev) => {
      if (closed) return
      try { onMsg(JSON.parse(ev.data)) } catch {}
    }
    ws.onclose = () => {
      const idx = sockets.indexOf(ws)
      if (idx >= 0) sockets.splice(idx, 1)
      if (!closed) {
        timer = window.setTimeout(connect, 3000)
      }
    }
  }
  connect()
  return () => {
    closed = true
    if (timer !== null) { clearTimeout(timer); timer = null }
    if (cur) { try { cur.close() } catch {}; cur = null }
  }
}

const cleanups: Array<() => void> = []
let streamCleanups: Array<() => void> = []
let streamsActive = false

const refreshTotals = async () => {
  try {
    const c = await api<{ uploadTotal?: number; downloadTotal?: number }>('/mihomo/connections')
    if (typeof c?.uploadTotal === 'number') totalUpText.value = fmtBytes(c.uploadTotal)
    if (typeof c?.downloadTotal === 'number') totalDownText.value = fmtBytes(c.downloadTotal)
  } catch {}
}

function stopLiveStreams() {
  if (!streamsActive) return
  streamsActive = false
  streamCleanups.forEach(fn => { try { fn() } catch {} })
  streamCleanups = []
  sockets.splice(0, sockets.length).forEach(ws => { try { ws.close() } catch {} })
  window.dispatchEvent(new CustomEvent('ferry:suspend'))
}

function startLiveStreams(isResume = false) {
  if (streamsActive) {
    if (isResume) {
      refreshStatus()
      refreshPending()
      refreshTotals()
      window.dispatchEvent(new CustomEvent('ferry:resume'))
    }
    return
  }
  streamsActive = true

  streamCleanups.push(openWS('/mihomo/traffic', (d) => {
    upSpeedText.value = `${fmtBytes(d.up)}/s`
    downSpeedText.value = `${fmtBytes(d.down)}/s`
  }))
  streamCleanups.push(openWS('/mihomo/memory', (d) => {
    memText.value = fmtBytes(d.inuse)
  }))
  refreshTotals()
  const tTot = window.setInterval(refreshTotals, 4000)
  streamCleanups.push(() => clearInterval(tTot))

  streamCleanups.push(openWS('/mihomo/logs?level=info', (d) => {
    logs.value.push({ time: new Date().toTimeString().slice(0, 8), type: d.type || 'info', payload: d.payload || '' })
    if (logs.value.length > 300) logs.value.shift()
  }))

  refreshPending()
  try {
    const es = new EventSource(apiURL('/api/connect/events'))
    es.onmessage = (ev: MessageEvent) => {
      try {
        const msg = JSON.parse(ev.data)
        if (msg.type === 'offer_added' && msg.payload?.id) {
          if (!pendingOffers.value.some(x => x.id === msg.payload.id)) {
            pendingOffers.value = [msg.payload, ...pendingOffers.value]
          }
        } else if (msg.type === 'offers_updated' && Array.isArray(msg.payload)) {
          pendingOffers.value = msg.payload
        } else if (msg.type === 'pending_added' && msg.payload?.id) {
          if (!pendingTransfers.value.some(x => x.id === msg.payload.id)) {
            pendingTransfers.value = [msg.payload, ...pendingTransfers.value]
          }
        } else if (msg.type === 'pending_updated' && Array.isArray(msg.payload)) {
          pendingTransfers.value = msg.payload
        }
      } catch {}
    }
    streamCleanups.push(() => es.close())
  } catch {}

  const t = window.setInterval(() => { refreshStatus(); refreshPending() }, 8000)
  streamCleanups.push(() => clearInterval(t))

  if (isResume) {
    refreshStatus()
    window.dispatchEvent(new CustomEvent('ferry:resume'))
  }
}

onMounted(async () => {
  const mq = window.matchMedia?.('(prefers-color-scheme: dark)')
  const onMq = (e: MediaQueryListEvent) => { sysDark.value = e.matches }
  mq?.addEventListener?.('change', onMq)
  cleanups.push(() => mq?.removeEventListener?.('change', onMq))

  await initApiOrigin()
  await refreshStatus()

  if (!document.hidden) {
    startLiveStreams(false)
  }

  const onVis = () => {
    if (document.hidden) stopLiveStreams()
    else startLiveStreams(true)
  }
  document.addEventListener('visibilitychange', onVis)
  cleanups.push(() => document.removeEventListener('visibilitychange', onVis))

  // Native macOS NSWindow occlusion/hide/show event from Wails backend (prevents WKWebView buffer replay!)
  const wailsRT = (window as any).runtime
  if (wailsRT?.EventsOn) {
    const off = wailsRT.EventsOn('ferry:visibility', (visible: boolean) => {
      if (visible) startLiveStreams(true)
      else stopLiveStreams()
    })
    if (typeof off === 'function') cleanups.push(off)
  }
})

onUnmounted(() => {
  clearThemeSwitchClass()
  stopLiveStreams()
  cleanups.forEach(fn => fn())
})
</script>

<template>
  <NConfigProvider :theme="isDark ? darkTheme : null" :theme-overrides="themeOverrides">
    <NMessageProvider>
      <NDialogProvider>
      <div class="native-shell" :class="{ dark: isDark, mac: isMac }">
        <!-- Translucent Native Sidebar -->
        <aside class="native-sidebar">
          <div class="brand-drag" :class="{ macpad: isMac }">
            <div class="brand-badge" aria-label="Ferry">
              <svg viewBox="0 0 64 64" width="28" height="28" style="display:block;border-radius:7px">
                <defs>
                  <linearGradient id="fBg" x1="12%" y1="6%" x2="88%" y2="94%">
                    <stop offset="0%" stop-color="#0B1B3B"/>
                    <stop offset="50%" stop-color="#0E4A8A"/>
                    <stop offset="100%" stop-color="#06B6D4"/>
                  </linearGradient>
                </defs>
                <rect width="64" height="64" rx="14" fill="url(#fBg)"/>
                <path d="M18 16h28l-4.5 7H25.5l-2 5H39l-3.8 6.5H23l-3 8.5h-5.5z" fill="#fff"/>
                <path d="M12 46c7-3 14 3 22 0s12 2 18-1" fill="none" stroke="#a5f3fc" stroke-width="3" stroke-linecap="round"/>
              </svg>
            </div>
            <div class="brand-text">
              <div class="brand-name">Ferry</div>
              <div class="brand-sub">{{ online ? `:${status?.settings?.mixed_port || 17890}` : '未连接内核' }}</div>
            </div>
          </div>

          <nav class="nav-list">
            <div class="nav-sec">网络与分流</div>
            <button class="nav-item" :class="{ active: activeView === 'proxies' }" @click="activeView = 'proxies'">
              <Globe :size="15" /><span>节点与测速</span>
            </button>
            <button class="nav-item" :class="{ active: activeView === 'routing' }" @click="activeView = 'routing'">
              <Compass :size="15" /><span>域名分流</span>
            </button>
            <button class="nav-item" :class="{ active: activeView === 'profiles' }" @click="activeView = 'profiles'">
              <FolderKanban :size="15" /><span>订阅配置</span>
            </button>
            <button class="nav-item" :class="{ active: activeView === 'connections' }" @click="activeView = 'connections'">
              <Activity :size="15" /><span>活动连接</span>
            </button>

            <div class="nav-sec">协同与扩展</div>
            <button class="nav-item" :class="{ active: activeView === 'devices' }" @click="activeView = 'devices'">
              <Smartphone :size="15" /><span>设备互联</span>
              <span v-if="totalPendingCount" class="nav-badge warn">{{ totalPendingCount }}</span><span v-else-if="status?.connect?.online_count" class="nav-badge">{{ status.connect.online_count }}</span>
            </button>
            <button class="nav-item" :class="{ active: activeView === 'cloudsync' }" @click="activeView = 'cloudsync'">
              <Cloud :size="15" /><span>云同步</span>
            </button>
            <button class="nav-item" :class="{ active: activeView === 'mcp' }" @click="activeView = 'mcp'">
              <Bot :size="15" /><span>AI & MCP</span>
            </button>

            <button class="nav-sec nav-sec-btn" @click="devExpanded = !devExpanded">
              <span>开发者工具 {{ devExpanded || activeView === 'capture' || activeView === 'devtools' || activeView === 'tunnel' ? '▾' : '▸' }}</span>
            </button>
            <button
              v-if="devExpanded || activeView === 'capture' || activeView === 'devtools' || activeView === 'tunnel'"
              class="nav-item"
              :class="{ active: activeView === 'capture' }"
              @click="activeView = 'capture'"
            >
              <Bug :size="15" /><span>抓包与断点</span>
              <span v-if="status?.mitm?.flow_count" class="nav-badge">{{ status.mitm.flow_count }}</span>
            </button>
            <button
              v-if="devExpanded || activeView === 'capture' || activeView === 'devtools' || activeView === 'tunnel'"
              class="nav-item"
              :class="{ active: activeView === 'devtools' }"
              @click="activeView = 'devtools'"
            >
              <Layers :size="15" /><span>环境与端口</span>
            </button>
            <button
              v-if="devExpanded || activeView === 'capture' || activeView === 'devtools' || activeView === 'tunnel'"
              class="nav-item"
              :class="{ active: activeView === 'tunnel' }"
              @click="activeView = 'tunnel'"
            >
              <Cable :size="15" /><span>内网穿透</span>
              <span v-if="status?.tunnel?.state === 'connected'" class="nav-badge">{{ status?.tunnel?.rules?.filter((r: any) => r.status === 'active').length || 'ON' }}</span>
            </button>

            <div class="nav-spacer"></div>
            <button class="nav-item" :class="{ active: activeView === 'settings' }" @click="activeView = 'settings'">
              <Settings :size="15" /><span>设置</span>
            </button>
          </nav>
        </aside>

        <!-- Main Column -->
        <div class="main-col">
          <!-- Top Bar: Flat Mode Segmented Control + Flat Switches -->
          <header class="top-bar">
            <div class="view-title">{{ VIEW_TITLES[activeView] }}</div>
            <div class="top-controls">
              <div class="mode-seg">
                <button :class="{ active: status?.settings?.mode === 'rule' }" @click="setMode('rule')">规则</button>
                <button :class="{ active: status?.settings?.mode === 'global' }" @click="setMode('global')">全局</button>
                <button :class="{ active: status?.settings?.mode === 'direct' }" @click="setMode('direct')">直连</button>
              </div>

              <div class="top-switch" :class="{ active: !!status?.settings?.adblock_enabled }">
                <ShieldBan :size="13" />
                <span>去广告</span>
                <NSwitch :value="!!status?.settings?.adblock_enabled" :loading="adblockBusy" size="small" @update:value="toggleAdblock" />
              </div>

              <div class="top-switch" :class="{ active: !!status?.settings?.sysproxy_enabled }">
                <span>系统代理</span>
                <NSwitch :value="!!status?.settings?.sysproxy_enabled" :loading="sysProxyBusy" size="small" @update:value="toggleSysProxy" />
              </div>

              <div class="top-switch" :class="{ active: !!status?.engine?.tun_active }" :title="status?.engine?.tun_privileged ? '切换 TUN 虚拟网卡' : '点击前往设置授权系统服务以启用 TUN'">
                <span>TUN</span>
                <NSwitch :value="!!status?.engine?.tun_active" :loading="tunBusy" size="small" @update:value="toggleTopTun" />
              </div>

              <NButton size="tiny" secondary @click="copyShellProxy" title="复制终端代理环境变量">
                <template #icon><Copy :size="12" /></template>
                {{ copiedCmd ? '已复制' : '终端命令' }}
              </NButton>

              <NButton size="tiny" quaternary circle @click="cycleTheme" title="切换浅色/深色/跟随系统">
                <template #icon><SunMoon :size="14" /></template>
              </NButton>
            </div>
          </header>

          <!-- Scrollable Content (KeepAlive: 0ms instant tab switch, zero default-state flash) -->
          <main class="content-area">
            <KeepAlive>
              <component
                :is="VIEW_COMPONENTS[activeView]"
                :key="activeView"
                :client-ip-filter="activeView === 'capture' ? captureClientFilter?.ip : undefined"
                :client-name-filter="activeView === 'capture' ? captureClientFilter?.name : undefined"
                :highlight-tun="activeView === 'settings' ? tunGuideNotice : undefined"
                @changed="refreshStatus"
                @capture-device="onCaptureDevice"
                @clear-client-filter="captureClientFilter = null"
                @open-devtools="devExpanded = true; activeView = 'devtools'"
              />
            </KeepAlive>
          </main>

          <!-- Collapsible Log Drawer -->
          <div v-if="logsOpen" class="log-drawer">
            <div class="log-head">
              <span>内核实时日志 ({{ logs.length }})</span>
              <div style="display:flex;gap:6px">
                <NButton size="tiny" quaternary @click="logs = []">清空</NButton>
                <NButton size="tiny" quaternary @click="logsOpen = false">收起</NButton>
              </div>
            </div>
            <div class="log-body">
              <div v-for="(l, idx) in logs.slice(-100)" :key="idx" class="log-line">
                <span class="l-time">{{ l.time }}</span>
                <span class="l-type" :class="l.type">{{ l.type }}</span>
                <span>{{ l.payload }}</span>
              </div>
            </div>
          </div>

          <!-- 26px Native Status Bar (fixed-width tabular-nums, zero horizontal jitter) -->
          <footer class="status-bar">
            <div class="sb-left">
              <span class="sb-dot" :class="online ? 'on' : 'off'"></span>
              <span class="sb-ver">{{ online ? `Mihomo ${status?.engine?.core_version || ''}` : '守护进程离线' }}</span>
              <span class="sb-sep">|</span>
              <span class="sb-metric mono">↑ <b class="sb-val">{{ upSpeedText }}</b></span>
              <span class="sb-metric mono">↓ <b class="sb-val">{{ downSpeedText }}</b></span>
              <span class="sb-sep">|</span>
              <span class="sb-metric mono" title="本次守护进程运行累计流量">累计 ↑<b class="sb-val-sm">{{ totalUpText }}</b> ↓<b class="sb-val-sm">{{ totalDownText }}</b></span>
              <span class="sb-sep">|</span>
              <span class="sb-metric mono">RAM <b class="sb-val-sm">{{ memText }}</b></span>
            </div>
            <button class="sb-btn" @click="logsOpen = !logsOpen">
              <Terminal :size="12" />
              <span>日志 ({{ logs.length }})</span>
            </button>
          </footer>
        </div>
      </div>
      <NModal
        :show="!!currentOffer"
        :mask-closable="false"
        preset="card"
        :title="currentOffer ? (currentOffer.in_group ? '组内文件传输确认' : '非组内设备发来文件 · 二次确认') : ''"
        style="width: 460px; max-width: 92vw"
      >
        <div v-if="currentOffer" style="display:flex;flex-direction:column;gap:10px;font-size:13px">
          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap">
            <span>来自 <b>{{ currentOffer.from_device_name }}</b></span>
            <span v-if="currentOffer.from_ip" class="mono" style="color:var(--native-muted)">({{ currentOffer.from_ip }})</span>
            <NTag size="tiny" :bordered="false" :type="currentOffer.in_group ? 'success' : 'warning'">
              {{ currentOffer.in_group ? (currentOffer.from_group_name || '已授权组') : (currentOffer.first_contact ? '陌生设备 · 首次接触' : '非组内设备') }}
            </NTag>
            <NTag v-if="currentOffer.encrypted" size="tiny" :bordered="false" type="info">AES-256 加密</NTag>
          </div>

          <div style="padding:8px 10px;border-radius:8px;background:var(--native-surface-subtle);border:1px solid var(--native-border);max-height:130px;overflow:auto">
            <div style="font-size:12px;color:var(--native-muted);margin-bottom:4px">
              共 <b>{{ currentOffer.files.length }}</b> 个文件 · 总计 <span class="mono">{{ fmtBytes(currentOffer.total_size) }}</span>（拒绝则 0 字节传输）
            </div>
            <div v-for="f in currentOffer.files.slice(0, 8)" :key="f.id" style="display:flex;justify-content:space-between;gap:8px;font-size:12px;padding:2px 0">
              <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">{{ f.name }}</span>
              <span class="mono" style="color:var(--native-muted);flex-shrink:0">{{ fmtBytes(f.size) }}</span>
            </div>
            <div v-if="currentOffer.files.length > 8" style="font-size:11px;color:var(--native-muted)">... 还有 {{ currentOffer.files.length - 8 }} 个文件</div>
          </div>

          <div v-if="currentOffer.encrypted" style="display:flex;flex-direction:column;gap:4px">
            <div style="font-size:12px;font-weight:600">输入发送方提供的提取码以解密接收</div>
            <NInput v-model:value="offerPasscode" size="small" placeholder="4-8 位提取码" @keyup.enter="resolveOffer('accept')" />
          </div>
          <div v-if="offerErr" style="color:#ef4444;font-size:12px">{{ offerErr }}</div>

          <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:4px;flex-wrap:wrap">
            <NButton v-if="!currentOffer.in_group" size="small" quaternary type="error" :loading="pendingBusy" @click="resolveOffer('ignore')">本次会话忽略</NButton>
            <NButton size="small" tertiary type="error" :loading="pendingBusy" @click="resolveOffer('reject')">拒绝</NButton>
            <NButton v-if="currentOffer.in_group && !currentOffer.encrypted" size="small" secondary type="primary" :loading="pendingBusy" @click="resolveOffer('trust_dev')">接收并静默此设备</NButton>
            <NButton size="small" type="primary" :loading="pendingBusy" @click="resolveOffer('accept')">{{ currentOffer.encrypted ? '解密并接收' : '同意接收' }}</NButton>
          </div>
        </div>
      </NModal>
      <NModal
        :show="!!currentPending"
        :mask-closable="false"
        preset="card"
        :title="pendingTransfers.length > 1 ? `收到文件（待确认 ${pendingTransfers.length} 项）` : '收到局域网文件'"
        style="width: 430px; max-width: 92vw"
      >
        <div v-if="currentPending" style="display:flex;flex-direction:column;gap:10px;font-size:13px">
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
            <b style="font-size:14px;word-break:break-all">{{ currentPending.name }}</b>
            <NTag size="tiny" :bordered="false" class="mono">{{ fmtBytes(currentPending.size) }}</NTag>
          </div>
          <div style="display:flex;align-items:center;gap:6px;color:var(--native-muted);font-size:12px">
            <span>来自 <b>{{ currentPending.from_device_name }}</b></span>
            <span v-if="currentPending.from_ip" class="mono">({{ currentPending.from_ip }})</span>
            <NTag size="tiny" :bordered="false" :type="currentPending.from_public ? 'warning' : 'success'">
              {{ currentPending.from_public ? '公开投递' : '已配对设备' }}
            </NTag>
          </div>
          <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:6px;flex-wrap:wrap">
            <NButton size="small" tertiary type="error" :loading="pendingBusy" @click="resolvePending('reject')">拒绝</NButton>
            <NButton
              v-if="!currentPending.from_public"
              size="small"
              secondary
              type="primary"
              :loading="pendingBusy"
              @click="resolvePending('trust')"
            >接收并静默此设备</NButton>
            <NButton size="small" type="primary" :loading="pendingBusy" @click="resolvePending('accept')">接收保存</NButton>
          </div>
        </div>
      </NModal>
      <NModal v-model:show="confirmOpen" preset="card" :title="confirmTitle" style="width: 420px; max-width: 90vw">
        <div style="font-size: 13px; line-height: 1.6; color: var(--native-text)">{{ confirmDesc }}</div>
        <template #footer>
          <div style="display:flex;justify-content:flex-end;gap:8px">
            <NButton size="small" quaternary @click="confirmOpen = false">取消</NButton>
            <NButton size="small" type="primary" @click="runConfirm">{{ confirmBtnText }}</NButton>
          </div>
        </template>
      </NModal>
      </NDialogProvider>
    </NMessageProvider>
  </NConfigProvider>
</template>

<style>
:root {
  --native-bg: #f5f6f8;
  --native-sidebar-bg: rgba(238, 241, 246, 0.78);
  --native-surface: #ffffff;
  --native-surface-subtle: #f7f8fa;
  --native-hover: rgba(0, 0, 0, 0.045);
  --native-border: rgba(0, 0, 0, 0.085);
  --native-text: #1c1c1e;
  --native-muted: #6e6e73;
  --native-accent: #007aff;
  --native-accent-soft: rgba(0, 122, 255, 0.11);
}

.native-shell.dark {
  --native-bg: #181a20;
  --native-sidebar-bg: rgba(28, 30, 38, 0.80);
  --native-surface: #22252e;
  --native-surface-subtle: #1c1f27;
  --native-hover: rgba(255, 255, 255, 0.06);
  --native-border: rgba(255, 255, 255, 0.085);
  --native-text: #f2f2f7;
  --native-muted: #9898a2;
  --native-accent: #0a84ff;
  --native-accent-soft: rgba(10, 132, 255, 0.18);
}

html.theme-switching,
html.theme-switching *,
html.theme-switching *::before,
html.theme-switching *::after {
  transition: none !important;
  animation: none !important;
}

html, body, #app {
  margin: 0; padding: 0; width: 100%; height: 100%; overflow: hidden;
  background: transparent;
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI Variable", sans-serif;
}

.native-shell {
  display: flex; width: 100vw; height: 100vh;
  color: var(--native-text); background: var(--native-bg);
}

.native-sidebar {
  width: 204px; flex-shrink: 0;
  background: var(--native-sidebar-bg);
  backdrop-filter: blur(22px);
  border-right: 1px solid var(--native-border);
  display: flex; flex-direction: column;
}

.brand-drag {
  display: flex; align-items: center; gap: 10px;
  padding: 14px 14px 10px;
  -webkit-app-region: drag;
  --wails-draggable: drag;
}
.brand-drag.macpad { padding-top: 36px; }

.brand-badge {
  width: 28px; height: 28px; border-radius: 7px;
  background: linear-gradient(135deg, #007aff 0%, #0ea5e9 100%);
  color: #fff; font-weight: 800; font-size: 14px;
  display: flex; align-items: center; justify-content: center;
}
.brand-name { font-weight: 800; font-size: 14px; line-height: 1.1; }
.brand-sub { font-size: 11px; color: var(--native-muted); font-family: ui-monospace, Menlo, monospace; }

.nav-list {
  flex: 1; padding: 4px 8px 10px; display: flex; flex-direction: column; gap: 2px; overflow-y: auto;
}
.nav-sec {
  font-size: 10.5px; font-weight: 700; color: var(--native-muted);
  padding: 10px 8px 4px; letter-spacing: 0.4px;
}
.nav-sec-btn {
  border: none; background: transparent; text-align: left; cursor: pointer; font-family: inherit;
}
.nav-item {
  height: 32px; padding: 0 10px; border-radius: 7px; border: none;
  background: transparent; color: var(--native-text);
  display: flex; align-items: center; gap: 9px;
  font-size: 12.8px; font-weight: 500; cursor: pointer; font-family: inherit; text-align: left;
}
.nav-item:hover { background: var(--native-hover); }
.nav-item.active {
  background: var(--native-accent-soft);
  color: var(--native-accent);
  font-weight: 700;
}
.nav-badge.warn { background: #f59e0b; color: #fff; }
.nav-badge {
  margin-left: auto; font-size: 10.5px; padding: 0 6px; border-radius: 99px;
  background: var(--native-accent-soft); color: var(--native-accent);
  font-family: ui-monospace, Menlo, monospace;
}
.nav-spacer { flex: 1; }

.main-col { flex: 1; min-width: 0; display: flex; flex-direction: column; height: 100vh; }

.top-bar {
  height: 48px; flex-shrink: 0; padding: 0 18px;
  border-bottom: 1px solid var(--native-border);
  background: var(--native-surface);
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
  -webkit-app-region: drag;
  --wails-draggable: drag;
}
.view-title { font-size: 14.5px; font-weight: 700; }
.top-controls {
  display: flex; align-items: center; gap: 12px;
  -webkit-app-region: no-drag;
  --wails-draggable: no-drag;
}

.mode-seg {
  display: inline-flex; padding: 2px; border-radius: 8px;
  background: rgba(120, 120, 128, 0.12);
  border: 0.5px solid var(--native-border);
  gap: 1px;
}
.native-shell.dark .mode-seg {
  background: rgba(255, 255, 255, 0.08);
}
.mode-seg button {
  border: none; background: transparent; color: var(--native-muted);
  font-size: 12px; font-weight: 500; padding: 3px 11px; border-radius: 6px;
  cursor: pointer; font-family: inherit;
  transition: background 0.15s ease, color 0.15s ease, box-shadow 0.15s ease;
}
.mode-seg button:hover:not(.active) {
  color: var(--native-text);
}
.mode-seg button.active {
  background: #ffffff;
  color: #1c1c1e;
  font-weight: 600;
  box-shadow: 0 1px 2.5px rgba(0, 0, 0, 0.12), 0 0 0 0.5px rgba(0, 0, 0, 0.06);
}
.native-shell.dark .mode-seg button.active {
  background: rgba(255, 255, 255, 0.18);
  color: #ffffff;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.35);
}

/* Native Desktop Feel: prevent accidental web-style text selection on UI chrome */
.native-shell {
  user-select: none;
  -webkit-user-select: none;
  -webkit-font-smoothing: antialiased;
}
.native-shell input,
.native-shell textarea,
.native-shell pre,
.native-shell code,
.native-shell .mono,
.native-shell .log-body,
.native-shell .selectable {
  user-select: text;
  -webkit-user-select: text;
}
.native-shell button:focus:not(:focus-visible) {
  outline: none;
}

/* Balanced macOS-like Switch proportions */
.native-shell .n-switch.n-switch--small {
  min-width: 30px;
  height: 17px;
}
.native-shell .n-switch.n-switch--small .n-switch__rail {
  height: 17px;
  min-width: 30px;
  border-radius: 999px;
}
.native-shell .n-switch.n-switch--small .n-switch__button {
  width: 13px;
  height: 13px;
  top: 2px;
  left: 2px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.22);
}
.native-shell .n-switch.n-switch--small.n-switch--active .n-switch__button {
  left: calc(100% - 15px);
}

/* Subtle macOS-style scrollbars */
.native-shell ::-webkit-scrollbar {
  width: 7px;
  height: 7px;
}
.native-shell ::-webkit-scrollbar-track {
  background: transparent;
}
.native-shell ::-webkit-scrollbar-thumb {
  background: rgba(128, 128, 136, 0.26);
  border-radius: 999px;
}
.native-shell ::-webkit-scrollbar-thumb:hover {
  background: rgba(128, 128, 136, 0.44);
}

.top-switch {
  display: inline-flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 500;
  white-space: nowrap; flex-shrink: 0;
  color: var(--native-muted); padding: 3px 8px; border-radius: 7px;
  border: 1px solid transparent; transition: color 0.14s, background 0.14s, border-color 0.14s;
}
.top-switch.active {
  color: var(--native-accent);
  background: var(--native-accent-soft);
  border-color: rgba(0, 122, 255, 0.24);
}

.content-area {
  flex: 1; min-height: 0; overflow-y: auto; padding: 14px 18px 18px;
  position: relative; background: var(--native-bg);
  isolation: isolate; transform: translateZ(0);
}

.log-drawer {
  height: 170px; flex-shrink: 0;
  border-top: 1px solid var(--native-border);
  background: var(--native-surface-subtle);
  display: flex; flex-direction: column;
}
.log-head {
  height: 28px; padding: 0 12px; border-bottom: 1px solid var(--native-border);
  display: flex; align-items: center; justify-content: space-between;
  font-size: 11.5px; font-weight: 600; color: var(--native-muted);
}
.log-body {
  flex: 1; overflow-y: auto; padding: 6px 12px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; line-height: 1.5;
}
.log-line { display: flex; gap: 8px; }
.l-time { color: var(--native-muted); flex-shrink: 0; }
.l-type { text-transform: uppercase; font-weight: 700; width: 42px; flex-shrink: 0; }
.l-type.info { color: var(--native-accent); }
.l-type.warning { color: #d97706; }
.l-type.error { color: #dc2626; }

.status-bar {
  height: 26px; flex-shrink: 0; padding: 0 12px;
  border-top: 1px solid var(--native-border);
  background: var(--native-surface);
  display: flex; align-items: center; justify-content: space-between;
  font-size: 11px; color: var(--native-muted);
}
.sb-left { display: flex; align-items: center; gap: 8px; }
.sb-dot { width: 7px; height: 7px; border-radius: 50%; }
.sb-dot.on { background: #16a34a; }
.sb-dot.off { background: #dc2626; }
.sb-sep { opacity: 0.32; }
.sb-ver { min-width: 94px; display: inline-block; }
.sb-metric { display: inline-flex; align-items: center; gap: 3px; font-variant-numeric: tabular-nums; }
.sb-val { display: inline-block; width: 68px; text-align: right; font-weight: 500; }
.sb-val-sm { display: inline-block; width: 58px; text-align: right; font-weight: 500; }
.sb-btn {
  border: none; background: transparent; color: var(--native-muted);
  display: inline-flex; align-items: center; gap: 5px; cursor: pointer; font-size: 11px; font-family: inherit;
}
.sb-btn:hover { color: var(--native-accent); }
</style>
