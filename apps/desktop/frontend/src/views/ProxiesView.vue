<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from 'vue'
import { NButton, NEmpty, NInput, NModal, NSwitch, NTag, useMessage } from 'naive-ui'
import { ChevronDown, ChevronRight, Gauge, Pencil, Plus, RefreshCw, Search, Trash2 } from 'lucide-vue-next'
import { api, type CustomGroup, type NodeInfo, type ProfileMeta } from '../api/ferry'

interface ProxyNode {
  name: string
  type: string
  delay: number
  isBuiltin: boolean
  resolvedNow: string
}

interface ProxyGroup {
  name: string
  type: string
  now: string
  all: string[]
}

const msg = useMessage()
const loading = ref(false)
const testingAll = ref(false)
const testingGroup = ref<Record<string, boolean>>({})
const keyword = ref('')
const hideTimeout = ref(false)
const collapsed = ref<Record<string, boolean>>({})

const rawProxies = ref<Record<string, any>>({})
const orderedGroupNames = ref<string[]>([])
const defaultGroupName = ref('')

// Custom Groups management state
const autoRegionEnabled = ref(true)
const autoRegionSet = ref<Record<string, boolean>>({})
const customGroups = ref<CustomGroup[]>([])
const availableNodes = ref<NodeInfo[]>([])
const enabledProfiles = ref<ProfileMeta[]>([])
const modalOpen = ref(false)
const savingGroup = ref(false)
const nodePickSearch = ref('')

const form = ref<CustomGroup>({
  id: '',
  name: '',
  type: 'select',
  enabled: true,
  source_profile: '',
  filter: '',
  exclude: '',
  nodes: [],
  include_direct: true,
})

const customByName = computed(() => {
  const m: Record<string, CustomGroup> = {}
  for (const cg of customGroups.value) {
    m[cg.name] = cg
  }
  return m
})

const groups = computed<ProxyGroup[]>(() => {
  const map = rawProxies.value
  const list: ProxyGroup[] = []
  for (const [name, p] of Object.entries(map)) {
    if (!p || !Array.isArray(p.all)) continue
    if (name === 'GLOBAL' || p.hidden) continue
    if (['Selector', 'URLTest', 'Fallback', 'LoadBalance'].includes(p.type)) {
      list.push({ name, type: p.type, now: p.now || '', all: p.all })
    }
  }
  const rankMap = new Map<string, number>()
  orderedGroupNames.value.forEach((n, idx) => rankMap.set(n, idx))
  list.sort((a, b) => {
    if (a.name === defaultGroupName.value && b.name !== defaultGroupName.value) return -1
    if (b.name === defaultGroupName.value && a.name !== defaultGroupName.value) return 1
    const ra = rankMap.has(a.name) ? rankMap.get(a.name)! : 9999
    const rb = rankMap.has(b.name) ? rankMap.get(b.name)! : 9999
    if (ra !== rb) return ra - rb
    return a.name.localeCompare(b.name)
  })
  return list
})

// Live dynamic filter preview inside Custom Group modal
const previewMatchedNodes = computed(() => {
  const f = (form.value.filter || '').trim()
  const ex = (form.value.exclude || '').trim()
  const sp = (form.value.source_profile || '').trim()
  if (!f && (!sp || (form.value.nodes && form.value.nodes.length > 0))) {
    return []
  }
  let reF: RegExp | null = null
  let reEx: RegExp | null = null
  if (f) {
    try { reF = new RegExp(f, 'i') } catch { reF = null }
  }
  if (ex) {
    try { reEx = new RegExp(ex, 'i') } catch { reEx = null }
  }
  return availableNodes.value.filter(n => {
    if (sp && n.profile_id !== sp) return false
    if (f) {
      const hit = reF
        ? (reF.test(n.name) || reF.test(n.original_name))
        : (n.name.toLowerCase().includes(f.toLowerCase()) || n.original_name.toLowerCase().includes(f.toLowerCase()))
      if (!hit) return false
    }
    if (ex) {
      const hitEx = reEx
        ? (reEx.test(n.name) || reEx.test(n.original_name))
        : (n.name.toLowerCase().includes(ex.toLowerCase()) || n.original_name.toLowerCase().includes(ex.toLowerCase()))
      if (hitEx) return false
    }
    return true
  })
})

