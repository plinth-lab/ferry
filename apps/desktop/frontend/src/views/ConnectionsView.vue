<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref } from 'vue'
import { NButton, NInput, NTag, useMessage } from 'naive-ui'
import { ArrowDownCircle, CheckCircle2, GitBranch, Pause, Play, Search, Signpost, Trash2, X } from 'lucide-vue-next'
import { api, fmtBytes } from '../api/ferry'

const msg = useMessage()
const conns = ref<any[]>([])
const uploadTotal = ref(0)
const downloadTotal = ref(0)
const filter = ref('')
const paused = ref(false)
const selectedId = ref<string | null>(null)
let timer: number | undefined
let skipInitialActivate = false
let loadConnsInFlight: Promise<void> | null = null

const filtered = computed(() => {
  const kw = filter.value.trim().toLowerCase()
  return conns.value.filter(c => {
    if (!kw) return true
    const host = (c.metadata?.host || c.metadata?.destinationIP || '').toLowerCase()
    const chain = (c.chains || []).join(' ').toLowerCase()
    const rule = `${c.rule || ''} ${c.rulePayload || ''}`.toLowerCase()
    const proc = (c.metadata?.process || c.metadata?.processPath || '').toLowerCase()
    return host.includes(kw) || chain.includes(kw) || rule.includes(kw) || proc.includes(kw)
  })
})

const selectedConn = computed(() => {
  if (!selectedId.value) return null
  return conns.value.find(c => c.id === selectedId.value) || null
})

function chainSteps(c: any): string[] {
  return Array.isArray(c?.chains) ? [...c.chains].reverse() : []
}

function procName(c: any): string {
  if (c?.metadata?.process) return c.metadata.process
  const p = c?.metadata?.processPath || ''
  if (!p) return '-'
  const parts = p.split(/[\/]/)
  return parts[parts.length - 1] || '-'
}

function fmtStart(iso?: string): string {
  if (!iso) return '--'
  const d = new Date(iso)
  if (isNaN(d.getTime())) return iso
  return d.toLocaleTimeString('zh-CN', { hour12: false })
}

async function loadConns() {
  if (paused.value) return
  try {
    const res = await api<{ connections: any[]; uploadTotal?: number; downloadTotal?: number }>('/mihomo/connections')
    conns.value = res.connections || []
    if (typeof res.uploadTotal === 'number') uploadTotal.value = res.uploadTotal
    if (typeof res.downloadTotal === 'number') downloadTotal.value = res.downloadTotal
  } catch {}
}

function startPoll() {
  stopPoll()
  loadConns()
  timer = window.setInterval(loadConns, 1500)
}

function stopPoll() {
  if (timer) {
    clearInterval(timer)
    timer = undefined
  }
}

