<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from 'vue'
import {
  NButton,
  NInput,
  NModal,
  NSelect,
  NSwitch,
  NTag,
  type SelectGroupOption,
  type SelectOption,
  useMessage,
} from 'naive-ui'
import { GripVertical, Pencil, Plus, RefreshCw, Search, ShieldBan, Trash2, X } from 'lucide-vue-next'
import { api, fmtBytes, type RouteRule, type ServicePreset } from '../api/ferry'
import { patchSharedSettings, refreshSharedStatus, sharedStatus } from '../store/status'

const msg = useMessage()
const loading = ref(false)
const updatingGeo = ref(false)

const preset = ref<'gfw_direct' | 'cn_bypass' | 'profile' | ''>(sharedStatus.value?.settings?.routing_preset || '')
const adblock = ref(!!sharedStatus.value?.settings?.adblock_enabled)
const geoAuto = ref(true)
const proxyGroups = ref<string[]>([])
const geoFiles = ref<Array<{ name: string; exists: boolean; size: number }>>([])
const rules = ref<RouteRule[]>([])

// Built-in GeoSite database (community MetaCubeX / v2fly)
const geoSiteTotal = ref(0)
const geoSiteLoading = ref(false)
const geoSiteOptions = ref<SelectOption[]>([])
const serviceCatalog = ref<ServicePreset[]>([])
const serviceRoutes = ref<Record<string, string>>({})
const svcCat = ref<string>('all')

// Live route probe
const probeHost = ref('')
const probeRes = ref<any>(null)

// Drag-and-drop state for rules list
const dragRuleIdx = ref<number | null>(null)
const dragOverRuleIdx = ref<number | null>(null)

// Drag-and-drop state for multi-target chain pills inside modal
const dragChainIdx = ref<number | null>(null)
const dragOverChainIdx = ref<number | null>(null)

// Rule Create / Edit Modal (fixed height, zero layout jump)
const ruleModalOpen = ref(false)
const savingRule = ref(false)
const editingRuleId = ref('')
const formEnabled = ref(true)
const formType = ref<RouteRule['type']>('DOMAIN-SUFFIX')
const formValue = ref('')
const formGeoSite = ref<string | null>(null)
const formTargetMode = ref<'single' | 'multi'>('single')
const formSingleTarget = ref<string>('PROXY')
const formTargets = ref<string[]>(['PROXY'])
const formStrategy = ref<'fallback' | 'url-test' | 'select'>('fallback')
const formNote = ref('')

const PRESETS = [
  {
    id: 'gfw_direct' as const,
    title: '名单代理 · 默认直连',
    desc: '海外名单代理，其余直连',
  },
  {
    id: 'cn_bypass' as const,
    title: '大陆白名单 · 兜底代理',
    desc: '国内直连，其余全部代理',
  },
  {
    id: 'profile' as const,
    title: '沿用订阅自带规则',
    desc: '沿用主订阅原始规则',
  },
]

const SVC_CATS = [
  { id: 'all', label: '全部' },
  { id: 'ai', label: 'AI 服务' },
  { id: 'global', label: '常用海外' },
  { id: 'media', label: '流媒体/游戏' },
  { id: 'dev', label: '开发工具' },
  { id: 'cn', label: '国内/港澳台' },
]

const RULE_TYPE_ITEMS: Array<{ id: RouteRule['type']; label: string }> = [
  { id: 'DOMAIN-SUFFIX', label: '域名后缀' },
  { id: 'DOMAIN-KEYWORD', label: '域名关键字' },
  { id: 'DOMAIN', label: '精确域名' },
  { id: 'GEOSITE', label: 'GeoSite 分类' },
  { id: 'IP-CIDR', label: 'IP / 网段' },
  { id: 'GEOIP', label: '国家 / 地区 IP' },
]

const GEOIP_PRESETS: SelectOption[] = [
  { label: 'CN — 中国大陆', value: 'CN' },
  { label: 'HK — 中国香港', value: 'HK' },
  { label: 'TW — 中国台湾', value: 'TW' },
  { label: 'JP — 日本', value: 'JP' },
  { label: 'SG — 新加坡', value: 'SG' },
  { label: 'US — 美国', value: 'US' },
  { label: 'KR — 韩国', value: 'KR' },
  { label: 'GB — 英国', value: 'GB' },
  { label: 'DE — 德国', value: 'DE' },
  { label: 'TELEGRAM — Telegram 官方 IP', value: 'TELEGRAM' },
  { label: 'GOOGLE — Google 官方 IP', value: 'GOOGLE' },
  { label: 'CLOUDFLARE — Cloudflare IP', value: 'CLOUDFLARE' },
  { label: 'NETFLIX — Netflix IP', value: 'NETFLIX' },
  { label: 'LAN — 局域网私有 IP', value: 'LAN' },
]