const selectableCandidates = computed(() => {
  const kw = nodePickSearch.value.trim().toLowerCase()
  const items: Array<{ name: string; sub: string; isGroup?: boolean }> = []
  for (const g of groups.value) {
    if (g.name === form.value.name) continue
    if (kw && !g.name.toLowerCase().includes(kw)) continue
    items.push({ name: g.name, sub: '策略组', isGroup: true })
  }
  for (const n of availableNodes.value) {
    if (form.value.source_profile && n.profile_id !== form.value.source_profile) continue
    if (kw && !n.name.toLowerCase().includes(kw) && !n.profile_name.toLowerCase().includes(kw)) continue
    items.push({ name: n.name, sub: n.type })
  }
  return items.slice(0, 80)
})

function isBuiltinNode(name: string): boolean {
  const u = name.toUpperCase()
  return u === 'DIRECT' || u === 'REJECT' || u === 'REJECT-DROP' || u === 'PASS'
}

function nodeDelay(name: string): number {
  if (isBuiltinNode(name)) return 0
  const p = rawProxies.value[name]
  if (!p) return 0
  const hist = p.history
  if (!Array.isArray(hist) || hist.length === 0) return 0
  const last = hist[hist.length - 1]
  return typeof last?.delay === 'number' ? last.delay : 0
}

function nodeType(name: string): string {
  return rawProxies.value[name]?.type || ''
}

function resolveLeafNode(name: string): string {
  if (!name) return ''
  let cur = name
  const seen = new Set<string>([cur])
  for (let i = 0; i < 6; i++) {
    const next = rawProxies.value[cur]?.now
    if (!next || typeof next !== 'string' || seen.has(next)) break
    seen.add(next)
    cur = next
  }
  return cur === name ? '' : cur
}

function filteredNodes(g: ProxyGroup): ProxyNode[] {
  const kw = keyword.value.trim().toLowerCase()
  const out: ProxyNode[] = []
  for (const n of g.all) {
    if (kw && !n.toLowerCase().includes(kw) && !g.name.toLowerCase().includes(kw)) continue
    const builtin = isBuiltinNode(n)
    const d = nodeDelay(n)
    if (!builtin && hideTimeout.value && d < 0) continue
    out.push({ name: n, type: nodeType(n), delay: d, isBuiltin: builtin, resolvedNow: resolveLeafNode(n) })
  }
  return out
}

function delayClass(node: ProxyNode): string {
  if (node.isBuiltin) return 'idle'
  if (node.delay < 0) return 'bad'
  if (node.delay === 0) return 'idle'
  if (node.delay <= 220) return 'good'
  if (node.delay <= 550) return 'warn'
  return 'bad'
}

function delayText(node: ProxyNode): string {
  if (node.isBuiltin) return node.name.toUpperCase() === 'DIRECT' ? '直连' : '内置'
  if (node.delay < 0) return '超时'
  if (node.delay === 0) return '--'
  return `${node.delay} ms`
}

async function loadProxies() {
  loading.value = true
  try {
    const [res, rt, grp] = await Promise.all([
      api<{ proxies: Record<string, any> }>('/mihomo/proxies'),
      api<any>('/api/routing').catch(() => null),
      api<any>('/api/groups').catch(() => null),
    ])
    rawProxies.value = res.proxies || {}
    if (rt) {
      orderedGroupNames.value = Array.isArray(rt.proxy_groups) ? rt.proxy_groups : []
      defaultGroupName.value = rt.default_proxy_group || ''
    }
    if (grp) {
      autoRegionEnabled.value = !!grp.auto_region_enabled
      const arMap: Record<string, boolean> = {}
      for (const n of (grp.auto_region_names || [])) arMap[n] = true
      autoRegionSet.value = arMap
      customGroups.value = grp.custom_groups || []
      availableNodes.value = grp.available_nodes || []
      const enSet = new Set<string>(grp.enabled_profile_ids || [])
      enabledProfiles.value = (grp.profiles || []).filter((p: ProfileMeta) => enSet.has(p.id))
    }
    if (Object.keys(collapsed.value).length === 0 && groups.value.length > 5) {
      let opened = 0
      for (const g of groups.value) {
        const shouldOpen = g.type === 'Selector' && opened < 3
        collapsed.value[g.name] = !shouldOpen
        if (shouldOpen) opened++
      }
    }
  } catch (e: any) {
    msg.error('加载节点失败: ' + e.message)
  } finally {
    loading.value = false
  }
}