async function closeConn(id: string) {
  try {
    await api(`/mihomo/connections/${encodeURIComponent(id)}`, { method: 'DELETE' })
    if (selectedId.value === id) selectedId.value = null
    await loadConns()
    msg.success('已断开该连接')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function closeAll() {
  try {
    await api('/mihomo/connections', { method: 'DELETE' })
    conns.value = []
    selectedId.value = null
    msg.success('已断开全部活动连接')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function quickRoute(host: string, target: 'DIRECT' | 'PROXY' | 'REJECT') {
  if (!host) return
  try {
    await api('/api/routing/rules', {
      method: 'POST',
      body: JSON.stringify({ enabled: true, type: 'DOMAIN-SUFFIX', value: host, target, note: '活动连接快捷添加' }),
    })
    msg.success(`${host} → ${target}`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

onMounted(startPoll)
onActivated(startPoll)
onDeactivated(stopPoll)
onUnmounted(stopPoll)
</script>

<template>
  <div class="conn-shell">
    <!-- Top Summary & Controls -->
    <div class="toolbar">
      <div class="stats-strip">
        <div class="stat-pill">
          <span class="st-lbl">活动连接</span>
          <b class="st-val mono">{{ filtered.length }}</b>
        </div>
        <div class="stat-pill">
          <span class="st-lbl">累计上传</span>
          <b class="st-val mono">{{ fmtBytes(uploadTotal) }}</b>
        </div>
        <div class="stat-pill">
          <span class="st-lbl">累计下载</span>
          <b class="st-val mono">{{ fmtBytes(downloadTotal) }}</b>
        </div>
      </div>

      <div class="row-gap">
        <NInput v-model:value="filter" size="small" clearable placeholder="搜索域名 / 进程 / 规则" style="width: 240px">
          <template #prefix><Search :size="14" /></template>
        </NInput>
        <NButton size="small" secondary @click="paused = !paused">
          <template #icon><Play v-if="paused" :size="13" /><Pause v-else :size="13" /></template>
          {{ paused ? '继续' : '暂停' }}
        </NButton>
        <NButton size="small" tertiary type="error" @click="closeAll">
          <template #icon><Trash2 :size="13" /></template>
          全部断开
        </NButton>
      </div>
    </div>

    <!-- Split Workspace: Connection Rows (Left) + Visual Multi-Hop Chain Inspector (Right) -->
    <div class="conn-split" :class="{ 'has-detail': !!selectedConn }">
      <div class="conn-list-pane">
        <div v-if="filtered.length === 0" class="empty-hint">
          暂无活动连接，点击任意连接可在右侧查看链路与快速分流。
        </div>
        <div v-else class="conn-list">
          <div
            v-for="c in filtered.slice(0, 160)"
            :key="c.id"
            class="conn-row"
            :class="{ active: selectedId === c.id }"
            @click="selectedId = selectedId === c.id ? null : c.id"
          >
            <div class="conn-main">
              <div class="conn-host-line">
                <span class="conn-host mono">{{ c.metadata?.host || c.metadata?.destinationIP }}:{{ c.metadata?.destinationPort }}</span>
                <span v-if="procName(c) !== '-'" class="proc-chip">{{ procName(c) }}</span>
              </div>
              <div class="conn-meta">
                <NTag size="tiny" :bordered="false">{{ c.metadata?.network }}</NTag>
                <span class="muted">{{ c.rule }} {{ c.rulePayload ? `(${c.rulePayload})` : '' }}</span>
                <span class="chain">→ {{ chainSteps(c).join(' → ') }}</span>
              </div>
            </div>
            <div class="conn-traffic mono">
              <span>↑ {{ fmtBytes(c.upload) }}</span>
              <span>↓ {{ fmtBytes(c.download) }}</span>
            </div>
            <div class="conn-ops" @click.stop>
              <NButton size="tiny" quaternary circle title="断开连接" @click="closeConn(c.id)">
                <template #icon><X :size="13" /></template>
              </NButton>
            </div>
          </div>
        </div>
      </div>

      <!-- Right Visual Chain Inspector -->
      <aside v-if="selectedConn" class="detail-pane">
        <div class="det-head">
          <div class="det-title-wrap">
            <div class="det-host mono selectable">{{ selectedConn.metadata?.host || selectedConn.metadata?.destinationIP }}:{{ selectedConn.metadata?.destinationPort }}</div>
            <div class="row-gap" style="margin-top: 4px">
              <NTag size="tiny" type="info" :bordered="false">{{ (selectedConn.metadata?.network || 'tcp').toUpperCase() }}</NTag>
              <NTag v-if="selectedConn.metadata?.type" size="tiny" :bordered="false">{{ selectedConn.metadata.type }}</NTag>
              <span class="muted mono">{{ fmtStart(selectedConn.start) }}</span>
            </div>
          </div>
          <NButton size="tiny" quaternary circle @click="selectedId = null">
            <template #icon><X :size="14" /></template>
          </NButton>
        </div>

        <div class="det-section">
          <div class="det-sec-title">完整路由与代理链路</div>
          <div class="chain-flow">
            <div class="cf-step">
              <div class="cf-line-col">
                <ArrowDownCircle :size="14" class="cf-ico muted" />
                <div class="cf-vbar"></div>
              </div>
              <div class="cf-body">
                <span class="cf-tag">入站</span>
                <span class="cf-val mono">{{ selectedConn.metadata?.inboundName || 'MIXED' }} :{{ selectedConn.metadata?.inboundPort || '--' }}</span>
              </div>
            </div>

            <div class="cf-step">
              <div class="cf-line-col">
                <Signpost :size="14" class="cf-ico warn" />
                <div v-if="chainSteps(selectedConn).length" class="cf-vbar"></div>
              </div>
              <div class="cf-body">
                <span class="cf-tag">规则</span>
                <span class="cf-val">{{ selectedConn.rule || '-' }}{{ selectedConn.rulePayload ? ` (${selectedConn.rulePayload})` : '' }}</span>
              </div>
            </div>

            <div v-for="(step, idx) in chainSteps(selectedConn)" :key="idx" class="cf-step">
              <div class="cf-line-col">
                <CheckCircle2 v-if="idx === chainSteps(selectedConn).length - 1" :size="14" class="cf-ico ok" />
                <GitBranch v-else :size="14" class="cf-ico acc" />
                <div v-if="idx < chainSteps(selectedConn).length - 1" class="cf-vbar"></div>
              </div>
              <div class="cf-body">
                <span class="cf-tag">{{ idx === chainSteps(selectedConn).length - 1 ? '落地' : `跳点 ${idx + 1}` }}</span>
                <span class="cf-val" :class="{ final: idx === chainSteps(selectedConn).length - 1 }">{{ step }}</span>
              </div>
            </div>
          </div>
        </div>

        <div class="det-metrics">
          <div class="m-box up">
            <span class="muted">本次上传</span>
            <b class="mono">{{ fmtBytes(selectedConn.upload) }}</b>
          </div>
          <div class="m-box down">
            <span class="muted">本次下载</span>
            <b class="mono">{{ fmtBytes(selectedConn.download) }}</b>
          </div>
        </div>

        <div class="det-section">
          <div class="det-sec-title">连接元数据</div>
          <div class="kv-box">
            <div class="kv-row">
              <span class="kv-k">源地址</span>
              <span class="kv-v mono selectable">{{ selectedConn.metadata?.sourceIP || '-' }}:{{ selectedConn.metadata?.sourcePort || '-' }}</span>
            </div>
            <div v-if="selectedConn.metadata?.remoteDestination || selectedConn.metadata?.destinationIP" class="kv-row">
              <span class="kv-k">远端 IP</span>
              <span class="kv-v mono selectable">{{ selectedConn.metadata?.remoteDestination || selectedConn.metadata?.destinationIP }}</span>
            </div>
            <div class="kv-row">
              <span class="kv-k">进程</span>
              <span class="kv-v mono selectable">{{ procName(selectedConn) }}</span>
            </div>
            <div v-if="selectedConn.metadata?.processPath" class="kv-row">
              <span class="kv-k">路径</span>
              <span class="kv-v mono selectable">{{ selectedConn.metadata.processPath }}</span>
            </div>
            <div v-if="selectedConn.metadata?.dnsMode" class="kv-row">
              <span class="kv-k">DNS</span>
              <span class="kv-v mono">{{ selectedConn.metadata.dnsMode }}</span>
            </div>
          </div>
        </div>

        <div class="det-actions">
          <template v-if="selectedConn.metadata?.host">
            <NButton size="tiny" secondary @click="quickRoute(selectedConn.metadata.host, 'DIRECT')">设为直连</NButton>
            <NButton size="tiny" secondary type="primary" @click="quickRoute(selectedConn.metadata.host, 'PROXY')">设为代理</NButton>
            <NButton size="tiny" secondary type="error" @click="quickRoute(selectedConn.metadata.host, 'REJECT')">设为拦截</NButton>
          </template>
          <NButton size="tiny" tertiary type="error" style="margin-left: auto" @click="closeConn(selectedConn.id)">断开此连接</NButton>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.conn-shell {
  display: flex;
  flex-direction: column;
  gap: 10px;
  height: calc(100vh - 108px);
  min-height: 480px;
}
.toolbar {
  display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap;
  padding: 9px 14px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
  flex-shrink: 0;
}
.stats-strip { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.stat-pill {
  display: inline-flex; align-items: center; gap: 6px;
  padding: 4px 10px; border-radius: 7px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.st-lbl { font-size: 11.5px; color: var(--native-muted); }
.st-val { font-size: 12px; font-variant-numeric: tabular-nums; }
.row-gap { display: flex; align-items: center; gap: 8px; }
.muted { font-size: 11.8px; color: var(--native-muted); }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }

.conn-split {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 10px;
}
.conn-split.has-detail {
  grid-template-columns: minmax(0, 1fr) 340px;
}

.conn-list-pane {
  min-height: 0;
  overflow-y: auto;
  padding-right: 2px;
}
.empty-hint {
  padding: 36px 16px; text-align: center; font-size: 12.5px; color: var(--native-muted);
  background: var(--native-surface); border: 1px solid var(--native-border); border-radius: 10px;
}
.conn-list { display: flex; flex-direction: column; gap: 6px; }
.conn-row {
  display: flex; align-items: center; gap: 10px; padding: 8px 12px; border-radius: 9px;
  background: var(--native-surface); border: 1px solid var(--native-border);
  cursor: pointer; transition: border-color 0.14s ease, background 0.14s ease;
}
.conn-row:hover { border-color: rgba(0, 122, 255, 0.35); }
.conn-row.active {
  border-color: var(--native-accent);
  background: var(--native-accent-soft);
}
.conn-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.conn-host-line { display: flex; align-items: center; gap: 6px; min-width: 0; }
.conn-host { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.proc-chip {
  font-size: 10.5px; padding: 1px 6px; border-radius: 5px;
  background: var(--native-surface-subtle); color: var(--native-muted); flex-shrink: 0;
}
.conn-meta { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: 11.5px; }
.chain { color: var(--native-accent); font-weight: 600; }
.conn-traffic {
  display: flex; flex-direction: column; align-items: flex-end; gap: 1px;
  color: var(--native-muted); white-space: nowrap; font-size: 11.2px;
  font-variant-numeric: tabular-nums; min-width: 78px;
}
.conn-ops { display: flex; align-items: center; gap: 2px; flex-shrink: 0; }

/* Right Chain Detail Pane */
.detail-pane {
  min-height: 0;
  overflow-y: auto;
  padding: 13px 14px;
  border-radius: 10px;
  background: var(--native-surface);
  border: 1px solid var(--native-border);
  display: flex;
  flex-direction: column;
  gap: 13px;
}
.det-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 8px; }
.det-title-wrap { min-width: 0; flex: 1; }
.det-host { font-weight: 700; font-size: 13px; word-break: break-all; }

.det-section { display: flex; flex-direction: column; gap: 7px; }
.det-sec-title { font-size: 11.5px; font-weight: 700; color: var(--native-muted); }

.chain-flow {
  padding: 10px 11px; border-radius: 9px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column;
}
.cf-step { display: flex; align-items: stretch; gap: 9px; }
.cf-line-col { display: flex; flex-direction: column; align-items: center; width: 16px; flex-shrink: 0; }
.cf-ico { flex-shrink: 0; margin-top: 2px; }
.cf-ico.warn { color: #f59e0b; }
.cf-ico.acc { color: var(--native-accent); }
.cf-ico.ok { color: #16a34a; }
.cf-vbar { width: 1.5px; flex: 1; min-height: 14px; background: var(--native-border); margin: 2px 0; }
.cf-body { display: flex; align-items: baseline; gap: 6px; padding-bottom: 8px; min-width: 0; flex: 1; }
.cf-step:last-child .cf-body { padding-bottom: 0; }
.cf-tag { font-size: 10.5px; font-weight: 600; color: var(--native-muted); flex-shrink: 0; min-width: 34px; }
.cf-val { font-size: 12px; font-weight: 500; word-break: break-all; }
.cf-val.final { color: #16a34a; font-weight: 700; }

.det-metrics { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.m-box {
  padding: 8px 10px; border-radius: 8px;
  display: flex; flex-direction: column; gap: 2px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.m-box.up b { color: var(--native-accent); font-size: 13px; }
.m-box.down b { color: #16a34a; font-size: 13px; }

.kv-box {
  padding: 9px 10px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 6px;
}
.kv-row { display: flex; align-items: flex-start; gap: 8px; font-size: 11.5px; }
.kv-k { width: 48px; color: var(--native-muted); flex-shrink: 0; }
.kv-v { flex: 1; min-width: 0; word-break: break-all; }

.det-actions { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; padding-top: 2px; }
</style>