const STRATEGY_LABELS: Record<string, string> = {
  fallback: '故障转移',
  'url-test': '自动选最快',
  select: '手动切换',
}

const groupTargets = computed(() => proxyGroups.value.filter(g => !['PROXY', 'AUTO'].includes(g)))

const groupedTargetOptions = computed<Array<SelectGroupOption>>(() => {
  const groups: SelectGroupOption[] = [
    {
      type: 'group',
      label: '基础动作',
      key: 'basic',
      children: [
        { label: 'PROXY（默认代理）', value: 'PROXY' },
        { label: 'DIRECT（直连）', value: 'DIRECT' },
        { label: 'REJECT（拦截）', value: 'REJECT' },
      ],
    },
  ]
  if (groupTargets.value.length > 0) {
    groups.push({
      type: 'group',
      label: '策略组 / 地区组',
      key: 'groups',
      children: groupTargets.value.map(g => ({ label: g, value: g })),
    })
  }
  return groups
})

const serviceTargetOptions = computed<Array<SelectOption | SelectGroupOption>>(() => [
  { label: '跟随全局策略', value: '' },
  ...groupedTargetOptions.value,
])

const filteredServices = computed(() => {
  if (svcCat.value === 'all') return serviceCatalog.value
  return serviceCatalog.value.filter(s => s.category === svcCat.value)
})

const activeServiceCount = computed(() => Object.values(serviceRoutes.value).filter(Boolean).length)

const valuePlaceholder = computed(() => {
  switch (formType.value) {
    case 'IP-CIDR':
      return '例如 52.193.143.155（自动补 /32）或 192.168.1.0/24'
    case 'DOMAIN-KEYWORD':
      return editingRuleId.value
        ? '例如 antigravity'
        : '例如 antigravity（新建时支持换行批量添加）'
    default:
      return editingRuleId.value
        ? '例如 avday.app、tripo3d.ai'
        : '例如 avday.app（新建时支持换行批量添加，自动去 https://）'
  }
})

let geoSearchTimer: number | undefined
async function searchGeoSites(query: string) {
  if (geoSearchTimer) clearTimeout(geoSearchTimer)
  geoSearchTimer = window.setTimeout(async () => {
    geoSiteLoading.value = true
    try {
      const res = await api<{ total: number; items: string[] }>(
        `/api/routing/geosites?q=${encodeURIComponent(query || '')}`
      )
      geoSiteTotal.value = res.total || geoSiteTotal.value
      const list = (res.items || []).map(c => ({ label: c, value: c }))
      // Keep currently selected value in options so NSelect displays it cleanly
      if (formGeoSite.value && !list.some(x => x.value === formGeoSite.value)) {
        list.unshift({ label: formGeoSite.value, value: formGeoSite.value })
      }
      geoSiteOptions.value = list
    } catch {
    } finally {
      geoSiteLoading.value = false
    }
  }, 100)
}

async function loadRouting() {
  loading.value = true
  try {
    const d = await api<any>('/api/routing')
    preset.value = d.routing_preset || 'gfw_direct'
    adblock.value = !!d.adblock_enabled
    geoAuto.value = !!d.geo_auto_update
    proxyGroups.value = d.proxy_groups || []
    geoFiles.value = d.geo_files || []
    rules.value = d.rules || []
    serviceCatalog.value = d.service_catalog || []
    serviceRoutes.value = d.service_routes || {}
    geoSiteTotal.value = d.geosite_count || 0
  } catch (e: any) {
    msg.error('加载分流配置失败: ' + e.message)
  } finally {
    loading.value = false
  }
}

function ruleTargetList(r: RouteRule): string[] {
  if (r.targets && r.targets.length > 0) return r.targets
  return r.target ? [r.target] : []
}

function openCreateRule() {
  editingRuleId.value = ''
  formEnabled.value = true
  formType.value = 'DOMAIN-SUFFIX'
  formValue.value = ''
  formGeoSite.value = null
  formTargetMode.value = 'single'
  formSingleTarget.value = 'PROXY'
  formTargets.value = ['PROXY']
  formStrategy.value = 'fallback'
  formNote.value = ''
  ruleModalOpen.value = true
  searchGeoSites('')
}