async function selectNode(groupName: string, nodeName: string) {
  try {
    await api(`/mihomo/proxies/${encodeURIComponent(groupName)}`, {
      method: 'PUT',
      body: JSON.stringify({ name: nodeName }),
    })
    if (rawProxies.value[groupName]) {
      rawProxies.value[groupName].now = nodeName
    }
    msg.success(`${groupName} → ${nodeName}`)
  } catch (e: any) {
    msg.error('切换失败: ' + e.message)
  }
}

async function testGroupDelay(groupName: string, silent = false) {
  testingGroup.value[groupName] = true
  try {
    const testURL = encodeURIComponent('http:' + '//www.gstatic.com/generate_204')
    const delays = await api<Record<string, number>>(`/mihomo/group/${encodeURIComponent(groupName)}/delay?url=${testURL}&timeout=4000`)
    const g = rawProxies.value[groupName]
    const allNames: string[] = Array.isArray(g?.all) ? g.all : []
    for (const n of allNames) {
      if (isBuiltinNode(n)) continue
      const ms = delays && typeof delays[n] === 'number' && delays[n] > 0 ? delays[n] : -1
      if (rawProxies.value[n]) {
        rawProxies.value[n].history = [{ delay: ms }]
      }
    }
    if (!silent) {
      msg.success(`${groupName} 延迟已更新`)
    }
  } catch (e: any) {
    if (!silent) {
      msg.error(`${groupName} 测速失败: ` + e.message)
    }
  } finally {
    testingGroup.value[groupName] = false
  }
}

async function testAllGroups() {
  testingAll.value = true
  try {
    const expanded = groups.value.filter(g => !collapsed.value[g.name])
    const targets = expanded.length > 0 ? expanded : groups.value.slice(0, 2)
    await Promise.all(targets.map(g => testGroupDelay(g.name, true)))
    msg.success(`已刷新 ${targets.length} 个展开策略组延迟`)
  } finally {
    testingAll.value = false
  }
}

async function toggleAutoRegion(val: boolean) {
  try {
    await api('/api/settings', { method: 'POST', body: JSON.stringify({ auto_region_groups: val }) })
    autoRegionEnabled.value = val
    msg.success(val ? '已开启按地区自动分组' : '已关闭按地区自动分组')
    await loadProxies()
  } catch (e: any) {
    msg.error(e.message)
  }
}

function toggleGroup(name: string) {
  collapsed.value[name] = !collapsed.value[name]
}

function openCreateGroup() {
  nodePickSearch.value = ''
  form.value = {
    id: '',
    name: '',
    type: 'select',
    enabled: true,
    source_profile: '',
    filter: '',
    exclude: '',
    nodes: [],
    include_direct: true,
  }
  modalOpen.value = true
}

function openEditGroup(cg: CustomGroup) {
  nodePickSearch.value = ''
  form.value = {
    ...cg,
    nodes: [...(cg.nodes || [])],
  }
  modalOpen.value = true
}

function togglePickNode(name: string) {
  const list = form.value.nodes || []
  const idx = list.indexOf(name)
  if (idx >= 0) list.splice(idx, 1)
  else list.push(name)
  form.value.nodes = [...list]
}

async function saveCustomGroup() {
  if (!form.value.name.trim()) {
    return msg.warning('请填写分组名称')
  }
  savingGroup.value = true
  try {
    await api('/api/groups', {
      method: 'POST',
      body: JSON.stringify(form.value),
    })
    modalOpen.value = false
    msg.success(`已保存分组：${form.value.name}`)
    await loadProxies()
    collapsed.value[form.value.name] = false
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingGroup.value = false
  }
}

async function deleteCustomGroup(cg: CustomGroup) {
  try {
    await api(`/api/groups/${encodeURIComponent(cg.id)}`, { method: 'DELETE' })
    msg.success(`已删除自定义分组：${cg.name}`)
    await loadProxies()
  } catch (e: any) {
    msg.error(e.message)
  }
}

