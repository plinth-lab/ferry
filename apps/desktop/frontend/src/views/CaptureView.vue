<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { NButton, NInput, NInputNumber, NModal, NPopover, NSwitch, NTag, NTooltip, useMessage } from 'naive-ui'
import {
  ChevronDown,
  ChevronRight,
  Copy,
  Eraser,
  ExternalLink,
  FileCode2,
  Folder,
  FolderOpen,
  Globe,
  Lock,
  Pause,
  Pencil,
  Pin,
  Play,
  Plus,
  RefreshCw,
  Repeat2,
  Search,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  Smartphone,
  Sparkles,
  Square,
  Trash2,
  Unlock,
  Wrench,
} from 'lucide-vue-next'
import {
  api,
  apiURL,
  checkCATrusted,
  fmtBytes,
  isWailsRuntime,
  openExternalURL,
  trustRootCA,
  type FlowRecord,
  type FlowSummary,
  type MitmRule,
  type PendingBreakpoint,
} from '../api/ferry'

interface PathTreeNode {
  key: string       // full match prefix e.g. "/api/v1"
  segment: string   // display name e.g. "v1" or "/"
  depth: number
  count: number
  isLeaf: boolean
  children: PathTreeNode[]
}

interface FlatPathRow {
  key: string
  segment: string
  depth: number
  count: number
  hasChildren: boolean
  expanded: boolean
}

interface DomainEntry {
  host: string
  count: number
  decrypted: boolean
  hasHttps: boolean
  lastSeq: number
  allowlisted: boolean
  focused: boolean
  pathCount: number
}

const FOCUS_STORAGE_KEY = 'ferry.capture.focused_domains.v1'

const props = defineProps<{ clientIpFilter?: string; clientNameFilter?: string }>()
const emit = defineEmits<{ (e: 'clear-client-filter'): void }>()
const msg = useMessage()
const inDesktop = isWailsRuntime()

const subTab = ref<'flows' | 'rules' | 'breakpoints'>('flows')
const mitmStatus = ref<any>(null)
const caTrusted = ref<boolean>(false)
const trustingCA = ref(false)
const togglingCapture = ref(false)

// Flows & Domain + Path Structure Tree
const flows = ref<FlowSummary[]>([])
const selectedDomain = ref<string>('')   // '' = All Traffic
const selectedPathPrefix = ref<string>('') // '' = entire domain, '/api/v1' = path subtree
const focusedDomains = ref<string[]>(loadFocusedDomains())
const expandedDomains = ref<Record<string, boolean>>({})
const expandedPaths = ref<Record<string, boolean>>({})
const otherDomainsCollapsed = ref(false)

const domainSearch = ref('')
const domainFilter = ref<'all' | 'focused' | 'decrypted' | 'passthrough'>('all')
const flowSearch = ref('')
const flowTypeFilter = ref<'all' | 'api' | 'decrypted' | 'modified' | 'error'>('all')
const selectedFlow = ref<FlowRecord | null>(null)
const inspectorTab = ref<'response' | 'request' | 'resp_headers' | 'overview'>('response')
const prettyBody = ref(true)
const replaying = ref(false)

// Modals
const caModalOpen = ref(false)
const addHostModalOpen = ref(false)
const manualHostPattern = ref('')

// Rules (Map Local / Rewrite / Breakpoint / Delay)
const rules = ref<MitmRule[]>([])
const ruleModalOpen = ref(false)
const savingRule = ref(false)
const ruleForm = ref({
  id: '',
  name: '',
  enabled: true,
  action: 'map_local' as 'map_local' | 'rewrite' | 'breakpoint' | 'delay',
  url_pattern: '',
  method: '',
  phase: 'both',
  mock_status: 200,
  mock_body: '{\n  "ok": true\n}',
  replace_find: '',
  replace_with: '',
  delay_ms: 800,
})

// Breakpoints live editor
const breakpoints = ref<PendingBreakpoint[]>([])
const activeBpId = ref('')
const bpDraftStatus = ref(200)
const bpDraftBody = ref('')
const bpDraftHeaders = ref('')
const resolvingBp = ref(false)

let es: EventSource | null = null

const isRecording = computed(() => !!mitmStatus.value?.running)
const isLocalCapture = computed(() => !!mitmStatus.value?.running && !!mitmStatus.value?.sysproxy_use_mitm)

function loadFocusedDomains(): string[] {
  try {
    const raw = localStorage.getItem(FOCUS_STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return parsed.map(x => String(x).toLowerCase().trim()).filter(Boolean)
    }
  } catch {}
  return []
}

function saveFocusedDomains() {
  try {
    localStorage.setItem(FOCUS_STORAGE_KEY, JSON.stringify(focusedDomains.value))
  } catch {}
}

function isFocused(host: string): boolean {
  return focusedDomains.value.includes(host.toLowerCase())
}

function toggleFocusDomain(host: string) {
  const h = host.toLowerCase().trim()
  if (!h) return
  const idx = focusedDomains.value.indexOf(h)
  if (idx >= 0) {
    focusedDomains.value.splice(idx, 1)
    msg.info(`已取消置顶关注：${h}`)
  } else {
    focusedDomains.value.unshift(h)
    expandedDomains.value[h] = true
    msg.success(`已置顶关注域名：${h}`)
  }
  saveFocusedDomains()
}