function openEditRule(r: RouteRule) {
  editingRuleId.value = r.id
  formEnabled.value = r.enabled
  formType.value = r.type
  formValue.value = r.value
  formGeoSite.value = r.type === 'GEOSITE' || r.type === 'GEOIP' ? r.value : null
  const list = ruleTargetList(r)
  if (list.length >= 2) {
    formTargetMode.value = 'multi'
    formTargets.value = [...list]
    formSingleTarget.value = list[0]
    formStrategy.value = (r.strategy as any) || 'fallback'
  } else {
    formTargetMode.value = 'single'
    formSingleTarget.value = list[0] || 'PROXY'
    formTargets.value = [formSingleTarget.value]
    formStrategy.value = 'fallback'
  }
  formNote.value = r.note || ''
  ruleModalOpen.value = true
  if (r.type === 'GEOSITE') {
    searchGeoSites(r.value)
  }
}

function onSelectType(t: RouteRule['type']) {
  formType.value = t
  if (t === 'GEOSITE') {
    if (geoSiteOptions.value.length === 0) searchGeoSites('')
  }
}

function switchTargetMode(mode: 'single' | 'multi') {
  if (formTargetMode.value === mode) return
  formTargetMode.value = mode
  if (mode === 'multi') {
    if (formTargets.value.length === 0) {
      formTargets.value = [formSingleTarget.value || 'PROXY']
    } else if (!formTargets.value.includes(formSingleTarget.value)) {
      formTargets.value = [formSingleTarget.value, ...formTargets.value]
    }
  } else {
    formSingleTarget.value = formTargets.value[0] || 'PROXY'
  }
}

// Drag-and-drop for rules list
function onRuleDragStart(idx: number, ev: DragEvent) {
  dragRuleIdx.value = idx
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', String(idx))
  }
}

function onRuleDragOver(idx: number, ev: DragEvent) {
  if (dragRuleIdx.value === null) return
  ev.preventDefault()
  if (ev.dataTransfer) ev.dataTransfer.dropEffect = 'move'
  dragOverRuleIdx.value = idx
}

async function onRuleDrop(targetIdx: number, ev: DragEvent) {
  ev.preventDefault()
  const from = dragRuleIdx.value
  dragRuleIdx.value = null
  dragOverRuleIdx.value = null
  if (from === null || from === targetIdx) return

  const next = [...rules.value]
  const [moved] = next.splice(from, 1)
  next.splice(targetIdx, 0, moved)
  rules.value = next
  try {
    const res = await api<{ rules: RouteRule[] }>('/api/routing/rules/reorder', {
      method: 'POST',
      body: JSON.stringify({ ids: next.map(r => r.id) }),
    })
    rules.value = res.rules || next
    msg.success('规则优先级已更新')
  } catch (e: any) {
    msg.error(e.message)
    await loadRouting()
  }
}

function onRuleDragEnd() {
  dragRuleIdx.value = null
  dragOverRuleIdx.value = null
}

// Drag-and-drop for multi-target chain pills inside modal
function onChainDragStart(idx: number, ev: DragEvent) {
  dragChainIdx.value = idx
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', String(idx))
  }
}

function onChainDragOver(idx: number, ev: DragEvent) {
  if (dragChainIdx.value === null) return
  ev.preventDefault()
  dragOverChainIdx.value = idx
}

function onChainDrop(targetIdx: number, ev: DragEvent) {
  ev.preventDefault()
  const from = dragChainIdx.value
  dragChainIdx.value = null
  dragOverChainIdx.value = null
  if (from === null || from === targetIdx) return
  const arr = [...formTargets.value]
  const [moved] = arr.splice(from, 1)
  arr.splice(targetIdx, 0, moved)
  formTargets.value = arr
}

function onChainDragEnd() {
  dragChainIdx.value = null
  dragOverChainIdx.value = null
}

function removeTargetAt(idx: number) {
  formTargets.value.splice(idx, 1)
}