onMounted(loadProxies)
onActivated(loadProxies)
defineExpose({ reload: loadProxies })
</script>

<template>
  <div class="page-stack">
    <div class="toolbar-card">
      <div class="toolbar-left">
        <NInput v-model:value="keyword" size="small" clearable placeholder="搜索节点或策略组..." style="width: 220px">
          <template #prefix><Search :size="14" /></template>
        </NInput>
        <div class="flat-toggle">
          <span>隐藏超时</span>
          <NSwitch v-model:value="hideTimeout" size="small" />
        </div>
        <div class="flat-toggle" title="自动识别多地区订阅内的节点（香港/台湾/日本/新加坡/美国/韩国等）并生成原生地区分组">
          <span>自动地区分组</span>
          <NSwitch :value="autoRegionEnabled" size="small" @update:value="toggleAutoRegion" />
        </div>
      </div>
      <div class="toolbar-right">
        <NButton size="small" secondary @click="openCreateGroup">
          <template #icon><Plus :size="14" /></template>
          新建网络分组
        </NButton>
        <NButton size="small" type="primary" :loading="testingAll" @click="testAllGroups">
          <template #icon><Gauge :size="14" /></template>
          一键测速
        </NButton>
        <NButton size="small" quaternary @click="loadProxies" :loading="loading">
          <template #icon><RefreshCw :size="14" /></template>
          刷新
        </NButton>
      </div>
    </div>

    <div v-if="groups.length === 0 && !loading" class="empty-box">
      <NEmpty description="暂无策略组，请先在「订阅配置」导入或启用订阅" />
    </div>

    <div v-for="g in groups" :key="g.name" class="group-card">
      <div class="group-head" @click="toggleGroup(g.name)">
        <div class="group-title">
          <ChevronRight v-if="collapsed[g.name]" :size="15" class="muted" />
          <ChevronDown v-else :size="15" class="muted" />
          <span class="gname">{{ g.name }}</span>
          <NTag v-if="g.name === defaultGroupName" size="tiny" type="info" :bordered="false" round>默认</NTag>
          <NTag v-if="customByName[g.name]" size="tiny" type="success" :bordered="false" round>自定义</NTag>
          <NTag v-else-if="autoRegionSet[g.name]" size="tiny" type="warning" :bordered="false" round>自动地区</NTag>
          <NTag size="tiny" :bordered="false" round>{{ g.type }}</NTag>
          <span class="gnow">当前：<b>{{ g.now || '--' }}</b><template v-if="resolveLeafNode(g.now)"> <span class="gleaf">→ {{ resolveLeafNode(g.now) }}</span></template></span>
          <span class="muted">({{ g.all.length }})</span>
        </div>
        <div class="group-actions" @click.stop>
          <template v-if="customByName[g.name]">
            <NButton size="tiny" quaternary title="编辑自定义分组" @click="openEditGroup(customByName[g.name])">
              <template #icon><Pencil :size="12" /></template>
            </NButton>
            <NButton size="tiny" quaternary type="error" title="删除自定义分组" @click="deleteCustomGroup(customByName[g.name])">
              <template #icon><Trash2 :size="12" /></template>
            </NButton>
          </template>
          <NButton size="tiny" quaternary circle title="测速此分组" :loading="!!testingGroup[g.name]" @click="testGroupDelay(g.name, false)">
            <template #icon><Gauge :size="13" /></template>
          </NButton>
        </div>
      </div>

      <div v-if="!collapsed[g.name]" class="node-grid">
        <button
          v-for="node in filteredNodes(g)"
          :key="node.name"
          class="node-card"
          :class="{ active: g.now === node.name }"
          @click="g.type === 'Selector' && selectNode(g.name, node.name)"
        >
          <div class="node-top">
            <span class="node-name" :title="node.name">{{ node.name }}</span>
          </div>
          <div class="node-meta">
            <span class="node-type" :title="node.resolvedNow ? `${node.type} · 当前节点: ${node.resolvedNow}` : node.type"><b v-if="node.resolvedNow" class="sub-leaf">{{ node.resolvedNow }}</b><template v-else>{{ node.type }}</template></span>
            <span class="delay-pill" :class="delayClass(node)">{{ delayText(node) }}</span>
          </div>
        </button>
      </div>
    </div>

    <!-- Custom Group Editor Modal -->
    <NModal v-model:show="modalOpen" preset="card" :title="form.id ? '编辑自定义网络分组' : '新建自定义网络分组'" style="width: 620px; max-width: 94vw">
      <div class="modal-stack">
        <div class="form-row-2">
          <div class="f-col">
            <label class="lbl">分组名称</label>
            <NInput v-model:value="form.name" size="small" placeholder="例如：香港精选、日本游戏、Tripo3D" />
          </div>
          <div class="f-col">
            <label class="lbl">分组类型</label>
            <div class="seg-group">
              <button class="seg-btn" :class="{ active: form.type === 'select' }" @click="form.type = 'select'">手动选择</button>
              <button class="seg-btn" :class="{ active: form.type === 'url-test' }" @click="form.type = 'url-test'">自动测速</button>
              <button class="seg-btn" :class="{ active: form.type === 'fallback' }" @click="form.type = 'fallback'">故障转移</button>
            </div>
          </div>
        </div>

        <div class="f-col">
          <label class="lbl">节点来源订阅（支持动态跟随订阅更新）</label>
          <div class="chip-row">
            <button class="pick-chip" :class="{ active: !form.source_profile }" @click="form.source_profile = ''">全部已启用订阅</button>
            <button
              v-for="p in enabledProfiles"
              :key="p.id"
              class="pick-chip"
              :class="{ active: form.source_profile === p.id }"
              @click="form.source_profile = p.id"
            >{{ p.name || p.id }}</button>
          </div>
        </div>

        <div class="form-row-2">
          <div class="f-col">
            <label class="lbl">关键词 / 正则动态筛选（可选）</label>
            <NInput v-model:value="form.filter" size="small" placeholder="如 香港|HK 或 日本|JP|Tokyo" />
          </div>
          <div class="f-col">
            <label class="lbl">排除关键词（可选）</label>
            <NInput v-model:value="form.exclude" size="small" placeholder="如 免费|下载|x2" />
          </div>
        </div>

        <div v-if="form.filter || (form.source_profile && !(form.nodes && form.nodes.length))" class="preview-box">
          动态匹配预览：当前命中 <b>{{ previewMatchedNodes.length }}</b> 个节点
          <span v-if="previewMatchedNodes.length" class="muted">
            （{{ previewMatchedNodes.slice(0, 4).map(x => x.name).join('、') }}{{ previewMatchedNodes.length > 4 ? ' ...' : '' }}）
          </span>
        </div>

        <div class="f-col">
          <div style="display:flex;align-items:center;justify-content:space-between;gap:8px">
            <label class="lbl">跨订阅手动勾选节点 / 其他分组（已选 {{ form.nodes?.length || 0 }} 项）</label>
            <NInput v-model:value="nodePickSearch" size="tiny" clearable placeholder="搜索节点..." style="width: 180px" />
          </div>
          <div class="pick-scroll">
            <button
              v-for="item in selectableCandidates"
              :key="item.name"
              class="pick-chip"
              :class="{ active: (form.nodes || []).includes(item.name) }"
              @click="togglePickNode(item.name)"
            >
              <span>{{ item.name }}</span>
              <span class="chip-sub">{{ item.sub }}</span>
            </button>
          </div>
        </div>

        <div style="display:flex;align-items:center;justify-content:space-between">
          <div class="flat-toggle">
            <span>包含 DIRECT 直连选项</span>
            <NSwitch v-model:value="form.include_direct" size="small" />
          </div>
          <div style="display:flex;gap:8px">
            <NButton size="small" quaternary @click="modalOpen = false">取消</NButton>
            <NButton size="small" type="primary" :loading="savingGroup" @click="saveCustomGroup">保存并热重载</NButton>
          </div>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.page-stack { display: block; }