function hostMatchesPattern(host: string, pattern: string): boolean {
  const h = host.toLowerCase().trim()
  const p = pattern.toLowerCase().trim()
  if (!h || !p) return false
  if (p === '*') return true
  if (p.startsWith('*.')) {
    const suf = p.slice(2)
    return h === suf || h.endsWith('.' + suf)
  }
  if (p.includes('*')) {
    const rx = new RegExp('^' + p.split('*').map(s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('.*') + '$', 'i')
    return rx.test(h)
  }
  return h === p
}

const decryptMode = computed<'allowlist' | 'smart' | 'all'>(() => {
  const m = mitmStatus.value?.decrypt_mode
  if (m === 'smart' || m === 'all' || m === 'allowlist') return m
  return mitmStatus.value?.decrypt_all ? 'all' : 'allowlist'
})

function decryptStateForHost(host: string): {
  decrypted: boolean
  reason: 'denylist' | 'allowlist' | 'smart_bypass' | 'smart_on' | 'all_on' | 'allowlist_off'
} {
  if (!host) return { decrypted: false, reason: 'allowlist_off' }
  const deny: string[] = mitmStatus.value?.denylist || []
  if (deny.some(pat => hostMatchesPattern(host, pat))) {
    return { decrypted: false, reason: 'denylist' }
  }
  const allow: string[] = mitmStatus.value?.allowlist || []
  if (decryptMode.value === 'all') {
    return { decrypted: true, reason: 'all_on' }
  }
  if (decryptMode.value === 'smart') {
    if (allow.some(pat => hostMatchesPattern(host, pat))) {
      return { decrypted: true, reason: 'allowlist' }
    }
    const bypass: string[] = mitmStatus.value?.smart_bypass_list || []
    if (bypass.some(pat => hostMatchesPattern(host, pat))) {
      return { decrypted: false, reason: 'smart_bypass' }
    }
    return { decrypted: true, reason: 'smart_on' }
  }
  if (allow.some(pat => hostMatchesPattern(host, pat))) {
    return { decrypted: true, reason: 'allowlist' }
  }
  return { decrypted: false, reason: 'allowlist_off' }
}

function isHostAllowlisted(host: string): boolean {
  return decryptStateForHost(host).decrypted
}

function lockTooltipForHost(host: string): string {
  const st = decryptStateForHost(host)
  switch (st.reason) {
    case 'smart_bypass':
      return '智能模式已自动跳过（系统/IM/支付/AI 等易触发证书锁定的域名）· 点击可强制开启解密并断开旧连接'
    case 'denylist':
      return '已手动关闭解密（跳过透传）· 点击重新开启解密并断开旧连接'
    case 'smart_on':
      return '智能全解密生效中 · 点击可将其加入跳过名单（恢复透传）'
    case 'all_on':
      return '全局解密生效中 · 点击可单独跳过此域名'
    case 'allowlist':
      return '已开启 HTTPS 解密 · 点击关闭解密（恢复安全透传）'
    default:
      return '未解密透传 · 点击开启此域名 HTTPS 解密并自动断开旧连接'
  }
}

function rootDomainOf(host: string): string {
  const parts = host.split('.').filter(Boolean)
  if (parts.length <= 2) return host
  return parts.slice(-2).join('.')
}

function cleanPathOnly(rawPath: string): string {
  if (!rawPath) return '/'
  const noQuery = rawPath.split('?')[0].split('#')[0].trim()
  if (!noQuery.startsWith('/')) return ''
  return noQuery
}

// Build Path Tree per domain
const pathTreesByHost = computed<Record<string, PathTreeNode[]>>(() => {
  const hostFlows = new Map<string, FlowSummary[]>()
  const ipOnly = (props.clientIpFilter || '').trim()
  for (const f of flows.value) {
    if (ipOnly && (f.client_ip || '') !== ipOnly) continue
    const h = (f.host || '').toLowerCase()
    if (!h) continue
    // Skip opaque CONNECT tunnel rows from path tree since they have no real path
    if (!f.decrypted && f.method === 'CONNECT') continue
    let arr = hostFlows.get(h)
    if (!arr) {
      arr = []
      hostFlows.set(h, arr)
    }
    arr.push(f)
  }

  const result: Record<string, PathTreeNode[]> = {}
  for (const [host, list] of hostFlows.entries()) {
    interface BuildNode {
      key: string
      segment: string
      depth: number
      count: number
      childrenMap: Map<string, BuildNode>
    }
    const rootMap = new Map<string, BuildNode>()

    for (const f of list) {
      const p = cleanPathOnly(f.path)
      if (!p) continue
      const segs = p.split('/').filter(Boolean)
      if (segs.length === 0) {
        const key = '/'
        let rn = rootMap.get(key)
        if (!rn) {
          rn = { key, segment: '/', depth: 0, count: 0, childrenMap: new Map() }
          rootMap.set(key, rn)
        }
        rn.count++
        continue
      }

      let curMap = rootMap
      let prefix = ''
      // Cap depth at 5 so ultra-deep URLs stay readable
      const maxDepth = Math.min(segs.length, 5)
      for (let i = 0; i < maxDepth; i++) {
        const seg = segs[i]
        prefix += '/' + seg
        let node = curMap.get(seg)
        if (!node) {
          node = { key: prefix, segment: seg, depth: i, count: 0, childrenMap: new Map() }
          curMap.set(seg, node)
        }
        node.count++
        curMap = node.childrenMap
      }
    }

    const toArray = (m: Map<string, BuildNode>): PathTreeNode[] => {
      const arr: PathTreeNode[] = []
      for (const n of m.values()) {
        const children = toArray(n.childrenMap)
        arr.push({
          key: n.key,
          segment: n.segment,
          depth: n.depth,
          count: n.count,
          isLeaf: children.length === 0,
          children,
        })
      }
      arr.sort((a, b) => {
        if (a.isLeaf !== b.isLeaf) return a.isLeaf ? 1 : -1
        if (b.count !== a.count) return b.count - a.count
        return a.segment.localeCompare(b.segment)
      })
      return arr
    }

    result[host] = toArray(rootMap)
  }
  return result
})

function flatPathsForHost(host: string): FlatPathRow[] {
  const roots = pathTreesByHost.value[host.toLowerCase()] || []
  const out: FlatPathRow[] = []
  const walk = (nodes: PathTreeNode[]) => {
    for (const n of nodes) {
      const hasChildren = n.children.length > 0
      const pKey = `${host.toLowerCase()}::${n.key}`
      // Auto-expand first level directories unless explicitly collapsed
      const expanded = expandedPaths.value[pKey] ?? (n.depth < 1)
      out.push({
        key: n.key,
        segment: n.segment,
        depth: n.depth,
        count: n.count,
        hasChildren,
        expanded,
      })
      if (hasChildren && expanded) {
        walk(n.children)
      }
    }
  }
  walk(roots)
  return out
}

function toggleExpandDomain(host: string) {
  const h = host.toLowerCase()
  expandedDomains.value[h] = !expandedDomains.value[h]
}

function toggleExpandPath(host: string, pathKey: string, currentExpanded: boolean) {
  const pKey = `${host.toLowerCase()}::${pathKey}`
  expandedPaths.value[pKey] = !currentExpanded
}

function selectDomainOnly(host: string) {
  selectedDomain.value = host
  selectedPathPrefix.value = ''
}

function selectDomainPath(host: string, pathKey: string) {
  selectedDomain.value = host
  selectedPathPrefix.value = pathKey
}

// Build left-hand Domain Tree dynamically from live traffic + focused + allowlist
const allDomainEntries = computed<DomainEntry[]>(() => {
  const map = new Map<string, DomainEntry>()
  const ipOnly = (props.clientIpFilter || '').trim()
  for (const f of flows.value) {
    if (ipOnly && (f.client_ip || '') !== ipOnly) continue
    const h = (f.host || '').toLowerCase()
    if (!h) continue
    let entry = map.get(h)
    if (!entry) {
      entry = {
        host: h,
        count: 0,
        decrypted: false,
        hasHttps: false,
        lastSeq: f.seq,
        allowlisted: isHostAllowlisted(h),
        focused: isFocused(h),
        pathCount: 0,
      }
      map.set(h, entry)
    }
    entry.count++
    if (f.scheme === 'https' || f.method === 'CONNECT') entry.hasHttps = true
    if (f.decrypted && f.scheme === 'https') entry.decrypted = true
    if (f.seq > entry.lastSeq) entry.lastSeq = f.seq
  }

  // Keep focused domains visible at top even before new traffic arrives
  for (const fh of focusedDomains.value) {
    if (!map.has(fh)) {
      map.set(fh, {
        host: fh,
        count: 0,
        decrypted: isHostAllowlisted(fh),
        hasHttps: true,
        lastSeq: 0,
        allowlisted: isHostAllowlisted(fh),
        focused: true,
        pathCount: 0,
      })
    }
  }

  // Also show allowlisted / denylisted hosts so users can always inspect or toggle them
  const allowlist: string[] = mitmStatus.value?.allowlist || []
  for (const pat of allowlist) {
    const clean = pat.replace(/^\*\./, '').toLowerCase()
    if (clean && !map.has(clean)) {
      map.set(clean, {
        host: pat,
        count: 0,
        decrypted: true,
        hasHttps: true,
        lastSeq: 0,
        allowlisted: true,
        focused: isFocused(pat),
        pathCount: 0,
      })
    }
  }
  const denylist: string[] = mitmStatus.value?.denylist || []
  for (const pat of denylist) {
    const clean = pat.replace(/^\*\./, '').toLowerCase()
    if (clean && !map.has(clean)) {
      map.set(clean, {
        host: pat,
        count: 0,
        decrypted: false,
        hasHttps: true,
        lastSeq: 0,
        allowlisted: false,
        focused: isFocused(pat),
        pathCount: 0,
      })
    }
  }

  for (const entry of map.values()) {
    entry.pathCount = (pathTreesByHost.value[entry.host] || []).length
  }

  let list = Array.from(map.values())
  const kw = domainSearch.value.trim().toLowerCase()
  if (kw) {
    list = list.filter(d => d.host.toLowerCase().includes(kw))
  }
  if (domainFilter.value === 'focused') {
    list = list.filter(d => d.focused)
  } else if (domainFilter.value === 'decrypted') {
    list = list.filter(d => d.allowlisted || d.decrypted)
  } else if (domainFilter.value === 'passthrough') {
    list = list.filter(d => !d.allowlisted && !d.decrypted)
  }

  list.sort((a, b) => {
    if (a.focused !== b.focused) return a.focused ? -1 : 1
    if (b.lastSeq !== a.lastSeq) return b.lastSeq - a.lastSeq
    return b.count - a.count
  })
  return list
})

const pinnedDomainEntries = computed(() => allDomainEntries.value.filter(d => d.focused))
const otherDomainEntries = computed(() => allDomainEntries.value.filter(d => !d.focused))

const filteredFlows = computed(() => {
  const kw = flowSearch.value.trim().toLowerCase()
  const dom = selectedDomain.value.toLowerCase()
  const pathPre = selectedPathPrefix.value
  const ipOnly = (props.clientIpFilter || '').trim()
  return flows.value.filter(f => {
    if (ipOnly && (f.client_ip || '') !== ipOnly) return false
    if (dom) {
      const fh = (f.host || '').toLowerCase()
      if (dom.startsWith('*.')) {
        if (!hostMatchesPattern(fh, dom)) return false
      } else if (fh !== dom) {
        return false
      }
      if (pathPre) {
        const fp = cleanPathOnly(f.path)
        if (pathPre === '/') {
          if (fp !== '/') return false
        } else {
          if (!(fp === pathPre || fp.startsWith(pathPre + '/'))) return false
        }
      }
    }
    if (flowTypeFilter.value === 'api') {
      const ct = (f.content_type || '').toLowerCase()
      if (!ct.includes('json') && !ct.includes('xml') && !f.path.includes('/api')) return false
    } else if (flowTypeFilter.value === 'decrypted') {
      if (!f.decrypted) return false
    } else if (flowTypeFilter.value === 'modified') {
      if (!f.modified) return false
    } else if (flowTypeFilter.value === 'error') {
      if (!f.error && !(f.status_code >= 400)) return false
    }
    if (kw) {
      const hit =
        (f.url || '').toLowerCase().includes(kw) ||
        (f.host || '').toLowerCase().includes(kw) ||
        (f.path || '').toLowerCase().includes(kw) ||
        (f.method || '').toLowerCase().includes(kw) ||
        String(f.status_code || '').includes(kw)
      if (!hit) return false
    }
    return true
  })
})

const activeBp = computed(() => breakpoints.value.find(b => b.id === activeBpId.value) || breakpoints.value[0] || null)

watch(activeBp, (bp) => {
  if (!bp) return
  activeBpId.value = bp.id
  bpDraftStatus.value = bp.status_code || 200
  bpDraftBody.value = bp.body || ''
  bpDraftHeaders.value = JSON.stringify(bp.headers || {}, null, 2)
})

const parsedQueryParams = computed<Array<[string, string]>>(() => {
  const raw = selectedFlow.value?.url || ''
  try {
    const u = new URL(raw)
    return Array.from(u.searchParams.entries())
  } catch {
    return []
  }
})

function formatBodyDisplay(raw: string | undefined, contentType?: string): string {
  if (!raw) return ''
  if (!prettyBody.value) return raw
  const trimmed = raw.trim()
  if ((contentType || '').toLowerCase().includes('json') || trimmed.startsWith('{') || trimmed.startsWith('[')) {
    try {
      return JSON.stringify(JSON.parse(trimmed), null, 2)
    } catch {}
  }
  return raw
}

function shortContentType(f: FlowSummary): string {
  if (!f.decrypted && f.method === 'CONNECT') return 'HTTPS透传'
  const ct = (f.content_type || '').toLowerCase()
  if (ct.includes('json')) return 'JSON'
  if (ct.includes('html')) return 'HTML'
  if (ct.includes('javascript')) return 'JS'
  if (ct.includes('css')) return 'CSS'
  if (ct.includes('image')) return 'IMG'
  if (ct.includes('xml')) return 'XML'
  if (ct.includes('text/plain')) return 'TEXT'
  if (ct.includes('protobuf') || ct.includes('octet-stream')) return 'BIN'
  return f.scheme?.toUpperCase() || '--'
}

function methodClass(m: string): string {
  switch ((m || '').toUpperCase()) {
    case 'GET': return 'm-get'
    case 'POST': return 'm-post'
    case 'PUT':
    case 'PATCH': return 'm-put'
    case 'DELETE': return 'm-del'
    case 'CONNECT': return 'm-conn'
    default: return 'm-other'
  }
}

function statusClass(f: FlowSummary): string {
  if (f.error) return 's-err'
  if (!f.status_code) return 's-muted'
  if (f.status_code >= 500) return 's-err'
  if (f.status_code >= 400) return 's-warn'
  if (f.status_code >= 300) return 's-3xx'
  return 's-ok'
}

let loadAllInFlight: Promise<void> | null = null

function loadAll(): Promise<void> {
  if (loadAllInFlight) return loadAllInFlight
  loadAllInFlight = (async () => {
    try {
      const [st, fl, rl, bp] = await Promise.all([
        api<any>('/api/status'),
        api<{ flows: FlowSummary[] }>('/api/mitm/flows'),
        api<{ rules: MitmRule[] }>('/api/mitm/rules'),
        api<{ breakpoints: PendingBreakpoint[] }>('/api/mitm/breakpoints'),
      ])
      mitmStatus.value = st.mitm
      flows.value = fl.flows || []
      rules.value = rl.rules || []
      breakpoints.value = bp.breakpoints || []
      if (inDesktop) {
        caTrusted.value = await checkCATrusted()
      }
    } catch (e: any) {
      msg.error('加载抓包状态失败: ' + e.message)
    } finally {
      loadAllInFlight = null
    }
  })()
  return loadAllInFlight
}

async function patchMitm(patch: Record<string, any>, tip?: string) {
  try {
    const res = await api<any>('/api/mitm/config', { method: 'POST', body: JSON.stringify(patch) })
    mitmStatus.value = res.mitm
    if (tip) msg.success(tip)
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function toggleRecordMaster() {
  if (togglingCapture.value) return
  togglingCapture.value = true
  try {
    if (!isRecording.value) {
      await patchMitm(
        { enabled: true, sysproxy_use_mitm: true },
        '已开始本机抓包（经过的域名将实时显示在左侧列表，点 🔒 按需解密 HTTPS）'
      )
    } else {
      await patchMitm(
        { enabled: false, sysproxy_use_mitm: false },
        '已停止抓包，系统代理已自动恢复至默认分流端口'
      )
    }
  } finally {
    togglingCapture.value = false
  }
}

async function toggleLocalIntercept(val: boolean) {
  if (val && !isRecording.value) {
    await patchMitm({ enabled: true, sysproxy_use_mitm: true }, '已启动抓包并接管本机浏览器流量')
  } else {
    await patchMitm(
      { sysproxy_use_mitm: val },
      val ? '已接管本机浏览器流量（经 :18888 → 分流内核）' : '已释放本机流量（系统代理已切回分流端口）'
    )
  }
}

async function setDecryptMode(mode: 'allowlist' | 'smart' | 'all') {
  if (decryptMode.value === mode) return
  try {
    const res = await api<any>('/api/mitm/config', {
      method: 'POST',
      body: JSON.stringify({ decrypt_mode: mode }),
    })
    mitmStatus.value = res.mitm
    const closed = Number(res.closed_tunnels || 0)
    const closedNote = closed > 0 ? `（已自动断开 ${closed} 条旧连接）` : ''
    if (mode === 'smart') {
      if (inDesktop && !caTrusted.value) {
        msg.warning(`已切为「智能全解密」${closedNote}；请先点右上角「安装根证书」信任本机 CA`)
      } else {
        msg.success(`已切为「智能全解密」：默认直接解密普通网页/API，自动跳过系统/IM/支付域名${closedNote}`)
      }
    } else if (mode === 'all') {
      msg.warning(`已切为「全局解密（无跳过）」${closedNote}`)
    } else {
      msg.success(`已切为「按域名解密」：仅解密左侧点亮 🔓 的域名${closedNote}`)
    }
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function toggleDomainDecrypt(host: string, currentlyAllowed: boolean) {
  if (!host) return
  const nextDecrypt = !currentlyAllowed
  try {
    const res = await api<any>('/api/mitm/host-decrypt', {
      method: 'POST',
      body: JSON.stringify({ host, decrypt: nextDecrypt }),
    })
    mitmStatus.value = res.mitm
    const closed = Number(res.closed_tunnels || 0)
    const closedNote = closed > 0 ? `，已自动断开 ${closed} 条旧连接` : ''
    if (nextDecrypt) {
      expandedDomains.value[host.toLowerCase()] = true
      if (inDesktop && !caTrusted.value) {
        msg.warning(`已开启 ${host} 解密${closedNote}；首次解密请先点右上角「安装根证书」`)
      } else {
        msg.success(`已开启 ${host} 的 HTTPS 解密${closedNote}，后续新请求将直接出明文`)
      }
    } else {
      msg.success(`已关闭 ${host} 的 HTTPS 解密（恢复安全透传${closedNote}）`)
    }
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function addManualAllowHost() {
  const h = manualHostPattern.value.trim()
  if (!h) return
  try {
    const res = await api<any>('/api/mitm/allowlist/add', {
      method: 'POST',
      body: JSON.stringify({ host: h }),
    })
    mitmStatus.value = res.mitm
    manualHostPattern.value = ''
    addHostModalOpen.value = false
    msg.success(`已添加 HTTPS 解密域名：${h}${res.closed_tunnels ? `（已断开 ${res.closed_tunnels} 条旧连接）` : ''}`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function onTrustRootCA() {
  trustingCA.value = true
  try {
    const tip = await trustRootCA()
    caTrusted.value = await checkCATrusted()
    msg.success(tip)
  } catch (e: any) {
    const t = e?.message || String(e)
    if (t.includes('已取消')) msg.info(t)
    else msg.error(t)
  } finally {
    trustingCA.value = false
  }
}

async function openFlow(id: string) {
  try {
    const rec = await api<FlowRecord>(`/api/mitm/flows/${encodeURIComponent(id)}`)
    selectedFlow.value = rec
    if (!rec.decrypted && rec.method === 'CONNECT') {
      inspectorTab.value = 'overview'
    } else if (rec.resp_body) {
      inspectorTab.value = 'response'
    } else {
      inspectorTab.value = 'request'
    }
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function clearFlows() {
  try {
    await api('/api/mitm/flows', { method: 'DELETE' })
    flows.value = []
    selectedFlow.value = null
    selectedPathPrefix.value = ''
    msg.success('已清空所有抓包记录')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function replaySelectedFlow() {
  if (!selectedFlow.value || replaying.value) return
  replaying.value = true
  try {
    const res = await api<{ status_code: number }>(`/api/mitm/flows/${encodeURIComponent(selectedFlow.value.id)}/replay`, {
      method: 'POST',
    })
    msg.success(`重放完成（HTTP ${res.status_code}），新记录已出现在列表顶部`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    replaying.value = false
  }
}

async function copyAsCurl() {
  const f = selectedFlow.value
  if (!f) return
  const parts: string[] = [`curl -X ${f.method || 'GET'} '${f.url.replace(/'/g, "'\\''")}'`]
  for (const [k, v] of Object.entries(f.req_headers || {})) {
    const lk = k.toLowerCase()
    if (lk === 'host' || lk === 'content-length') continue
    parts.push(`  -H '${k}: ${String(v).replace(/'/g, "'\\''")}'`)
  }
  if (f.req_body) {
    parts.push(`  --data-raw '${f.req_body.replace(/'/g, "'\\''")}'`)
  }
  try {
    await navigator.clipboard.writeText(parts.join(' \\\n'))
    msg.success('已复制为 cURL 命令')
  } catch {
    msg.error('复制失败')
  }
}

async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text)
    msg.success(`已复制${label}`)
  } catch {
    msg.error('复制失败')
  }
}

function openMockFromFlow(f: FlowRecord) {
  const urlNoQuery = f.url.split('?')[0]
  ruleForm.value = {
    id: '',
    name: `Mock ${f.path.slice(0, 32) || f.host}`,
    enabled: true,
    action: 'map_local',
    url_pattern: `*${urlNoQuery}*`,
    method: f.method,
    phase: 'both',
    mock_status: f.status_code || 200,
    mock_body: formatBodyDisplay(f.resp_body, f.content_type) || '{\n  "ok": true\n}',
    replace_find: '',
    replace_with: '',
    delay_ms: 800,
  }
  ruleModalOpen.value = true
}

async function createBreakpointFromFlow(f: FlowRecord) {
  const urlNoQuery = f.url.split('?')[0]
  try {
    await api('/api/mitm/rules', {
      method: 'POST',
      body: JSON.stringify({
        name: `断点 ${f.path.slice(0, 28) || f.host}`,
        enabled: true,
        action: 'breakpoint',
        url_pattern: `*${urlNoQuery}*`,
        method: f.method,
        phase: 'both',
      }),
    })
    msg.success(`已为 ${f.path || f.host} 添加实时断点，下次触发将自动暂停等待编辑`)
    await loadAll()
  } catch (e: any) {
    msg.error(e.message)
  }
}

function openCreateRuleModal() {
  ruleForm.value = {
    id: '',
    name: '',
    enabled: true,
    action: 'map_local',
    url_pattern: '',
    method: '',
    phase: 'both',
    mock_status: 200,
    mock_body: '{\n  "ok": true\n}',
    replace_find: '',
    replace_with: '',
    delay_ms: 800,
  }
  ruleModalOpen.value = true
}

function openEditRuleModal(r: MitmRule) {
  ruleForm.value = {
    id: r.id,
    name: r.name,
    enabled: r.enabled,
    action: (r.action as any) || 'map_local',
    url_pattern: r.url_pattern,
    method: r.method || '',
    phase: r.phase || 'both',
    mock_status: r.mock_status || 200,
    mock_body: r.mock_body || '',
    replace_find: r.replace_find || '',
    replace_with: r.replace_with || '',
    delay_ms: r.delay_ms || 800,
  }
  ruleModalOpen.value = true
}

async function saveRuleModal() {
  if (!ruleForm.value.name.trim() || !ruleForm.value.url_pattern.trim()) {
    return msg.warning('请填写规则名称与 URL 匹配模式')
  }
  savingRule.value = true
  try {
    await api('/api/mitm/rules', {
      method: 'POST',
      body: JSON.stringify(ruleForm.value),
    })
    ruleModalOpen.value = false
    msg.success('改包 / 断点规则已保存')
    await loadAll()
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingRule.value = false
  }
}

async function toggleRule(r: MitmRule) {
  try {
    const res = await api<{ rules: MitmRule[] }>(`/api/mitm/rules/${encodeURIComponent(r.id)}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled: !r.enabled }),
    })
    rules.value = res.rules || []
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function deleteRule(id: string) {
  try {
    await api(`/api/mitm/rules/${encodeURIComponent(id)}`, { method: 'DELETE' })
    msg.success('已删除规则')
    await loadAll()
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function resolveBp(action: 'resume' | 'pass' | 'abort') {
  const bp = activeBp.value
  if (!bp || resolvingBp.value) return
  resolvingBp.value = true
  try {
    const payload: any = { action }
    if (action === 'resume') {
      payload.status_code = bpDraftStatus.value
      payload.body = bpDraftBody.value
      try {
        const parsedH = JSON.parse(bpDraftHeaders.value || '{}')
        if (parsedH && typeof parsedH === 'object') payload.headers = parsedH
      } catch {
        msg.warning('请求/响应头 JSON 格式无效，请检查后再放行')
        return
      }
    }
    await api(`/api/mitm/breakpoints/${encodeURIComponent(bp.id)}/resolve`, {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    msg.success(action === 'abort' ? '已中止该请求' : action === 'resume' ? '已应用修改并放行' : '已原样放行')
    await loadAll()
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    resolvingBp.value = false
  }
}

function closeSSE() {
  if (es) { es.close(); es = null }
}

function connectSSE() {
  closeSSE()
  es = new EventSource(apiURL('/api/mitm/events'))
  es.onmessage = (ev) => {
    try {
      const m = JSON.parse(ev.data)
      if (m.type === 'flow' && m.payload) {
        const idx = flows.value.findIndex(x => x.id === m.payload.id)
        if (idx >= 0) flows.value[idx] = m.payload
        else flows.value.unshift(m.payload)
        if (flows.value.length > 600) flows.value.pop()
      } else if (m.type === 'cleared') {
        flows.value = []
        selectedFlow.value = null
      } else if (m.type === 'bp_added') {
        loadAll()
        subTab.value = 'breakpoints'
        msg.warning('命中实时断点，已暂停等待处理')
      } else if (m.type === 'bp_resolved') {
        loadAll()
      }
    } catch {}
  }
}

let capActive = false
let skipInitialActivate = false
function onCapSuspend() { closeSSE() }
function onCapResume() {
  if (!capActive) return
  loadAll()
  connectSSE()
}

onMounted(() => {
  capActive = true
  skipInitialActivate = true
  loadAll()
  connectSSE()
  window.addEventListener('ferry:suspend', onCapSuspend)
  window.addEventListener('ferry:resume', onCapResume)
})

onActivated(() => {
  if (skipInitialActivate) {
    skipInitialActivate = false
    return
  }
  capActive = true
  loadAll()
  connectSSE()
})

onDeactivated(() => {
  capActive = false
  skipInitialActivate = false
  closeSSE()
})

onUnmounted(() => {
  capActive = false
  window.removeEventListener('ferry:suspend', onCapSuspend)
  window.removeEventListener('ferry:resume', onCapResume)
  closeSSE()
})
</script>

<template>
  <div class="cap-shell">
    <!-- Top Workbench Toolbar -->
    <div class="cap-topbar">
      <div class="tb-left">
        <button
          class="rec-btn"
          :class="{ active: isRecording }"
          :disabled="togglingCapture"
          @click="toggleRecordMaster"
        >
          <Square v-if="isRecording" :size="12" />
          <Play v-else :size="12" />
          <span>{{ isRecording ? '停止抓包' : '开始抓包' }}</span>
        </button>

        <NButton size="tiny" secondary :disabled="flows.length === 0" title="清空当前所有抓包记录" @click="clearFlows">
          <template #icon><Eraser :size="13" /></template>
          清空记录
        </NButton>

        <div class="tb-switch" :class="{ active: isLocalCapture }">
          <span>本机流量</span>
          <NSwitch :value="!!mitmStatus?.sysproxy_use_mitm" size="small" @update:value="toggleLocalIntercept" />
        </div>

        <div class="tb-switch" :class="{ active: !!mitmStatus?.allow_lan }">
          <Smartphone :size="13" />
          <span>手机接入</span>
          <NSwitch :value="!!mitmStatus?.allow_lan" size="small" @update:value="v => patchMitm({ allow_lan: v }, v ? '已开放局域网手机代理 :' + (mitmStatus?.port || 18888) : '已关闭手机局域网接入')" />
        </div>

        <div class="seg-group" title="选择 HTTPS 解密策略">
          <NTooltip trigger="hover">
            <template #trigger>
              <button class="seg-btn" :class="{ active: decryptMode === 'smart' }" @click="setDecryptMode('smart')">智能全解密</button>
            </template>
            默认直接解密网页与 API，自动跳过内置 {{ (mitmStatus?.smart_bypass_list || []).length }} 条易报错域名（Apple/iCloud/微信/网银/AI IDE 等）
          </NTooltip>
          <NTooltip trigger="hover">
            <template #trigger>
              <button class="seg-btn" :class="{ active: decryptMode === 'allowlist' }" @click="setDecryptMode('allowlist')">按域名</button>
            </template>
            默认全部 HTTPS 安全透传，仅解密你在左侧点亮绿色 🔓 的域名
          </NTooltip>
        </div>

        <NTag v-if="mitmStatus?.allow_lan && mitmStatus?.lan_ips?.length" size="small" type="info" :bordered="false" class="mono">
          {{ mitmStatus.lan_ips[0] }}:{{ mitmStatus.port }}
        </NTag>
      </div>

      <div class="tb-right">
        <div class="seg-group">
          <button class="seg-btn" :class="{ active: subTab === 'flows' }" @click="subTab = 'flows'">
            抓包 ({{ flows.length }})
          </button>
          <button class="seg-btn" :class="{ active: subTab === 'rules' }" @click="subTab = 'rules'">
            改包 / Mock ({{ rules.length }})
          </button>
          <button class="seg-btn" :class="{ active: subTab === 'breakpoints', alert: breakpoints.length > 0 }" @click="subTab = 'breakpoints'">
            断点 ({{ breakpoints.length }})
          </button>
        </div>

        <NButton
          size="tiny"
          :type="caTrusted ? 'default' : 'warning'"
          :secondary="!caTrusted"
          :quaternary="caTrusted"
          @click="caModalOpen = true"
        >
          <template #icon>
            <ShieldCheck v-if="caTrusted" :size="13" style="color: #16a34a" />
            <ShieldAlert v-else :size="13" />
          </template>
          {{ caTrusted ? '证书已信任' : '安装根证书' }}
        </NButton>

        <NPopover trigger="click" placement="bottom-end" style="width: 280px">
          <template #trigger>
            <NButton size="tiny" quaternary title="抓包高级选项">
              <template #icon><Settings2 :size="14" /></template>
            </NButton>
          </template>
          <div class="adv-pop">
            <div class="adv-title">高级抓包选项</div>
            <div class="adv-row">
              <div>
                <div class="adv-lbl">禁用 QUIC / HTTP3</div>
                <div class="adv-sub">防止 Chrome 走 UDP 绕过 HTTPS 抓包</div>
              </div>
              <NSwitch :value="!!mitmStatus?.block_quic" size="small" @update:value="v => patchMitm({ block_quic: v }, v ? '已拦截白名单域名 QUIC 流量' : '已关闭 QUIC 拦截')" />
            </div>
            <div class="adv-row">
              <div>
                <div class="adv-lbl">强制全局解密（不跳过任何域名）</div>
                <div class="adv-sub">会连同 Apple / 微信 / 网银一起解密，容易触发证书报错，日常用「智能全解密」即可</div>
              </div>
              <NSwitch :value="decryptMode === 'all'" size="small" @update:value="v => setDecryptMode(v ? 'all' : 'smart')" />
            </div>
            <div class="adv-foot mono">
              端口 :{{ mitmStatus?.port || 18888 }} · 内置跳过 {{ (mitmStatus?.smart_bypass_list || []).length }} 项 · 手动白/黑名单 {{ (mitmStatus?.allowlist || []).length }}/{{ (mitmStatus?.denylist || []).length }}
            </div>
          </div>
        </NPopover>
      </div>
    </div>

    <!-- ============================================================ -->
    <!-- SUB-TAB 1: DOMAIN STRUCTURE TREE + SEQUENCE + INSPECTOR     -->
    <!-- ============================================================ -->
    <div v-if="subTab === 'flows'" class="workbench">
      <!-- LEFT PANE: Domain Structure Tree (Focused/Pinned Domains + Expandable Path Tree) -->
      <aside class="domain-pane">
        <div class="pane-head">
          <span class="pane-title">域名结构树 ({{ allDomainEntries.length }})</span>
          <NButton size="tiny" quaternary title="手动添加通配符解密域名 (如 *.api.example.com)" @click="addHostModalOpen = true">
            <template #icon><Plus :size="13" /></template>
          </NButton>
        </div>

        <div class="domain-controls">
          <NInput v-model:value="domainSearch" size="tiny" clearable placeholder="搜索域名...">
            <template #prefix><Search :size="12" /></template>
          </NInput>
          <div class="mini-pills">
            <button :class="{ active: domainFilter === 'all' }" @click="domainFilter = 'all'">全部</button>
            <button :class="{ active: domainFilter === 'focused' }" @click="domainFilter = 'focused'">
              关注{{ focusedDomains.length ? ` (${focusedDomains.length})` : '' }}
            </button>
            <button :class="{ active: domainFilter === 'decrypted' }" @click="domainFilter = 'decrypted'">已解密</button>
            <button :class="{ active: domainFilter === 'passthrough' }" @click="domainFilter = 'passthrough'">未解密</button>
          </div>
        </div>

        <div class="domain-list">
          <div
            class="dom-row all-row"
            :class="{ active: selectedDomain === '' }"
            @click="selectDomainOnly('')"
          >
            <Globe :size="13" class="dom-ic" />
            <span class="dom-name">全部流量</span>
            <span class="dom-cnt">{{ flows.length }}</span>
          </div>

          <!-- Pinned / Focused Domains Section -->
          <template v-if="pinnedDomainEntries.length > 0">
            <div class="tree-section-head">
              <Pin :size="11" />
              <span>已关注置顶 ({{ pinnedDomainEntries.length }})</span>
            </div>

            <template v-for="d in pinnedDomainEntries" :key="'pin-' + d.host">
              <div
                class="dom-row"
                :class="{ active: selectedDomain === d.host && !selectedPathPrefix }"
                @click="selectDomainOnly(d.host)"
              >
                <button
                  class="exp-btn"
                  :class="{ invisible: d.pathCount === 0 }"
                  :title="expandedDomains[d.host] ? '收起路径树' : '展开路径树'"
                  @click.stop="toggleExpandDomain(d.host)"
                >
                  <ChevronDown v-if="expandedDomains[d.host]" :size="12" />
                  <ChevronRight v-else :size="12" />
                </button>

                <NTooltip trigger="hover" placement="right">
                  <template #trigger>
                    <button
                      class="lock-btn"
                      :class="{ unlocked: d.allowlisted }"
                      @click.stop="toggleDomainDecrypt(d.host, d.allowlisted)"
                    >
                      <Unlock v-if="d.allowlisted" :size="11" />
                      <Lock v-else :size="11" />
                    </button>
                  </template>
                  {{ lockTooltipForHost(d.host) }}
                </NTooltip>

                <span class="dom-name mono" :title="d.host">{{ d.host }}</span>

                <NTooltip trigger="hover" placement="top">
                  <template #trigger>
                    <button class="pin-btn pinned" @click.stop="toggleFocusDomain(d.host)">
                      <Pin :size="11" />
                    </button>
                  </template>
                  取消关注置顶
                </NTooltip>
                <span class="dom-cnt">{{ d.count }}</span>
              </div>

              <!-- Path Tree Children -->
              <div v-if="expandedDomains[d.host] && d.pathCount > 0" class="path-tree-wrap">
                <div
                  v-for="pr in flatPathsForHost(d.host)"
                  :key="d.host + pr.key"
                  class="path-row"
                  :class="{ active: selectedDomain === d.host && selectedPathPrefix === pr.key }"
                  :style="{ paddingLeft: (18 + pr.depth * 13) + 'px' }"
                  @click="selectDomainPath(d.host, pr.key)"
                >
                  <button
                    class="exp-btn"
                    :class="{ invisible: !pr.hasChildren }"
                    @click.stop="toggleExpandPath(d.host, pr.key, pr.expanded)"
                  >
                    <ChevronDown v-if="pr.expanded" :size="11" />
                    <ChevronRight v-else :size="11" />
                  </button>
                  <FolderOpen v-if="pr.hasChildren && pr.expanded" :size="12" class="path-ic folder" />
                  <Folder v-else-if="pr.hasChildren" :size="12" class="path-ic folder" />
                  <FileCode2 v-else :size="12" class="path-ic leaf" />
                  <span class="path-seg mono" :title="pr.key">{{ pr.segment }}</span>
                  <span class="dom-cnt">{{ pr.count }}</span>
                </div>
              </div>
            </template>
          </template>

          <!-- Other Domains Section (collapsible when focused domains exist) -->
          <template v-if="otherDomainEntries.length > 0">
            <div
              v-if="pinnedDomainEntries.length > 0"
              class="tree-section-head clickable"
              @click="otherDomainsCollapsed = !otherDomainsCollapsed"
            >
              <ChevronRight v-if="otherDomainsCollapsed" :size="11" />
              <ChevronDown v-else :size="11" />
              <span>其它域名 ({{ otherDomainEntries.length }})</span>
            </div>

            <template v-if="!otherDomainsCollapsed || pinnedDomainEntries.length === 0">
              <template v-for="d in otherDomainEntries" :key="d.host">
                <div
                  class="dom-row"
                  :class="{ active: selectedDomain === d.host && !selectedPathPrefix }"
                  @click="selectDomainOnly(d.host)"
                >
                  <button
                    class="exp-btn"
                    :class="{ invisible: d.pathCount === 0 }"
                    :title="expandedDomains[d.host] ? '收起路径树' : '展开路径树'"
                    @click.stop="toggleExpandDomain(d.host)"
                  >
                    <ChevronDown v-if="expandedDomains[d.host]" :size="12" />
                    <ChevronRight v-else :size="12" />
                  </button>

                  <NTooltip trigger="hover" placement="right">
                    <template #trigger>
                      <button
                        class="lock-btn"
                        :class="{ unlocked: d.allowlisted }"
                        @click.stop="toggleDomainDecrypt(d.host, d.allowlisted)"
                      >
                        <Unlock v-if="d.allowlisted" :size="11" />
                        <Lock v-else :size="11" />
                      </button>
                    </template>
                    {{ lockTooltipForHost(d.host) }}
                  </NTooltip>

                  <span class="dom-name mono" :title="d.host">{{ d.host }}</span>

                  <NTooltip trigger="hover" placement="top">
                    <template #trigger>
                      <button class="pin-btn" @click.stop="toggleFocusDomain(d.host)">
                        <Pin :size="11" />
                      </button>
                    </template>
                    关注并置顶此域名
                  </NTooltip>
                  <span class="dom-cnt">{{ d.count }}</span>
                </div>

                <!-- Path Tree Children -->
                <div v-if="expandedDomains[d.host] && d.pathCount > 0" class="path-tree-wrap">
                  <div
                    v-for="pr in flatPathsForHost(d.host)"
                    :key="d.host + pr.key"
                    class="path-row"
                    :class="{ active: selectedDomain === d.host && selectedPathPrefix === pr.key }"
                    :style="{ paddingLeft: (18 + pr.depth * 13) + 'px' }"
                    @click="selectDomainPath(d.host, pr.key)"
                  >
                    <button
                      class="exp-btn"
                      :class="{ invisible: !pr.hasChildren }"
                      @click.stop="toggleExpandPath(d.host, pr.key, pr.expanded)"
                    >
                      <ChevronDown v-if="pr.expanded" :size="11" />
                      <ChevronRight v-else :size="11" />
                    </button>
                    <FolderOpen v-if="pr.hasChildren && pr.expanded" :size="12" class="path-ic folder" />
                    <Folder v-else-if="pr.hasChildren" :size="12" class="path-ic folder" />
                    <FileCode2 v-else :size="12" class="path-ic leaf" />
                    <span class="path-seg mono" :title="pr.key">{{ pr.segment }}</span>
                    <span class="dom-cnt">{{ pr.count }}</span>
                  </div>
                </div>
              </template>
            </template>
          </template>

          <div v-if="allDomainEntries.length === 0" class="dom-empty">
            {{ isRecording ? '等待流量经过，域名会自动出现在这里...' : '开启抓包后，访问过的域名会自动列在此处' }}
          </div>
        </div>

        <div class="dom-foot">
          点 <Lock :size="10" style="vertical-align:-1px" /> 解密后可点 ▸ 展开路径树；点 <Pin :size="10" style="vertical-align:-1px" /> 关注置顶
        </div>
      </aside>

      <!-- RIGHT SIDE: Top Sequence Table + Bottom Request/Response Inspector -->
      <div class="right-split">
        <!-- TOP-RIGHT: Request Sequence List -->
        <section class="seq-pane">
          <div class="seq-toolbar">
            <div class="row-gap">
              <div class="mini-pills">
                <button :class="{ active: flowTypeFilter === 'all' }" @click="flowTypeFilter = 'all'">全部</button>
                <button :class="{ active: flowTypeFilter === 'api' }" @click="flowTypeFilter = 'api'">API / JSON</button>
                <button :class="{ active: flowTypeFilter === 'decrypted' }" @click="flowTypeFilter = 'decrypted'">已解密</button>
                <button :class="{ active: flowTypeFilter === 'modified' }" @click="flowTypeFilter = 'modified'">已改包</button>
                <button :class="{ active: flowTypeFilter === 'error' }" @click="flowTypeFilter = 'error'">错误</button>
              </div>
              <NTag
                v-if="props.clientIpFilter"
                size="tiny"
                type="success"
                closable
                :bordered="false"
                class="mono"
                @close="emit('clear-client-filter')"
              >
                仅看设备：{{ props.clientNameFilter || props.clientIpFilter }} ({{ props.clientIpFilter }})
              </NTag>
              <NTag
                v-if="selectedDomain"
                size="tiny"
                type="info"
                closable
                :bordered="false"
                class="mono"
                @close="selectDomainOnly('')"
              >
                {{ selectedDomain }}{{ selectedPathPrefix }}
              </NTag>
            </div>
            <div class="row-gap">
              <NInput v-model:value="flowSearch" size="tiny" clearable placeholder="过滤路径 / 状态码 / 方法..." style="width: 200px">
                <template #prefix><Search :size="12" /></template>
              </NInput>
            </div>
          </div>

          <!-- Actionable Empty State -->
          <div v-if="filteredFlows.length === 0" class="empty-guide">
            <template v-if="!isRecording">
              <div class="eg-title">抓包代理未启动</div>
              <div class="eg-sub">点击下方按钮一键接管本机浏览器流量，所有经过的域名会先安全透传显示在左侧，点 🔒 按需解密后即可展开路径树与明文。</div>
              <NButton size="small" type="primary" :loading="togglingCapture" @click="toggleRecordMaster">
                <template #icon><Play :size="13" /></template>
                开始抓包
              </NButton>
            </template>
            <template v-else-if="!mitmStatus?.sysproxy_use_mitm && !mitmStatus?.allow_lan">
              <div class="eg-title">抓包端口 :{{ mitmStatus?.port || 18888 }} 已启动，但尚未接入任何流量</div>
              <div class="eg-sub">当前 Mac 系统代理仍直连分流端口，所以列表为空。点击下方按钮立即接管本机浏览器流量，或开启「手机接入」抓手机包。</div>
              <div class="row-gap">
                <NButton size="small" type="primary" @click="toggleLocalIntercept(true)">一键接管本机浏览器流量</NButton>
                <NButton size="small" secondary @click="patchMitm({ allow_lan: true }, '已开启手机局域网接入')">开启手机局域网接入</NButton>
              </div>
            </template>
            <template v-else>
              <div class="eg-title">{{ flows.length > 0 ? '当前筛选条件下无匹配请求' : '正在监听流量，刷新任意网页即可看到请求' }}</div>
              <div class="eg-sub">
                {{ flows.length > 0 ? '可切换左侧域名/路径或清空上方搜索条件。' : 'HTTPS 流量默认安全透传；在左侧找到目标域名后点 🔒 开启解密，刷新即可展开该域名的 Path 路径树。' }}
              </div>
            </template>
          </div>

          <!-- Clean Aligned Request Table -->
          <div v-else class="seq-table">
            <div class="seq-thead">
              <span></span>
              <span>方法</span>
              <span>状态</span>
              <span>{{ selectedDomain ? '路径' : '域名 / 路径' }}</span>
              <span>类型</span>
              <span class="ta-r">大小</span>
              <span class="ta-r">耗时</span>
            </div>
            <div class="seq-tbody">
              <div
                v-for="f in filteredFlows"
                :key="f.id"
                class="seq-row"
                :class="{ active: selectedFlow?.id === f.id, passthrough: !f.decrypted && f.method === 'CONNECT' }"
                @click="openFlow(f.id)"
              >
                <span class="col-lock">
                  <Unlock v-if="f.decrypted && f.scheme === 'https'" :size="11" style="color: #16a34a" />
                  <Lock v-else-if="!f.decrypted" :size="11" style="color: var(--native-muted)" />
                  <Globe v-else :size="11" style="color: var(--native-accent)" />
                </span>
                <span class="mono method-badge" :class="methodClass(f.method)">{{ f.method }}</span>
                <span class="mono st-badge" :class="statusClass(f)">{{ f.error ? 'ERR' : (f.status_code || '--') }}</span>
                <span class="mono path-cell" :title="f.url">
                  <span v-if="!selectedDomain" class="host-dim">{{ f.host }}</span>
                  <span>{{ !f.decrypted && f.method === 'CONNECT' ? '  (HTTPS 未解密透传)' : f.path }}</span>
                  <NTag v-if="f.modified" size="tiny" type="warning" :bordered="false" style="margin-left:6px">改包</NTag>
                </span>
                <span class="type-cell">{{ shortContentType(f) }}</span>
                <span class="mono muted ta-r">{{ f.resp_size ? fmtBytes(f.resp_size) : '--' }}</span>
                <span class="mono muted ta-r">{{ f.duration_ms ? `${f.duration_ms}ms` : '--' }}</span>
              </div>
            </div>
          </div>
        </section>

        <!-- BOTTOM-RIGHT: Request / Response Inspector -->
        <section class="insp-pane">
          <div v-if="!selectedFlow" class="insp-empty">
            点击上方任意请求查看请求头、Query 参数、格式化 JSON 响应，或一键复制 cURL / 重放 / Mock / 设断点
          </div>

          <template v-else>
            <div class="insp-head">
              <div class="insp-url-line">
                <span class="mono method-badge" :class="methodClass(selectedFlow.method)">{{ selectedFlow.method }}</span>
                <span class="mono st-badge" :class="statusClass(selectedFlow)">{{ selectedFlow.error ? 'ERR' : (selectedFlow.status_code || '--') }}</span>
                <span class="mono insp-url" :title="selectedFlow.url">{{ selectedFlow.url }}</span>
              </div>
              <div class="insp-ops">
                <template v-if="!selectedFlow.decrypted && selectedFlow.host">
                  <NButton size="tiny" type="primary" @click="toggleDomainDecrypt(selectedFlow.host, false)">
                    <template #icon><Unlock :size="12" /></template>
                    解密 {{ selectedFlow.host }}
                  </NButton>
                </template>
                <template v-else>
                  <NButton size="tiny" secondary @click="copyAsCurl">
                    <template #icon><Copy :size="12" /></template>
                    cURL
                  </NButton>
                  <NButton size="tiny" secondary :loading="replaying" @click="replaySelectedFlow">
                    <template #icon><Repeat2 :size="12" /></template>
                    重放
                  </NButton>
                  <NButton size="tiny" secondary @click="openMockFromFlow(selectedFlow)">
                    <template #icon><Wrench :size="12" /></template>
                    Mock
                  </NButton>
                  <NButton size="tiny" secondary @click="createBreakpointFromFlow(selectedFlow)">
                    <template #icon><Pause :size="12" /></template>
                    断点
                  </NButton>
                </template>
              </div>
            </div>

            <div v-if="selectedFlow.error" class="err-banner">
              <span>{{ selectedFlow.error }}</span>
              <NButton v-if="inDesktop && !caTrusted" size="tiny" type="warning" :loading="trustingCA" @click="onTrustRootCA">
                一键信任本机根证书
              </NButton>
            </div>

            <div v-if="!selectedFlow.decrypted && selectedFlow.method === 'CONNECT'" class="pass-card">
              <div class="pass-title">
                <Lock :size="15" />
                <span>该域名当前为 HTTPS 安全透传（未解密，不修改任何证书）</span>
              </div>
              <div class="muted">
                点击下方按钮开启解密时会自动断开该域名的旧透传连接，下一次操作即可直接看到明文与左侧 Path 路径树：
              </div>
              <div class="row-gap">
                <NButton size="small" type="primary" @click="toggleDomainDecrypt(selectedFlow.host, false)">
                  <template #icon><Unlock :size="13" /></template>
                  解密当前域名 ({{ selectedFlow.host }})
                </NButton>
                <NButton
                  v-if="rootDomainOf(selectedFlow.host) !== selectedFlow.host"
                  size="small"
                  secondary
                  @click="toggleDomainDecrypt('*.' + rootDomainOf(selectedFlow.host), false)"
                >
                  解密整个主域 (*.{{ rootDomainOf(selectedFlow.host) }})
                </NButton>
                <NButton v-if="inDesktop && !caTrusted" size="small" type="warning" secondary @click="caModalOpen = true">
                  尚未信任根证书 · 去安装
                </NButton>
              </div>
            </div>

            <template v-else>
              <div class="insp-tabs">
                <div class="mini-pills">
                  <button :class="{ active: inspectorTab === 'response' }" @click="inspectorTab = 'response'">
                    响应体 ({{ fmtBytes(selectedFlow.resp_size) }})
                  </button>
                  <button :class="{ active: inspectorTab === 'request' }" @click="inspectorTab = 'request'">
                    请求头 & 请求体
                  </button>
                  <button :class="{ active: inspectorTab === 'resp_headers' }" @click="inspectorTab = 'resp_headers'">
                    响应头 ({{ Object.keys(selectedFlow.resp_headers || {}).length }})
                  </button>
                  <button :class="{ active: inspectorTab === 'overview' }" @click="inspectorTab = 'overview'">
                    概览
                  </button>
                </div>
                <div v-if="inspectorTab === 'response' || inspectorTab === 'request'" class="row-gap">
                  <button class="text-btn" @click="prettyBody = !prettyBody">
                    <Sparkles :size="11" />
                    {{ prettyBody ? '已格式化 JSON' : '原始文本' }}
                  </button>
                  <button
                    v-if="inspectorTab === 'response' && selectedFlow.resp_body"
                    class="text-btn"
                    @click="copyText(formatBodyDisplay(selectedFlow.resp_body, selectedFlow.content_type), '响应体')"
                  >
                    <Copy :size="11" /> 复制
                  </button>
                </div>
              </div>

              <div class="insp-body">
                <template v-if="inspectorTab === 'response'">
                  <div v-if="!selectedFlow.resp_body" class="muted" style="padding: 12px 0">（无响应体内容）</div>
                  <pre v-else class="code-view mono">{{ formatBodyDisplay(selectedFlow.resp_body, selectedFlow.content_type) }}</pre>
                </template>

                <template v-else-if="inspectorTab === 'request'">
                  <div v-if="parsedQueryParams.length > 0" class="kv-sec">
                    <div class="sec-h">Query 参数 ({{ parsedQueryParams.length }})</div>
                    <div class="kv-table mono">
                      <div v-for="([k, v], i) in parsedQueryParams" :key="i" class="kv-r">
                        <span class="kv-k">{{ k }}</span>
                        <span class="kv-v">{{ v }}</span>
                      </div>
                    </div>
                  </div>
                  <div v-if="selectedFlow.req_body" class="kv-sec">
                    <div class="sec-h">请求体 ({{ fmtBytes(selectedFlow.req_size) }})</div>
                    <pre class="code-view mono">{{ formatBodyDisplay(selectedFlow.req_body) }}</pre>
                  </div>
                  <div class="kv-sec">
                    <div class="sec-h">请求头 ({{ Object.keys(selectedFlow.req_headers || {}).length }})</div>
                    <div class="kv-table mono">
                      <div v-for="(v, k) in (selectedFlow.req_headers || {})" :key="k" class="kv-r">
                        <span class="kv-k">{{ k }}</span>
                        <span class="kv-v">{{ v }}</span>
                      </div>
                    </div>
                  </div>
                </template>

                <template v-else-if="inspectorTab === 'resp_headers'">
                  <div class="kv-table mono">
                    <div v-for="(v, k) in (selectedFlow.resp_headers || {})" :key="k" class="kv-r">
                      <span class="kv-k">{{ k }}</span>
                      <span class="kv-v">{{ v }}</span>
                    </div>
                  </div>
                </template>

                <template v-else>
                  <div class="kv-table mono">
                    <div class="kv-r"><span class="kv-k">完整 URL</span><span class="kv-v">{{ selectedFlow.url }}</span></div>
                    <div class="kv-r"><span class="kv-k">请求方法 / 状态</span><span class="kv-v">{{ selectedFlow.method }} · HTTP {{ selectedFlow.status_code || '--' }}</span></div>
                    <div class="kv-r"><span class="kv-k">来源客户端</span><span class="kv-v">{{ selectedFlow.client_ip || '127.0.0.1' }}</span></div>
                    <div class="kv-r"><span class="kv-k">Content-Type</span><span class="kv-v">{{ selectedFlow.content_type || '--' }}</span></div>
                    <div class="kv-r"><span class="kv-k">耗时 / 体积</span><span class="kv-v">{{ selectedFlow.duration_ms }} ms · 请求 {{ fmtBytes(selectedFlow.req_size) }} / 响应 {{ fmtBytes(selectedFlow.resp_size) }}</span></div>
                    <div v-if="selectedFlow.rule_name" class="kv-r"><span class="kv-k">命中改包规则</span><span class="kv-v">{{ selectedFlow.rule_name }} ({{ selectedFlow.rule_action }})</span></div>
                  </div>
                </template>
              </div>
            </template>
          </template>
        </section>
      </div>
    </div>

    <!-- ============================================================ -->
    <!-- SUB-TAB 2: REWRITE / MOCK / BREAKPOINT RULES                 -->
    <!-- ============================================================ -->
    <div v-else-if="subTab === 'rules'" class="sub-card">
      <div class="card-head">
        <div>
          <div class="card-title">改包、Mock 与断点规则（共 {{ rules.length }} 条）</div>
          <div class="muted">也可以在「抓包」视图选中任意已解密请求，直接点「Mock」或「断点」一键生成</div>
        </div>
        <NButton size="small" type="primary" @click="openCreateRuleModal">
          <template #icon><Plus :size="14" /></template>
          新建规则
        </NButton>
      </div>

      <div v-if="rules.length === 0" class="empty-inline">
        暂无改包/Mock 规则，点击右上角「新建规则」，或在抓包列表里选中请求一键生成。
      </div>
      <div v-else class="rule-list">
        <div v-for="r in rules" :key="r.id" class="rule-row" :class="{ disabled: !r.enabled }">
          <NSwitch :value="r.enabled" size="small" @update:value="toggleRule(r)" />
          <NTag size="tiny" :type="r.action === 'breakpoint' ? 'warning' : r.action === 'map_local' ? 'success' : 'info'" :bordered="false">
            {{ r.action }}
          </NTag>
          <span class="rule-name">{{ r.name }}</span>
          <span class="mono muted rule-pat" :title="r.url_pattern">{{ r.url_pattern }}</span>
          <NButton size="tiny" quaternary title="编辑" @click="openEditRuleModal(r)">
            <template #icon><Pencil :size="13" /></template>
          </NButton>
          <NButton size="tiny" quaternary type="error" title="删除" @click="deleteRule(r.id)">
            <template #icon><Trash2 :size="13" /></template>
          </NButton>
        </div>
      </div>
    </div>

    <!-- ============================================================ -->
    <!-- SUB-TAB 3: LIVE BREAKPOINTS EDITOR                           -->
    <!-- ============================================================ -->
    <div v-else class="sub-card">
      <div class="card-head">
        <div class="card-title">实时断点拦截（{{ breakpoints.length }} 个等待处理）</div>
        <NButton size="tiny" quaternary @click="loadAll">
          <template #icon><RefreshCw :size="12" /></template>
          刷新
        </NButton>
      </div>

      <div v-if="breakpoints.length === 0" class="empty-inline">
        当前没有被暂停的断点请求。先在「抓包」视图对目标接口点「断点」，下次该接口发出请求时会在此暂停供你修改内容后放行。
      </div>

      <div v-else class="bp-layout">
        <div class="bp-list">
          <div
            v-for="bp in breakpoints"
            :key="bp.id"
            class="bp-item"
            :class="{ active: activeBp?.id === bp.id }"
            @click="activeBpId = bp.id"
          >
            <div class="row-gap">
              <NTag size="tiny" type="warning">{{ bp.phase === 'request' ? '请求阶段' : '响应阶段' }}</NTag>
              <span class="mono">{{ bp.method }}</span>
            </div>
            <div class="mono bp-url" :title="bp.url">{{ bp.url }}</div>
          </div>
        </div>

        <div v-if="activeBp" class="bp-editor">
          <div class="bp-ed-head">
            <span class="mono" style="font-weight:700;word-break:break-all">{{ activeBp.method }} {{ activeBp.url }}</span>
            <div class="row-gap">
              <NButton size="small" type="primary" :loading="resolvingBp" @click="resolveBp('resume')">修改并放行</NButton>
              <NButton size="small" secondary :loading="resolvingBp" @click="resolveBp('pass')">原样放行</NButton>
              <NButton size="small" type="error" secondary :loading="resolvingBp" @click="resolveBp('abort')">中止请求</NButton>
            </div>
          </div>
          <div v-if="activeBp.phase === 'response'" class="row-gap">
            <span class="muted">状态码：</span>
            <NInputNumber v-model:value="bpDraftStatus" size="small" :min="100" :max="599" style="width: 110px" />
          </div>
          <div class="f-col">
            <span class="muted">Headers (JSON)：</span>
            <NInput v-model:value="bpDraftHeaders" type="textarea" :rows="4" class="mono" />
          </div>
          <div class="f-col">
            <span class="muted">Body 内容：</span>
            <NInput v-model:value="bpDraftBody" type="textarea" :rows="8" class="mono" />
          </div>
        </div>
      </div>
    </div>

    <!-- MODAL: CA CERTIFICATE & MOBILE GUIDE -->
    <NModal v-model:show="caModalOpen" preset="card" title="HTTPS 根证书与手机抓包引导" style="width: 540px; max-width: 92vw">
      <div class="modal-stack">
        <div class="ca-card">
          <div class="row-gap" style="justify-content: space-between">
            <div class="row-gap">
              <ShieldCheck v-if="caTrusted" :size="18" style="color: #16a34a" />
              <ShieldAlert v-else :size="18" style="color: #d97706" />
              <b>1. 本机 macOS 根证书信任</b>
            </div>
            <NTag size="tiny" :type="caTrusted ? 'success' : 'warning'" :bordered="false">
              {{ caTrusted ? '已信任，可直接解密 HTTPS' : '未信任（浏览器会拦截解密流量）' }}
            </NTag>
          </div>
          <div class="muted">
            证书仅在本机首次运行时随机生成并保存在 <span class="mono">~/.config/ferry/ca/</span>，每台电脑独立私钥，绝不上传。
          </div>
          <div class="row-gap">
            <NButton v-if="inDesktop && !caTrusted" size="small" type="primary" :loading="trustingCA" @click="onTrustRootCA">
              一键安装并信任到 macOS 钥匙串
            </NButton>
            <NButton size="small" secondary @click="openExternalURL(apiURL('/ca.crt'))">下载证书文件 (.crt)</NButton>
          </div>
        </div>

        <div class="ca-card">
          <div class="row-gap">
            <Smartphone :size="17" />
            <b>2. iOS / Android 手机接入抓包</b>
          </div>
          <div class="muted">
            1) 打开顶栏「手机接入」开关；<br />
            2) 手机与本机连同一 Wi-Fi，在手机 Wi-Fi 代理填入：
            <b class="mono">{{ mitmStatus?.lan_ips?.[0] || '<本机局域网IP>' }}:{{ mitmStatus?.port || 18888 }}</b>；<br />
            3) 手机浏览器访问 <b class="mono">http://ferry.ca</b> 下载并信任证书（iOS 需在「关于本机 → 证书信任设置」开启完全信任）。
          </div>
          <div>
            <NButton size="small" secondary @click="openExternalURL(apiURL('/ca'))">
              <template #icon><ExternalLink :size="13" /></template>
              在浏览器打开完整图文引导页
            </NButton>
          </div>
        </div>
      </div>
    </NModal>

    <!-- MODAL: Manual Add Allowlist Wildcard -->
    <NModal v-model:show="addHostModalOpen" preset="card" title="手动添加 HTTPS 解密域名" style="width: 440px; max-width: 92vw">
      <div class="modal-stack">
        <div class="muted">支持精确域名或通配符（平时更推荐直接在左侧域名列表点击 🔒 图标，无需手敲）：</div>
        <NInput v-model:value="manualHostPattern" placeholder="例如 *.api.example.com 或 api.tripo3d.ai" @keyup.enter="addManualAllowHost" />
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="addHostModalOpen = false">取消</NButton>
          <NButton size="small" type="primary" @click="addManualAllowHost">添加并生效</NButton>
        </div>
      </div>
    </NModal>

    <!-- MODAL: Create / Edit Mock / Rewrite / Breakpoint Rule -->
    <NModal v-model:show="ruleModalOpen" preset="card" :title="ruleForm.id ? '编辑改包/断点规则' : '新建改包/断点规则'" style="width: 560px; max-width: 92vw">
      <div class="modal-stack">
        <div class="seg-group">
          <button class="seg-btn" :class="{ active: ruleForm.action === 'map_local' }" @click="ruleForm.action = 'map_local'">Map Local (Mock)</button>
          <button class="seg-btn" :class="{ active: ruleForm.action === 'rewrite' }" @click="ruleForm.action = 'rewrite'">Rewrite (替换)</button>
          <button class="seg-btn" :class="{ active: ruleForm.action === 'breakpoint' }" @click="ruleForm.action = 'breakpoint'">Breakpoint (断点)</button>
          <button class="seg-btn" :class="{ active: ruleForm.action === 'delay' }" @click="ruleForm.action = 'delay'">弱网延迟</button>
        </div>

        <div class="f-col">
          <span class="muted">规则名称</span>
          <NInput v-model:value="ruleForm.name" size="small" placeholder="例如：Mock 支付回调成功" />
        </div>
        <div class="f-col">
          <span class="muted">URL 匹配模式（支持 * 通配符或关键字）</span>
          <NInput v-model:value="ruleForm.url_pattern" size="small" placeholder="例如 */api/v1/order*" />
        </div>

        <template v-if="ruleForm.action === 'map_local'">
          <div class="row-gap">
            <span class="muted">HTTP 状态码：</span>
            <NInputNumber v-model:value="ruleForm.mock_status" size="small" :min="100" :max="599" style="width: 110px" />
          </div>
          <div class="f-col">
            <span class="muted">返回响应体 (JSON / 文本)</span>
            <NInput v-model:value="ruleForm.mock_body" type="textarea" :rows="6" class="mono" />
          </div>
        </template>

        <template v-else-if="ruleForm.action === 'rewrite'">
          <div class="f-col">
            <span class="muted">查找文本</span>
            <NInput v-model:value="ruleForm.replace_find" size="small" placeholder="响应体中需要替换的原文" />
          </div>
          <div class="f-col">
            <span class="muted">替换为</span>
            <NInput v-model:value="ruleForm.replace_with" size="small" placeholder="替换后的新内容" />
          </div>
        </template>

        <template v-else-if="ruleForm.action === 'delay'">
          <div class="row-gap">
            <span class="muted">额外延迟（毫秒）：</span>
            <NInputNumber v-model:value="ruleForm.delay_ms" size="small" :min="50" :max="30000" :step="100" style="width: 140px" />
          </div>
        </template>

        <div style="display:flex;justify-content:flex-end;gap:8px;padding-top:4px">
          <NButton size="small" quaternary @click="ruleModalOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="savingRule" @click="saveRuleModal">保存规则</NButton>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.cap-shell {
  display: flex;
  flex-direction: column;
  gap: 10px;
  height: calc(100vh - 108px);
  min-height: 520px;
}

.cap-topbar {
  display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap;
  padding: 9px 12px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
  flex-shrink: 0;
}
.tb-left, .tb-right { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.row-gap { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.muted { font-size: 12px; color: var(--native-muted); line-height: 1.5; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.8px; }

.rec-btn {
  display: inline-flex; align-items: center; gap: 5px;
  padding: 4px 11px; border-radius: 7px; border: 1px solid var(--native-accent);
  background: var(--native-accent); color: #fff;
  font-size: 12px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.rec-btn.active {
  background: rgba(220, 38, 38, 0.12);
  border-color: rgba(220, 38, 38, 0.45);
  color: #dc2626;
}

.tb-switch {
  display: inline-flex; align-items: center; gap: 5px;
  padding: 3px 8px; border-radius: 7px; font-size: 12px; font-weight: 500;
  color: var(--native-muted); border: 1px solid transparent;
}
.tb-switch.active {
  color: var(--native-accent);
  background: var(--native-accent-soft);
  border-color: rgba(0, 122, 255, 0.24);
}

.seg-group { display: inline-flex; gap: 3px; padding: 2px; border-radius: 7px; background: var(--native-surface-subtle); border: 1px solid var(--native-border); }
.seg-btn {
  border: none; background: transparent; color: var(--native-muted);
  border-radius: 5px; padding: 3px 9px; font-size: 11.8px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.seg-btn.active { background: var(--native-accent); color: #fff; }
.seg-btn.alert:not(.active) { color: #d97706; }

/* 3-Pane Capture Workbench */
.workbench {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 274px minmax(0, 1fr);
  gap: 10px;
}

.domain-pane {
  display: flex; flex-direction: column; min-height: 0;
  border-radius: 10px; background: var(--native-surface); border: 1px solid var(--native-border);
  overflow: hidden;
}
.pane-head {
  display: flex; align-items: center; justify-content: space-between;
  padding: 8px 10px; border-bottom: 1px solid var(--native-border); flex-shrink: 0;
}
.pane-title { font-weight: 700; font-size: 12.5px; }
.domain-controls {
  padding: 8px; display: flex; flex-direction: column; gap: 6px;
  border-bottom: 1px solid var(--native-border); flex-shrink: 0;
}
.mini-pills { display: inline-flex; gap: 4px; flex-wrap: wrap; }
.mini-pills button {
  border: 1px solid var(--native-border); background: var(--native-surface-subtle);
  color: var(--native-muted); border-radius: 5px; padding: 2px 7px;
  font-size: 11px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.mini-pills button.active {
  background: var(--native-accent-soft); border-color: var(--native-accent); color: var(--native-accent);
}

.domain-list {
  flex: 1; min-height: 0; overflow-y: auto; padding: 6px;
  display: flex; flex-direction: column; gap: 2px;
}
.tree-section-head {
  display: flex; align-items: center; gap: 4px;
  padding: 5px 6px 3px; font-size: 10.5px; font-weight: 700;
  color: var(--native-muted); text-transform: uppercase; letter-spacing: 0.2px;
}
.tree-section-head.clickable { cursor: pointer; user-select: none; }
.tree-section-head.clickable:hover { color: var(--native-text); }

.dom-row {
  display: flex; align-items: center; gap: 4px; padding: 4px 6px; border-radius: 6px;
  cursor: pointer; user-select: none;
}
.dom-row:hover { background: var(--native-hover); }
.dom-row.active { background: var(--native-accent-soft); color: var(--native-accent); }
.all-row { font-weight: 600; font-size: 12.5px; margin-bottom: 3px; gap: 6px; padding: 5px 8px; }
.dom-ic { flex-shrink: 0; opacity: 0.8; }
.dom-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11.8px; }
.dom-cnt {
  font-size: 10.5px; color: var(--native-muted); font-family: ui-monospace, Menlo, monospace;
  padding: 0 5px; border-radius: 99px; background: var(--native-surface-subtle); flex-shrink: 0;
}

.exp-btn {
  width: 16px; height: 18px; border: none; background: transparent; color: var(--native-muted);
  display: inline-flex; align-items: center; justify-content: center;
  cursor: pointer; flex-shrink: 0; padding: 0;
}
.exp-btn:hover { color: var(--native-text); }
.exp-btn.invisible { visibility: hidden; pointer-events: none; }

.lock-btn {
  width: 20px; height: 20px; border-radius: 5px; border: 1px solid var(--native-border);
  background: var(--native-surface-subtle); color: var(--native-muted);
  display: inline-flex; align-items: center; justify-content: center;
  cursor: pointer; flex-shrink: 0; padding: 0;
}
.lock-btn:hover { border-color: var(--native-accent); color: var(--native-accent); }
.lock-btn.unlocked {
  background: rgba(22, 163, 74, 0.12); border-color: rgba(22, 163, 74, 0.45); color: #16a34a;
}

.pin-btn {
  width: 18px; height: 18px; border: none; background: transparent; color: var(--native-muted);
  display: inline-flex; align-items: center; justify-content: center;
  cursor: pointer; flex-shrink: 0; padding: 0; opacity: 0.25; transition: opacity 0.12s, color 0.12s;
}
.dom-row:hover .pin-btn { opacity: 0.85; }
.pin-btn:hover { opacity: 1; color: var(--native-accent); }
.pin-btn.pinned { opacity: 1; color: #d97706; }

/* Nested Path Tree Rows */
.path-tree-wrap { display: flex; flex-direction: column; gap: 1px; margin-bottom: 3px; }
.path-row {
  display: flex; align-items: center; gap: 4px; padding: 3px 6px 3px 18px; border-radius: 5px;
  cursor: pointer; user-select: none; font-size: 11.5px;
}
.path-row:hover { background: var(--native-hover); }
.path-row.active { background: var(--native-accent-soft); color: var(--native-accent); font-weight: 600; }
.path-ic { flex-shrink: 0; opacity: 0.8; }
.path-ic.folder { color: #d97706; }
.path-ic.leaf { color: var(--native-muted); }
.path-seg { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.dom-empty { padding: 20px 10px; text-align: center; font-size: 11.5px; color: var(--native-muted); line-height: 1.5; }
.dom-foot {
  padding: 6px 9px; font-size: 11px; color: var(--native-muted);
  border-top: 1px solid var(--native-border); background: var(--native-surface-subtle); flex-shrink: 0;
}

/* Right vertical split */
.right-split {
  display: grid;
  grid-template-rows: 48% minmax(0, 1fr);
  gap: 10px;
  min-height: 0;
}

.seq-pane, .insp-pane {
  display: flex; flex-direction: column; min-height: 0;
  border-radius: 10px; background: var(--native-surface); border: 1px solid var(--native-border);
  overflow: hidden;
}
.seq-toolbar {
  display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap;
  padding: 7px 10px; border-bottom: 1px solid var(--native-border); flex-shrink: 0;
}

.empty-guide {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center;
  gap: 10px; padding: 24px 32px; text-align: center;
}
.eg-title { font-weight: 700; font-size: 13.5px; color: var(--native-text); }
.eg-sub { font-size: 12px; color: var(--native-muted); max-width: 480px; line-height: 1.55; }

.seq-table { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.seq-thead, .seq-row {
  display: grid;
  grid-template-columns: 20px 58px 42px minmax(0, 1fr) 68px 62px 54px;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
}
.seq-thead {
  font-size: 11px; font-weight: 700; color: var(--native-muted);
  background: var(--native-surface-subtle); border-bottom: 1px solid var(--native-border);
  flex-shrink: 0;
}
.seq-tbody { flex: 1; min-height: 0; overflow-y: auto; }
.seq-row {
  border-bottom: 1px solid rgba(128, 128, 128, 0.08);
  cursor: pointer; font-size: 12px;
}
.seq-row:hover { background: var(--native-hover); }
.seq-row.active { background: var(--native-accent-soft); }
.seq-row.passthrough { opacity: 0.78; }
.col-lock { display: inline-flex; align-items: center; justify-content: center; }
.method-badge { font-weight: 700; font-size: 11px; }
.m-get { color: #2563eb; }
.m-post { color: #16a34a; }
.m-put { color: #d97706; }
.m-del { color: #dc2626; }
.m-conn { color: var(--native-muted); }
.m-other { color: #7c3aed; }

.st-badge { font-weight: 700; font-size: 11.5px; }
.s-ok { color: #16a34a; }
.s-3xx { color: #2563eb; }
.s-warn { color: #d97706; }
.s-err { color: #dc2626; }
.s-muted { color: var(--native-muted); }

.path-cell { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.host-dim { color: var(--native-muted); margin-right: 2px; }
.type-cell { font-size: 11px; color: var(--native-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ta-r { text-align: right; }

/* Inspector Pane */
.insp-empty {
  flex: 1; display: flex; align-items: center; justify-content: center;
  color: var(--native-muted); font-size: 12px; padding: 20px; text-align: center;
}
.insp-head {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding: 7px 10px; border-bottom: 1px solid var(--native-border);
  background: var(--native-surface-subtle); flex-shrink: 0;
}
.insp-url-line { display: flex; align-items: center; gap: 7px; min-width: 0; flex: 1; }
.insp-url { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
.insp-ops { display: flex; align-items: center; gap: 5px; flex-shrink: 0; }

.err-banner {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding: 6px 10px; font-size: 12px; color: #b91c1c;
  background: rgba(220, 38, 38, 0.08); border-bottom: 1px solid rgba(220, 38, 38, 0.2);
}

.pass-card {
  padding: 18px 20px; display: flex; flex-direction: column; gap: 10px;
}
.pass-title { display: flex; align-items: center; gap: 7px; font-weight: 700; font-size: 13px; }

.insp-tabs {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding: 6px 10px; border-bottom: 1px solid var(--native-border); flex-shrink: 0;
}
.text-btn {
  display: inline-flex; align-items: center; gap: 4px; border: none; background: transparent;
  color: var(--native-accent); font-size: 11.5px; font-weight: 600; cursor: pointer; font-family: inherit;
}

.insp-body { flex: 1; min-height: 0; overflow-y: auto; padding: 8px 10px; }
.code-view {
  margin: 0; padding: 10px; border-radius: 7px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  white-space: pre-wrap; word-break: break-all; line-height: 1.5;
}
.kv-sec { margin-bottom: 10px; }
.sec-h { font-size: 11.5px; font-weight: 700; color: var(--native-muted); margin-bottom: 5px; }
.kv-table {
  border: 1px solid var(--native-border); border-radius: 7px; overflow: hidden;
}
.kv-r {
  display: grid; grid-template-columns: 180px minmax(0, 1fr); gap: 8px;
  padding: 5px 9px; border-bottom: 1px solid rgba(128,128,128,0.1);
}
.kv-r:last-child { border-bottom: none; }
.kv-k { font-weight: 600; color: var(--native-muted); word-break: break-all; }
.kv-v { word-break: break-all; }

/* Rules & Breakpoints Cards */
.sub-card {
  flex: 1; min-height: 0; overflow-y: auto;
  padding: 14px 16px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 12px;
}
.card-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.card-title { font-weight: 700; font-size: 13.5px; }
.empty-inline {
  padding: 28px 14px; text-align: center; font-size: 12px; color: var(--native-muted);
  border-radius: 8px; background: var(--native-surface-subtle); border: 1px dashed var(--native-border);
}
.rule-list { display: flex; flex-direction: column; gap: 6px; }
.rule-row {
  display: flex; align-items: center; gap: 8px; padding: 8px 10px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.rule-row.disabled { opacity: 0.55; }
.rule-name { font-weight: 600; font-size: 12.5px; min-width: 120px; }
.rule-pat { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.bp-layout { display: grid; grid-template-columns: 260px minmax(0, 1fr); gap: 12px; flex: 1; min-height: 0; }
.bp-list { display: flex; flex-direction: column; gap: 6px; overflow-y: auto; }
.bp-item {
  padding: 8px 10px; border-radius: 8px; cursor: pointer;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 4px;
}
.bp-item.active { border-color: var(--native-accent); background: var(--native-accent-soft); }
.bp-url { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11.5px; }
.bp-editor { display: flex; flex-direction: column; gap: 10px; overflow-y: auto; }
.bp-ed-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }

/* Popover & Modals */
.adv-pop { display: flex; flex-direction: column; gap: 10px; }
.adv-title { font-weight: 700; font-size: 12.5px; }
.adv-row { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.adv-lbl { font-size: 12px; font-weight: 600; }
.adv-sub { font-size: 11px; color: var(--native-muted); line-height: 1.4; }
.adv-foot { padding-top: 6px; border-top: 1px solid var(--native-border); font-size: 11px; color: var(--native-muted); }

.modal-stack { display: flex; flex-direction: column; gap: 12px; }
.f-col { display: flex; flex-direction: column; gap: 4px; }
.ca-card {
  padding: 12px 14px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 8px;
}
</style>