async function saveRuleModal() {
  let rawLines: string[] = []
  if (formType.value === 'GEOSITE' || formType.value === 'GEOIP') {
    const picked = (formGeoSite.value || '').trim()
    if (picked) rawLines = [picked]
  } else {
    rawLines = formValue.value
      .split(/[\n,]/)
      .map(s => s.trim())
      .filter(Boolean)
  }

  if (rawLines.length === 0) {
    return msg.warning(formType.value === 'GEOSITE' ? '请搜索并选择一个 GeoSite 分类' : '请填写匹配值')
  }

  let target = formSingleTarget.value
  let targets: string[] | undefined
  let strategy: string | undefined

  if (formTargetMode.value === 'multi') {
    if (formTargets.value.length === 0) {
      return msg.warning('请至少选择一个目标策略组')
    }
    target = formTargets.value[0]
    if (formTargets.value.length >= 2) {
      targets = [...formTargets.value]
      strategy = formStrategy.value
    }
  }

  savingRule.value = true
  try {
    if (editingRuleId.value) {
      const payload: any = {
        id: editingRuleId.value,
        enabled: formEnabled.value,
        type: formType.value,
        value: rawLines[0],
        target,
        note: formNote.value.trim(),
      }
      if (targets) {
        payload.targets = targets
        payload.strategy = strategy
      }
      const res = await api<{ rules: RouteRule[] }>(`/api/routing/rules/${encodeURIComponent(editingRuleId.value)}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
      rules.value = res.rules || []
      msg.success('规则已更新并热重载')
    } else if (rawLines.length === 1) {
      const payload: any = {
        enabled: true,
        type: formType.value,
        value: rawLines[0],
        target,
        note: formNote.value.trim(),
      }
      if (targets) {
        payload.targets = targets
        payload.strategy = strategy
      }
      const res = await api<{ rules: RouteRule[] }>('/api/routing/rules', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      rules.value = res.rules || []
      msg.success(targets ? '多组规则已添加并生成策略链' : '规则已添加并生效')
    } else {
      const batch = rawLines.map(val => {
        const item: any = {
          enabled: true,
          type: formType.value,
          value: val,
          target,
          note: formNote.value.trim(),
        }
        if (targets) {
          item.targets = targets
          item.strategy = strategy
        }
        return item
      })
      const res = await api<{ rules: RouteRule[] }>('/api/routing/rules/batch', {
        method: 'POST',
        body: JSON.stringify({ rules: batch }),
      })
      rules.value = res.rules || []
      msg.success(`已批量添加 ${batch.length} 条规则并生效`)
    }
    ruleModalOpen.value = false
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingRule.value = false
  }
}

async function toggleRule(r: RouteRule) {
  try {
    const res = await api<{ rules: RouteRule[] }>(`/api/routing/rules/${encodeURIComponent(r.id)}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled: !r.enabled }),
    })
    rules.value = res.rules || []
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function removeRule(id: string) {
  try {
    const res = await api<{ rules: RouteRule[] }>(`/api/routing/rules/${encodeURIComponent(id)}`, { method: 'DELETE' })
    rules.value = res.rules || []
    msg.success('已删除规则')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function setPreset(p: 'gfw_direct' | 'cn_bypass' | 'profile') {
  if (preset.value === p) return
  const prev = preset.value
  preset.value = p
  patchSharedSettings({ routing_preset: p })
  try {
    await api('/api/routing/config', { method: 'POST', body: JSON.stringify({ routing_preset: p }) })
    msg.success('分流策略已切换')
    refreshSharedStatus()
  } catch (e: any) {
    preset.value = prev
    msg.error(e.message)
  }
}

async function setServiceTarget(svcId: string, target: string) {
  try {
    const res = await api<{ service_routes: Record<string, string> }>('/api/routing/services', {
      method: 'POST',
      body: JSON.stringify({ service_routes: { [svcId]: target || '' } }),
    })
    serviceRoutes.value = res.service_routes || {}
    const svc = serviceCatalog.value.find(s => s.id === svcId)
    msg.success(`${svc?.name || svcId} → ${target || '跟随全局策略'}`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function onToggleAdblock(val: boolean) {
  adblock.value = val
  patchSharedSettings({ adblock_enabled: val })
  try {
    await api('/api/routing/config', { method: 'POST', body: JSON.stringify({ adblock_enabled: val }) })
    msg.success(val ? '已开启广告拦截' : '已关闭广告拦截')
    refreshSharedStatus()
  } catch (e: any) {
    adblock.value = !val
    patchSharedSettings({ adblock_enabled: !val })
    msg.error(e.message)
  }
}

async function onToggleGeoAuto(val: boolean) {
  try {
    await api('/api/routing/config', { method: 'POST', body: JSON.stringify({ geo_auto_update: val }) })
    geoAuto.value = val
    msg.success(val ? '已开启 Geo 规则库 24h 自动更新' : '已关闭 Geo 自动更新')
  } catch (e: any) {
    geoAuto.value = !val
    msg.error(e.message)
  }
}

async function updateGeoNow() {
  updatingGeo.value = true
  try {
    await api('/api/routing/geo/update', { method: 'POST' })
    msg.success('Geo 规则库已更新并重载')
    await loadRouting()
  } catch (e: any) {
    msg.error('更新失败: ' + e.message)
  } finally {
    updatingGeo.value = false
  }
}

async function runProbe() {
  const h = probeHost.value.trim()
  if (!h) return
  try {
    probeRes.value = await api(`/api/routing/match?host=${encodeURIComponent(h)}`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

watch(
  () => sharedStatus.value?.settings?.adblock_enabled,
  (val) => {
    if (typeof val === 'boolean') adblock.value = val
  },
)
watch(
  () => sharedStatus.value?.settings?.routing_preset,
  (val) => {
    if (val && !preset.value) preset.value = val
  },
)
onMounted(loadRouting)
onActivated(() => { loadRouting() })
</script>

<template>
  <div class="page-stack">
    <!-- 1. Global Routing Strategy Cards -->
    <div class="card">
      <div class="card-head">
        <div class="card-title">分流模式</div>
        <div class="row-gap">

          <div class="flat-switch">
            <span>Geo 自动更新</span>
            <NSwitch :value="geoAuto" size="small" @update:value="onToggleGeoAuto" />
          </div>
          <NButton size="tiny" secondary :loading="updatingGeo" @click="updateGeoNow">
            <template #icon><RefreshCw :size="12" /></template>
            立即更新 Geo
          </NButton>
        </div>
      </div>

      <div class="preset-grid">
        <button
          v-for="p in PRESETS"
          :key="p.id"
          class="preset-card"
          :class="{ active: preset === p.id }"
          @click="setPreset(p.id)"
        >
          <div class="preset-title">{{ p.title }}</div>
          <div class="preset-desc">{{ p.desc }}</div>
        </button>
      </div>

      <div class="geo-bar" v-if="geoFiles.length">
        <span class="muted">Geo 库 ({{ geoSiteTotal }} 分类)：</span>
        <NTag v-for="g in geoFiles" :key="g.name" size="tiny" :type="g.exists ? 'success' : 'warning'" :bordered="false">
          {{ g.name }} {{ g.exists ? fmtBytes(g.size) : '未下载' }}
        </NTag>
      </div>
    </div>

    <!-- 2. Built-in Service Presets (Compact cards with native searchable NSelect) -->
    <div class="card">
      <div class="card-head">
        <div>
          <div class="card-title">常用服务分流（已指定 {{ activeServiceCount }}）</div>
          
        </div>
        <div class="seg-group">
          <button v-for="c in SVC_CATS" :key="c.id" class="seg-btn" :class="{ active: svcCat === c.id }" @click="svcCat = c.id">{{ c.label }}</button>
        </div>
      </div>

      <div class="svc-grid">
        <div v-for="svc in filteredServices" :key="svc.id" class="svc-card" :class="{ assigned: !!serviceRoutes[svc.id] }">
          <div class="svc-info">
            <div class="svc-name">{{ svc.name }}</div>
            <div class="svc-desc" :title="svc.desc">{{ svc.desc }}</div>
          </div>
          <NSelect
            size="tiny"
            filterable
            :value="serviceRoutes[svc.id] || ''"
            :options="serviceTargetOptions"
            style="width: 136px; flex-shrink: 0"
            @update:value="v => setServiceTarget(svc.id, v)"
          />
        </div>
      </div>
    </div>

    <!-- 3. Live Route Probe -->
    <div class="card">
      <div class="card-head">
        <div class="card-title">路由诊断</div>
      </div>
      <div class="row-gap">
        <NInput v-model:value="probeHost" size="small" placeholder="输入域名或 IP，如 gemini.google.com" style="max-width: 460px" @keyup.enter="runProbe" />
        <NButton size="small" type="primary" @click="runProbe">
          <template #icon><Search :size="13" /></template>
          检测走向
        </NButton>
        <div v-if="probeRes" class="probe-result">
          <NTag :type="probeRes.effective_action === 'proxy' ? 'info' : probeRes.effective_action === 'reject' ? 'error' : 'success'" size="small">
            {{ probeRes.effective_action === 'proxy' ? '走代理' : probeRes.effective_action === 'reject' ? '已拦截' : '直连' }}
          </NTag>
          <span class="mono">{{ probeRes.effective_target }} → {{ probeRes.effective_node }}</span>
          <span class="muted">({{ probeRes.effective_rule }})</span>
        </div>
      </div>
    </div>

    <!-- 4. Custom Rules List (Strict single-line grid + Drag-and-Drop priority reorder) -->
    <div class="card">
      <div class="card-head">
        <div>
          <div class="card-title">自定义规则 ({{ rules.length }})</div>
          
        </div>
        <NButton size="small" type="primary" @click="openCreateRule">
          <template #icon><Plus :size="14" /></template>
          新建规则
        </NButton>
      </div>

      <div class="rule-table">
        <div
          v-for="(r, idx) in rules"
          :key="r.id"
          class="rule-row"
          :class="{
            disabled: !r.enabled,
            dragging: dragRuleIdx === idx,
            'drag-over': dragOverRuleIdx === idx && dragRuleIdx !== idx,
          }"
          draggable="true"
          @dragstart="onRuleDragStart(idx, $event)"
          @dragover="onRuleDragOver(idx, $event)"
          @drop="onRuleDrop(idx, $event)"
          @dragend="onRuleDragEnd"
          @click="openEditRule(r)"
        >
          <span class="drag-handle" title="按住上下拖拽调整优先级" @click.stop>
            <GripVertical :size="14" />
          </span>

          <div class="col-switch" @click.stop>
            <NSwitch :value="r.enabled" size="small" @update:value="toggleRule(r)" />
          </div>

          <div class="col-type">
            <NTag size="tiny" :bordered="false">{{ r.type }}</NTag>
          </div>

          <div class="col-val mono" :title="r.value">{{ r.value }}</div>

          <div class="col-targets" :title="ruleTargetList(r).join(' → ')">
            <template v-for="(t, tidx) in ruleTargetList(r)" :key="t">
              <span v-if="tidx > 0" class="muted">→</span>
              <NTag size="tiny" :type="t === 'DIRECT' ? 'success' : t === 'REJECT' ? 'error' : 'info'" :bordered="false">
                {{ ruleTargetList(r).length > 1 ? `${tidx + 1}. ` : '' }}{{ t }}
              </NTag>
            </template>
            <NTag v-if="ruleTargetList(r).length > 1" size="tiny" type="warning" :bordered="false">
              {{ STRATEGY_LABELS[r.strategy || 'fallback'] || '故障转移' }}
            </NTag>
          </div>

          <div class="col-note muted" :title="r.note || ''">{{ r.note || '' }}</div>

          <div class="col-ops" @click.stop>
            <NButton size="tiny" quaternary title="编辑规则" @click="openEditRule(r)">
              <template #icon><Pencil :size="13" /></template>
            </NButton>
            <NButton size="tiny" quaternary type="error" title="删除规则" @click="removeRule(r.id)">
              <template #icon><Trash2 :size="13" /></template>
            </NButton>
          </div>
        </div>
      </div>
    </div>

    <!-- Fixed-Size Create / Edit Rule Modal (Zero layout shift across tabs/modes!) -->
    <NModal
      v-model:show="ruleModalOpen"
      preset="card"
      :title="editingRuleId ? '编辑分流规则' : '新建分流规则'"
      style="width: 600px; max-width: 92vw"
      :segmented="{ content: true, footer: 'soft' }"
    >
      <div class="modal-fixed-body">
        <!-- 1. Match Type (compact single-row segmented tabs) -->
        <div class="m-field">
          <div class="m-label">匹配方式</div>
          <div class="type-tabs">
            <button
              v-for="t in RULE_TYPE_ITEMS"
              :key="t.id"
              class="type-tab"
              :class="{ active: formType === t.id }"
              @click="onSelectType(t.id)"
            >{{ t.label }}</button>
          </div>
        </div>

        <!-- 2. Match Value (fixed height slot: NSelect searchable combobox for GEOSITE/GEOIP, fixed-row input for domain/IP) -->
        <div class="m-field">
          <div class="m-head-row">
            <span class="m-label">匹配值</span>
            <span class="muted">
              {{
                formType === 'GEOSITE'
                  ? `支持搜索全部 ${geoSiteTotal} 个官方 GeoSite 分类`
                  : formType === 'GEOIP'
                    ? '选择或输入国家/组织代码'
                    : editingRuleId
                      ? '单条规则值'
                      : '支持换行一次批量添加多条'
              }}
            </span>
          </div>

          <div class="value-slot">
            <NSelect
              v-if="formType === 'GEOSITE'"
              v-model:value="formGeoSite"
              filterable
              remote
              clearable
              :loading="geoSiteLoading"
              :options="geoSiteOptions"
              placeholder="输入关键字实时搜索 GeoSite 分类，如 google、openai、apple、game..."
              @search="searchGeoSites"
            />
            <NSelect
              v-else-if="formType === 'GEOIP'"
              v-model:value="formGeoSite"
              filterable
              tag
              clearable
              :options="GEOIP_PRESETS"
              placeholder="选择或输入国家/地区代码，如 CN、JP、HK、TELEGRAM"
            />
            <NInput
              v-else-if="editingRuleId"
              v-model:value="formValue"
              :placeholder="valuePlaceholder"
            />
            <NInput
              v-else
              v-model:value="formValue"
              type="textarea"
              :autosize="{ minRows: 2, maxRows: 2 }"
              :placeholder="valuePlaceholder"
            />
          </div>
        </div>

        <!-- 3. Target Routing (fixed height slot: native searchable NSelect + draggable chain pills) -->
        <div class="m-field">
          <div class="m-head-row">
            <span class="m-label">出口策略</span>
            <div class="seg-group">
              <button class="seg-btn" :class="{ active: formTargetMode === 'single' }" @click="switchTargetMode('single')">单一出口</button>
              <button class="seg-btn" :class="{ active: formTargetMode === 'multi' }" @click="switchTargetMode('multi')">多组备选链</button>
            </div>
          </div>

          <div class="target-slot">
            <template v-if="formTargetMode === 'single'">
              <NSelect
                v-model:value="formSingleTarget"
                filterable
                :options="groupedTargetOptions"
                placeholder="搜索并选择出口策略组..."
              />
              <div class="muted" style="margin-top: 8px">
                命中该规则的流量将直接发往所选出口。如需主线路断开后自动切换备用组，可切到右侧「多组备选链」。
              </div>
            </template>

            <template v-else>
              <NSelect
                v-model:value="formTargets"
                multiple
                filterable
                clearable
                :max-tag-count="4"
                :options="groupedTargetOptions"
                placeholder="搜索并添加多个策略组（按顺序优先）..."
              />
              <div class="chain-panel">
                <div class="chain-top-row">
                  <span class="muted">优先级链路（左右拖拽调序）：</span>
                  <div class="seg-group">
                    <button class="seg-btn" :class="{ active: formStrategy === 'fallback' }" @click="formStrategy = 'fallback'">故障转移</button>
                    <button class="seg-btn" :class="{ active: formStrategy === 'url-test' }" @click="formStrategy = 'url-test'">选最快</button>
                    <button class="seg-btn" :class="{ active: formStrategy === 'select' }" @click="formStrategy = 'select'">手动切换</button>
                  </div>
                </div>
                <div v-if="formTargets.length === 0" class="muted" style="padding: 4px 0">请在上方搜索框添加至少 2 个策略组</div>
                <div v-else class="chain-pills">
                  <template v-for="(t, idx) in formTargets" :key="t">
                    <span v-if="idx > 0" class="muted">→</span>
                    <div
                      class="chain-pill"
                      :class="{ 'pill-over': dragOverChainIdx === idx && dragChainIdx !== idx }"
                      draggable="true"
                      @dragstart="onChainDragStart(idx, $event)"
                      @dragover="onChainDragOver(idx, $event)"
                      @drop="onChainDrop(idx, $event)"
                      @dragend="onChainDragEnd"
                    >
                      <GripVertical :size="11" style="opacity:0.65;cursor:grab" />
                      <span class="ord-badge">{{ idx + 1 }}</span>
                      <span>{{ t }}</span>
                      <button class="pill-x" @click.stop="removeTargetAt(idx)"><X :size="11" /></button>
                    </div>
                  </template>
                </div>
              </div>
            </template>
          </div>
        </div>

        <!-- 4. Note -->
        <div class="m-field">
          <div class="m-label">备注（可选）</div>
          <NInput v-model:value="formNote" placeholder="例如：反重力核心后端，优先 VPS，其次日本" />
        </div>
      </div>

      <template #footer>
        <div class="modal-foot">
          <div class="flat-switch" v-if="editingRuleId">
            <span>启用该规则</span>
            <NSwitch v-model:value="formEnabled" size="small" />
          </div>
          <div v-else></div>
          <div class="row-gap">
            <NButton size="small" quaternary @click="ruleModalOpen = false">取消</NButton>
            <NButton size="small" type="primary" :loading="savingRule" @click="saveRuleModal">
              {{ editingRuleId ? '保存修改' : '添加并生效' }}
            </NButton>
          </div>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.page-stack { display: block; }
.page-stack > * + * { margin-top: 12px; }
.card {
  padding: 14px 16px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 12px;
}
.card-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.card-title { font-weight: 700; font-size: 13.5px; }
.row-gap { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.flat-switch { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--native-text); }
.muted { color: var(--native-muted); font-size: 12px; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }

.preset-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; }
.preset-card {
  text-align: left; padding: 11px 13px; border-radius: 9px;
  border: 1px solid var(--native-border); background: var(--native-surface-subtle);
  color: var(--native-text); cursor: pointer; font-family: inherit;
  display: flex; flex-direction: column; gap: 4px;
}
.preset-card:hover { border-color: var(--native-accent); }
.preset-card.active {
  border-color: var(--native-accent);
  background: var(--native-accent-soft);
  box-shadow: inset 0 0 0 1px var(--native-accent);
}
.preset-title { font-weight: 700; font-size: 13px; }
.preset-desc { font-size: 11.5px; color: var(--native-muted); line-height: 1.45; }

/* Service preset compact cards with inline NSelect */
.svc-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(290px, 1fr)); gap: 8px; }
.svc-card {
  padding: 8px 11px; border-radius: 8px;
  border: 1px solid var(--native-border); background: var(--native-surface-subtle);
  display: flex; align-items: center; justify-content: space-between; gap: 10px;
}
.svc-card.assigned { border-color: rgba(0, 122, 255, 0.45); background: var(--native-accent-soft); }
.svc-info { min-width: 0; flex: 1; }
.svc-name { font-weight: 700; font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.svc-desc { font-size: 11px; color: var(--native-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; margin-top: 1px; }

.geo-bar { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.probe-result { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }

.seg-group { display: inline-flex; gap: 3px; flex-wrap: wrap; }
.seg-btn {
  border: 1px solid var(--native-border); background: var(--native-surface);
  color: var(--native-muted); border-radius: 6px; padding: 3px 9px;
  font-size: 11.5px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.seg-btn.active { background: var(--native-accent); border-color: var(--native-accent); color: #fff; }

/* Strict single-line aligned rule rows with drag-and-drop */
.rule-table { display: flex; flex-direction: column; gap: 6px; }
.rule-row {
  display: grid;
  grid-template-columns: 18px 38px 108px minmax(110px, 165px) auto minmax(60px, 1fr) 56px;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--native-surface-subtle);
  border: 1px solid var(--native-border);
  cursor: pointer;
  transition: border-color 0.12s, opacity 0.12s, box-shadow 0.12s;
}
.rule-row:hover { border-color: var(--native-accent); }
.rule-row.disabled { opacity: 0.52; }
.rule-row.dragging { opacity: 0.35; }
.rule-row.drag-over {
  border-color: var(--native-accent);
  box-shadow: 0 -2px 0 0 var(--native-accent);
}
.drag-handle {
  display: inline-flex; align-items: center; justify-content: center;
  color: var(--native-muted); cursor: grab; opacity: 0.6;
}
.drag-handle:hover { opacity: 1; color: var(--native-accent); }
.col-switch { display: flex; align-items: center; }
.col-type { display: flex; align-items: center; overflow: hidden; }
.col-val { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.col-targets {
  display: flex; align-items: center; gap: 4px; white-space: nowrap;
  overflow: hidden; max-width: 310px;
}
.col-note { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; }
.col-ops { display: flex; align-items: center; justify-content: flex-end; gap: 2px; }

/* Fixed-size Modal Body (prevents height jumping across types & modes) */
.modal-fixed-body {
  height: 365px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.m-field { display: flex; flex-direction: column; gap: 6px; }
.m-head-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.m-label { font-size: 12.5px; font-weight: 700; color: var(--native-text); }

.type-tabs {
  display: grid; grid-template-columns: repeat(6, 1fr); gap: 5px;
}
.type-tab {
  padding: 6px 4px; border-radius: 7px; font-size: 11.8px; font-weight: 600;
  border: 1px solid var(--native-border); background: var(--native-surface-subtle);
  color: var(--native-muted); cursor: pointer; font-family: inherit; text-align: center;
  white-space: nowrap;
}
.type-tab:hover { border-color: var(--native-accent); color: var(--native-text); }
.type-tab.active {
  background: var(--native-accent); border-color: var(--native-accent); color: #fff;
}

.value-slot { min-height: 54px; display: flex; flex-direction: column; justify-content: flex-start; }
.target-slot { min-height: 128px; display: flex; flex-direction: column; gap: 8px; }

.chain-panel {
  padding: 8px 10px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 7px;
  min-height: 76px;
}
.chain-top-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.chain-pills { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.chain-pill {
  display: inline-flex; align-items: center; gap: 4px;
  padding: 2px 8px 2px 6px; border-radius: 99px; font-size: 12px; font-weight: 600;
  background: var(--native-accent-soft); border: 1px solid var(--native-accent); color: var(--native-accent);
  cursor: grab; user-select: none;
}
.chain-pill.pill-over { box-shadow: -2px 0 0 0 var(--native-accent); }
.ord-badge {
  display: inline-flex; align-items: center; justify-content: center;
  width: 15px; height: 15px; border-radius: 50%;
  background: var(--native-accent); color: #fff; font-size: 10px; font-weight: 700;
}
.pill-x {
  border: none; background: transparent; color: inherit; cursor: pointer;
  padding: 0; display: inline-flex; align-items: center; opacity: 0.7;
}
.pill-x:hover { opacity: 1; color: #dc2626; }

.modal-foot { display: flex; align-items: center; justify-content: space-between; }
</style>