.page-stack > * + * { margin-top: 12px; }
.toolbar-card {
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px;
  padding: 10px 14px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
}
.toolbar-left, .toolbar-right { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.flat-toggle { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--native-muted); }

.group-card {
  position: relative; z-index: 0;
  border-radius: 10px; background: var(--native-surface); border: 1px solid var(--native-border);
}
.group-head {
  position: relative; z-index: 1;
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding: 10px 14px; border-radius: 10px; cursor: pointer; user-select: none;
}
.group-head:hover { background: var(--native-hover); }
.group-title { display: flex; align-items: center; gap: 8px; min-width: 0; flex-wrap: wrap; }
.gname { font-weight: 700; font-size: 13.5px; }
.gnow { font-size: 12px; color: var(--native-muted); }
.gnow b { color: var(--native-accent); font-weight: 600; }
.gleaf { color: var(--native-text); font-weight: 500; }
.sub-leaf { color: var(--native-accent); font-weight: 600; text-transform: none; letter-spacing: 0; }
.group-actions { display: flex; align-items: center; gap: 4px; }
.muted { color: var(--native-muted); font-size: 12px; }

.node-grid {
  position: relative; z-index: 1;
  display: grid; grid-template-columns: repeat(auto-fill, minmax(216px, 1fr)); gap: 8px;
  padding: 2px 14px 14px; background: var(--native-surface); border-radius: 0 0 10px 10px;
}
.node-card {
  width: 100%; height: 54px; box-sizing: border-box; overflow: hidden;
  text-align: left; padding: 8px 11px; border-radius: 8px;
  border: 1px solid var(--native-border); background: var(--native-surface-subtle);
  color: var(--native-text); cursor: pointer; font-family: inherit;
  display: flex; flex-direction: column; justify-content: space-between; align-items: stretch; gap: 4px;
  transition: border-color 0.12s, background 0.12s;
}
.node-card:hover { border-color: var(--native-accent); }
.node-card.active {
  border-color: var(--native-accent);
  background: var(--native-accent-soft);
  box-shadow: inset 0 0 0 1px var(--native-accent);
}
.node-top { width: 100%; min-width: 0; }
.node-name {
  display: block; width: 100%; font-size: 12.5px; font-weight: 600;
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
}
.node-meta {
  width: 100%; display: flex; align-items: center; justify-content: space-between;
  gap: 8px; font-size: 11px;
}
.node-type {
  color: var(--native-muted); text-transform: uppercase; letter-spacing: 0.2px;
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
.delay-pill {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-weight: 600; font-size: 11px; flex-shrink: 0; white-space: nowrap;
}
.delay-pill.good { color: #16a34a; }
.delay-pill.warn { color: #d97706; }
.delay-pill.bad { color: #dc2626; }
.delay-pill.idle { color: var(--native-muted); }
.empty-box { padding: 48px 0; }

.modal-stack { display: flex; flex-direction: column; gap: 12px; }
.form-row-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.f-col { display: flex; flex-direction: column; gap: 5px; }
.lbl { font-size: 12px; color: var(--native-muted); font-weight: 600; }
.seg-group { display: inline-flex; gap: 3px; padding: 2px; border-radius: 7px; background: var(--native-surface-subtle); border: 1px solid var(--native-border); width: fit-content; }
.seg-btn {
  border: none; background: transparent; color: var(--native-muted);
  border-radius: 5px; padding: 4px 10px; font-size: 12px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.seg-btn.active { background: var(--native-accent); color: #fff; }
.chip-row { display: flex; flex-wrap: wrap; gap: 6px; }
.pick-scroll {
  display: flex; flex-wrap: wrap; gap: 6px;
  max-height: 150px; overflow-y: auto; padding: 8px;
  border-radius: 8px; background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.pick-chip {
  display: inline-flex; align-items: center; gap: 5px;
  border: 1px solid var(--native-border); background: var(--native-surface);
  color: var(--native-text); border-radius: 99px; padding: 3px 10px;
  font-size: 11.5px; cursor: pointer; font-family: inherit;
}
.pick-chip.active {
  background: var(--native-accent-soft); border-color: var(--native-accent);
  color: var(--native-accent); font-weight: 600;
}
.chip-sub { font-size: 10px; opacity: 0.65; text-transform: uppercase; }
.preview-box {
  padding: 7px 10px; border-radius: 7px; font-size: 12px;
  background: var(--native-accent-soft); color: var(--native-text);
}
</style>
