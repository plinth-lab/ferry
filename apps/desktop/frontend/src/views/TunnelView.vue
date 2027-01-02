<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref } from 'vue'
import {
  NButton,
  NInput,
  NInputNumber,
  NModal,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui'
import {
  Cable,
  Copy,
  Globe,
  Pencil,
  Plus,
  RefreshCw,
  Server,
  Settings2,
  Terminal,
  Trash2,
  Zap,
} from 'lucide-vue-next'
import { api, fmtBytes } from '../api/ferry'

interface TunnelRuleStatus {
  id: string
  name: string
  enabled: boolean
  protocol: 'http' | 'tcp'
  local_addr: string
  subdomain?: string
  remote_port?: number
  host_header?: string
  allow_non_loopback?: boolean
  updated_at?: number
  status: 'disabled' | 'connecting' | 'active' | 'error'
  public_url?: string
  public_addr?: string
  assigned_port?: number
  error?: string
  active_conns: number
  total_conns: number
  bytes_in: number
  bytes_out: number
}

interface TunnelStatus {
  enabled: boolean
  state: 'disabled' | 'connecting' | 'connected' | 'reconnecting' | 'error'
  server_addr: string
  use_tls: boolean
  insecure_skip_verify: boolean
  server_name?: string
  base_domain?: string
  has_token: boolean
  session_id?: string
  connected_at?: number
  latency_ms?: number
  reconnect_attempts: number
  last_error?: string
  active_conns: number
  total_conns: number
  bytes_in: number
  bytes_out: number
  rules: TunnelRuleStatus[]
}

const emit = defineEmits<{ (e: 'changed'): void }>()
const msg = useMessage()

const st = ref<TunnelStatus | null>(null)
const loading = ref(false)
const busy = ref(false)
const showConfig = ref(false)
const configInitialized = ref(false)

const cfgDraft = ref({
  server_addr: '',
  token: '',
  use_tls: true,
  insecure_skip_verify: false,
  server_name: '',
  base_domain: '',
})
const savingCfg = ref(false)
const testingCfg = ref(false)

const ruleModalOpen = ref(false)
const savingRule = ref(false)
const ruleError = ref('')
const ruleDraft = ref<{
  id: string
  name: string
  enabled: boolean
  protocol: 'http' | 'tcp'
  local_addr: string
  subdomain: string
  remote_port: number
  host_header: string
  allow_non_loopback: boolean
}>({
  id: '',
  name: '',
  enabled: true,
  protocol: 'http',
  local_addr: '127.0.0.1:3000',
  subdomain: '',
  remote_port: 0,
  host_header: '',
  allow_non_loopback: false,
})

const deleteTarget = ref<TunnelRuleStatus | null>(null)
const deletingRule = ref(false)

let pollTimer: number | null = null
let viewActive = true
let skipInitialActivate = false
let loadStatusInFlight: Promise<void> | null = null

const stateBadge = computed<{ text: string; type: 'success' | 'warning' | 'error' | 'default' | 'info' }>(() => {
  const s = st.value?.state || 'disabled'
  switch (s) {
    case 'connected': return { text: '已连接', type: 'success' }
    case 'connecting': return { text: '连接中', type: 'info' }
    case 'reconnecting': return { text: `重连中 (${st.value?.reconnect_attempts || 0})`, type: 'warning' }
    case 'error': return { text: '配置异常', type: 'error' }
    default: return { text: '未启用', type: 'default' }
  }
})

const activeRuleCount = computed(() =>
  (st.value?.rules || []).filter(r => r.status === 'active').length
)

const relayDeployCmd = computed(() => {
  const domain = cfgDraft.value.base_domain.trim() || st.value?.base_domain || 'tunnel.local'
  const tlsPart = cfgDraft.value.use_tls ? ' --tls-cert cert.pem --tls-key key.pem' : ''
  return `ferry-relay --control :19443 --http :18080 --domain ${domain}${tlsPart} --token <YOUR_SECRET_TOKEN>`
})

function syncDraftFromStatus(data: TunnelStatus) {
  cfgDraft.value = {
    server_addr: data.server_addr || '',
    token: '',
    use_tls: data.server_addr ? !!data.use_tls : true,
    insecure_skip_verify: !!data.insecure_skip_verify,
    server_name: data.server_name || '',
    base_domain: data.base_domain || '',
  }
  if (!configInitialized.value) {
    configInitialized.value = true
    showConfig.value = !data.server_addr || !data.has_token
  }
}

function loadStatus(silent = false): Promise<void> {
  if (loadStatusInFlight) return loadStatusInFlight
  if (!silent) loading.value = true
  loadStatusInFlight = (async () => {
    try {
      const data = await api<TunnelStatus>('/api/tunnel/status')
      st.value = data
      if (!showConfig.value || !configInitialized.value) {
        syncDraftFromStatus(data)
      }
    } catch (e: any) {
      if (!silent) msg.error(e.message)
    } finally {
      if (!silent) loading.value = false
      loadStatusInFlight = null
    }
  })()
  return loadStatusInFlight
}

async function toggleEnabled(val: boolean) {
  if (busy.value) return
  if (val && (!st.value?.server_addr || !st.value?.has_token)) {
    showConfig.value = true
    msg.warning('请先填写 ferry-relay 服务端地址和鉴权 Token')
    return
  }
  busy.value = true
  try {
    const res = await api<{ status: TunnelStatus }>('/api/tunnel/config', {
      method: 'POST',
      body: JSON.stringify({ enabled: val }),
    })
    st.value = res.status
    msg.success(val ? '已启动内网穿透托管' : '已暂停内网穿透')
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    busy.value = false
  }
}

async function saveRelayConfig() {
  if (!cfgDraft.value.server_addr.trim()) {
    msg.warning('请填写 ferry-relay 服务端地址（例如 1.2.3.4:19443）')
    return
  }
  if (!cfgDraft.value.token.trim() && !st.value?.has_token) {
    msg.warning('请填写服务端共享鉴权 Token')
    return
  }
  savingCfg.value = true
  try {
    const res = await api<{ status: TunnelStatus }>('/api/tunnel/config', {
      method: 'POST',
      body: JSON.stringify({
        server_addr: cfgDraft.value.server_addr.trim(),
        token: cfgDraft.value.token.trim(),
        use_tls: cfgDraft.value.use_tls,
        insecure_skip_verify: cfgDraft.value.insecure_skip_verify,
        server_name: cfgDraft.value.server_name.trim(),
        base_domain: cfgDraft.value.base_domain.trim(),
      }),
    })
    st.value = res.status
    cfgDraft.value.token = ''
    showConfig.value = false
    msg.success('中继配置已保存')
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingCfg.value = false
  }
}

async function testRelayConfig() {
  testingCfg.value = true
  try {
    const res = await api<{ ok: boolean; latency_ms: number; base_domain?: string }>('/api/tunnel/test', {
      method: 'POST',
      body: JSON.stringify({
        server_addr: cfgDraft.value.server_addr.trim(),
        token: cfgDraft.value.token.trim(),
        use_tls: cfgDraft.value.use_tls,
        insecure_skip_verify: cfgDraft.value.insecure_skip_verify,
        server_name: cfgDraft.value.server_name.trim(),
      }),
    })
    if (res.base_domain && !cfgDraft.value.base_domain.trim()) {
      cfgDraft.value.base_domain = res.base_domain
    }
    msg.success(`中继鉴权握手成功（${res.latency_ms} ms）`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    testingCfg.value = false
  }
}

async function reconnectNow() {
  busy.value = true
  try {
    const res = await api<{ status: TunnelStatus }>('/api/tunnel/reconnect', { method: 'POST' })
    st.value = res.status
    msg.success('已触发立即重连')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    busy.value = false
  }
}

function openCreateRule() {
  ruleError.value = ''
  ruleDraft.value = {
    id: '',
    name: '',
    enabled: true,
    protocol: 'http',
    local_addr: '127.0.0.1:3000',
    subdomain: '',
    remote_port: 0,
    host_header: '',
    allow_non_loopback: false,
  }
  ruleModalOpen.value = true
}

function openEditRule(r: TunnelRuleStatus) {
  ruleError.value = ''
  ruleDraft.value = {
    id: r.id,
    name: r.name,
    enabled: r.enabled,
    protocol: r.protocol,
    local_addr: r.local_addr,
    subdomain: r.subdomain || '',
    remote_port: r.remote_port || 0,
    host_header: r.host_header || '',
    allow_non_loopback: !!r.allow_non_loopback,
  }
  ruleModalOpen.value = true
}

async function saveRule() {
  savingRule.value = true
  ruleError.value = ''
  try {
    const res = await api<{ status: TunnelStatus }>('/api/tunnel/rules', {
      method: 'POST',
      body: JSON.stringify({
        id: ruleDraft.value.id || undefined,
        name: ruleDraft.value.name.trim(),
        enabled: ruleDraft.value.enabled,
        protocol: ruleDraft.value.protocol,
        local_addr: ruleDraft.value.local_addr.trim(),
        subdomain: ruleDraft.value.protocol === 'http' ? ruleDraft.value.subdomain.trim() : '',
        remote_port: ruleDraft.value.protocol === 'tcp' ? (ruleDraft.value.remote_port || 0) : 0,
        host_header: ruleDraft.value.protocol === 'http' ? ruleDraft.value.host_header.trim() : '',
        allow_non_loopback: ruleDraft.value.allow_non_loopback,
      }),
    })
    st.value = res.status
    ruleModalOpen.value = false
    msg.success('隧道规则已保存并热同步')
    emit('changed')
  } catch (e: any) {
    ruleError.value = e.message || '保存失败'
  } finally {
    savingRule.value = false
  }
}

async function toggleRule(r: TunnelRuleStatus, val: boolean) {
  try {
    const res = await api<{ status: TunnelStatus }>(
      `/api/tunnel/rules/${encodeURIComponent(r.id)}/toggle`,
      { method: 'POST', body: JSON.stringify({ enabled: val }) }
    )
    st.value = res.status
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function confirmDeleteRule() {
  const target = deleteTarget.value
  if (!target) return
  deletingRule.value = true
  try {
    const res = await api<{ status: TunnelStatus }>(
      `/api/tunnel/rules/${encodeURIComponent(target.id)}`,
      { method: 'DELETE' }
    )
    st.value = res.status
    deleteTarget.value = null
    msg.success(`已删除隧道「${target.name}」`)
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    deletingRule.value = false
  }
}

function publicEndpointText(r: TunnelRuleStatus): string {
  if (r.protocol === 'http') {
    if (r.public_url) return r.public_url
    const dom = st.value?.base_domain || 'tunnel.local'
    return r.subdomain ? `${r.subdomain}.${dom}` : '--'
  }
  if (r.public_addr) return r.public_addr
  if (r.assigned_port) return `:${r.assigned_port}`
  if (r.remote_port) return `:${r.remote_port}`
  return '自动分配端口'
}

async function copyText(val: string, label: string) {
  try {
    await navigator.clipboard.writeText(val)
    msg.success(label)
  } catch {
    msg.error('复制失败')
  }
}

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(() => {
    if (viewActive && !document.hidden) {
      loadStatus(true)
    }
  }, 4000)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

onMounted(() => {
  viewActive = true
  skipInitialActivate = true
  loadStatus()
  startPolling()
})

onActivated(() => {
  if (skipInitialActivate) {
    skipInitialActivate = false
    return
  }
  viewActive = true
  loadStatus(true)
  startPolling()
})

onDeactivated(() => {
  viewActive = false
  skipInitialActivate = false
  stopPolling()
})

onUnmounted(() => {
  viewActive = false
  skipInitialActivate = false
  stopPolling()
})
</script>

<template>
  <div class="tun-page">
    <!-- 1. Top Status & Control Strip -->
    <div class="card head-card">
      <div class="head-left">
        <div class="row-gap">
          <Cable :size="16" />
          <span class="card-title">内网穿透与隧道托管</span>
          <NTag size="tiny" :bordered="false" :type="stateBadge.type">{{ stateBadge.text }}</NTag>
          <span v-if="st?.state === 'connected' && st.latency_ms !== undefined" class="muted mono" style="font-size: 11.5px">
            {{ st.latency_ms }} ms
          </span>
        </div>
        <div class="sub-metrics muted mono">
          <span>中继：{{ st?.server_addr || '未配置' }}</span>
          <span>·</span>
          <span>在线隧道 {{ activeRuleCount }}/{{ st?.rules?.length || 0 }}</span>
          <span>·</span>
          <span>活动连接 {{ st?.active_conns || 0 }}</span>
          <span>·</span>
          <span>↑{{ fmtBytes(st?.bytes_out || 0) }} ↓{{ fmtBytes(st?.bytes_in || 0) }}</span>
        </div>
        <div v-if="st?.last_error && st.enabled" class="err-inline">
          {{ st.last_error }}
        </div>
      </div>

      <div class="row-gap" style="flex-wrap: wrap">
        <NSwitch :value="!!st?.enabled" :loading="busy" @update:value="toggleEnabled" />
        <NButton v-if="st?.enabled" size="small" secondary :loading="busy" @click="reconnectNow">
          <template #icon><RefreshCw :size="13" /></template>
          重连
        </NButton>
        <NButton size="small" secondary @click="showConfig = !showConfig">
          <template #icon><Settings2 :size="13" /></template>
          中继配置
        </NButton>
        <NButton size="small" type="primary" @click="openCreateRule">
          <template #icon><Plus :size="13" /></template>
          新建隧道
        </NButton>
      </div>
    </div>

    <!-- 2. Collapsible Relay Server Config Card -->
    <div v-if="showConfig" class="card">
      <div class="card-head">
        <div class="row-gap">
          <Server :size="14" />
          <span class="card-title">ferry-relay 服务端配置</span>
          <NTag size="tiny" :bordered="false">FRT1 · HMAC-SHA256 多路复用</NTag>
        </div>
        <NButton size="tiny" quaternary @click="showConfig = false">收起</NButton>
      </div>

      <div class="cfg-grid">
        <div>
          <div class="field-label">中继控制地址</div>
          <NInput v-model:value="cfgDraft.server_addr" size="small" placeholder="例如 relay.local:19443 或公网 IP:19443" class="mono" />
        </div>
        <div>
          <div class="field-label">鉴权 Token（不传明文，HMAC 签名）</div>
          <NInput
            v-model:value="cfgDraft.token"
            type="password"
            show-password-on="click"
            size="small"
            :placeholder="st?.has_token ? '已保存（留空保持不变）' : '输入与 ferry-relay 一致的共享密钥'"
          />
        </div>
        <div>
          <div class="field-label">默认根域名（HTTP 子域名展示提示）</div>
          <NInput v-model:value="cfgDraft.base_domain" size="small" placeholder="例如 tunnel.local" class="mono" />
        </div>
        <div>
          <div class="field-label">TLS 传输加密</div>
          <div class="tls-row">
            <div class="row-gap">
              <NSwitch v-model:value="cfgDraft.use_tls" size="small" />
              <span style="font-size: 12px">启用 TLS</span>
            </div>
            <div v-if="cfgDraft.use_tls" class="row-gap">
              <NSwitch v-model:value="cfgDraft.insecure_skip_verify" size="small" />
              <span class="muted" style="font-size: 12px">跳过自签名校验</span>
            </div>
            <NTag v-else size="tiny" :bordered="false" type="warning">明文仅限可信内网</NTag>
          </div>
        </div>
      </div>

      <div class="relay-cmd-box">
        <div class="row-gap" style="min-width: 0; flex: 1">
          <Terminal :size="13" style="flex-shrink: 0; opacity: 0.7" />
          <code class="mono relay-cmd-text">{{ relayDeployCmd }}</code>
        </div>
        <NButton size="tiny" quaternary @click="copyText(relayDeployCmd, '已复制 ferry-relay 启动命令')">
          <template #icon><Copy :size="12" /></template>
          复制服务端命令
        </NButton>
      </div>

      <div class="row-gap" style="justify-content: flex-end; margin-top: 10px">
        <NButton size="small" secondary :loading="testingCfg" @click="testRelayConfig">
          <template #icon><Zap :size="13" /></template>
          测试连接
        </NButton>
        <NButton size="small" type="primary" :loading="savingCfg" @click="saveRelayConfig">
          保存配置
        </NButton>
      </div>
    </div>

    <!-- 3. Tunnel Rules List -->
    <div class="card">
      <div class="card-head">
        <div class="row-gap">
          <Globe :size="14" />
          <span class="card-title">本地服务映射规则</span>
          <NTag size="tiny" :bordered="false">{{ st?.rules?.length || 0 }} 条</NTag>
        </div>
        <span class="muted" style="font-size: 11.5px">严格白名单：仅允许中继访问下方已启用的本地端口，修改规则自动热同步</span>
      </div>

      <div v-if="!loading && (!st || st.rules.length === 0)" class="empty-inline">
        暂无隧道规则。点击右上角「新建隧道」即可将本地 Web 服务（HTTP 子域名）或任意 TCP 端口暴露到公网中继。
      </div>

      <div v-else class="rule-list">
        <div v-for="r in st?.rules || []" :key="r.id" class="rule-row">
          <div class="rule-main">
            <div class="row-gap">
              <span class="status-dot" :class="r.status" />
              <NTag size="tiny" :bordered="false" :type="r.protocol === 'http' ? 'info' : 'warning'" class="mono">
                {{ r.protocol.toUpperCase() }}
              </NTag>
              <span class="rule-name">{{ r.name }}</span>
              <span v-if="r.error" class="err-tag">{{ r.error }}</span>
            </div>

            <div class="rule-addrs mono">
              <span class="pub-addr" :title="publicEndpointText(r)">{{ publicEndpointText(r) }}</span>
              <button
                v-if="r.public_url || r.public_addr"
                class="mini-copy"
                title="复制公网入口"
                @click="copyText(r.public_url || r.public_addr || '', '已复制隧道入口地址')"
              >
                <Copy :size="11" />
              </button>
              <span class="muted">→</span>
              <span>{{ r.local_addr }}</span>
              <span v-if="r.host_header" class="muted">（Host: {{ r.host_header }}）</span>
            </div>
          </div>

          <div class="rule-right">
            <div class="rule-stats mono muted">
              <span>{{ r.active_conns }} 并发</span>
              <span>↑{{ fmtBytes(r.bytes_out) }} ↓{{ fmtBytes(r.bytes_in) }}</span>
            </div>
            <NSwitch size="small" :value="r.enabled" @update:value="(v: boolean) => toggleRule(r, v)" />
            <NButton size="tiny" quaternary title="编辑" @click="openEditRule(r)">
              <template #icon><Pencil :size="12" /></template>
            </NButton>
            <NButton size="tiny" quaternary type="error" title="删除" @click="deleteTarget = r">
              <template #icon><Trash2 :size="12" /></template>
            </NButton>
          </div>
        </div>
      </div>
    </div>

    <!-- Add / Edit Tunnel Rule Modal -->
    <NModal v-model:show="ruleModalOpen" preset="card" :title="ruleDraft.id ? '编辑隧道规则' : '新建隧道规则'" style="width: 480px; max-width: 92vw">
      <div class="modal-form">
        <div class="proto-switch">
          <button class="proto-btn" :class="{ active: ruleDraft.protocol === 'http' }" @click="ruleDraft.protocol = 'http'">
            HTTP / WebSocket（子域名）
          </button>
          <button class="proto-btn" :class="{ active: ruleDraft.protocol === 'tcp' }" @click="ruleDraft.protocol = 'tcp'">
            TCP 端口透传
          </button>
        </div>

        <div class="modal-grid">
          <div>
            <div class="field-label">规则名称</div>
            <NInput v-model:value="ruleDraft.name" size="small" placeholder="例如：本地前端 / Webhook" />
          </div>
          <div>
            <div class="field-label">本地目标地址</div>
            <NInput v-model:value="ruleDraft.local_addr" size="small" placeholder="127.0.0.1:3000 或 3000" class="mono" />
          </div>
        </div>

        <template v-if="ruleDraft.protocol === 'http'">
          <div class="modal-grid">
            <div>
              <div class="field-label">子域名前缀</div>
              <NInput v-model:value="ruleDraft.subdomain" size="small" placeholder="例如 api（仅小写字母/数字/-）" class="mono" />
            </div>
            <div>
              <div class="field-label">Host 请求头覆写（可选）</div>
              <NInput v-model:value="ruleDraft.host_header" size="small" placeholder="例如 localhost:3000" class="mono" />
            </div>
          </div>
        </template>

        <template v-else>
          <div>
            <div class="field-label">中继监听端口（0 表示由 ferry-relay 自动分配）</div>
            <NInputNumber v-model:value="ruleDraft.remote_port" size="small" :min="0" :max="65535" style="width: 100%" />
          </div>
        </template>

        <div class="row-gap" style="justify-content: space-between; margin-top: 4px; flex-wrap: wrap">
          <div class="row-gap" style="gap: 12px">
            <div class="row-gap">
              <NSwitch v-model:value="ruleDraft.enabled" size="small" />
              <span class="muted" style="font-size: 12px">立即启用</span>
            </div>
            <div class="row-gap">
              <NSwitch v-model:value="ruleDraft.allow_non_loopback" size="small" />
              <span class="muted" style="font-size: 12px">允许非回环目标</span>
            </div>
          </div>
          <div class="row-gap">
            <NButton size="small" quaternary :disabled="savingRule" @click="ruleModalOpen = false">取消</NButton>
            <NButton size="small" type="primary" :loading="savingRule" @click="saveRule">保存</NButton>
          </div>
        </div>

        <div v-if="ruleError" class="err-banner">{{ ruleError }}</div>
      </div>
    </NModal>

    <!-- Delete Confirm Modal -->
    <NModal :show="!!deleteTarget" preset="card" title="删除隧道规则" style="width: 390px; max-width: 90vw" @update:show="(v: boolean) => { if (!v) deleteTarget = null }">
      <div class="muted" style="margin-bottom: 14px; line-height: 1.6">
        确定删除隧道 <strong>{{ deleteTarget?.name }}</strong>？删除后中继将立即释放对应路由/端口。
      </div>
      <div class="row-gap" style="justify-content: flex-end">
        <NButton size="small" quaternary :disabled="deletingRule" @click="deleteTarget = null">取消</NButton>
        <NButton size="small" type="error" :loading="deletingRule" @click="confirmDeleteRule">确认删除</NButton>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.tun-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.card {
  background: var(--card-bg, rgba(128, 128, 128, 0.06));
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.16));
  border-radius: 12px;
  padding: 13px 15px;
}
.head-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.head-left {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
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
.sub-metrics {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 11.5px;
}
.err-inline {
  font-size: 11.5px;
  color: #ef4444;
}
.row-gap {
  display: flex;
  align-items: center;
  gap: 6px;
}
.muted { opacity: 0.65; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; }

.cfg-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 10px 12px;
}
.field-label {
  font-size: 12px;
  font-weight: 600;
  margin-bottom: 5px;
  opacity: 0.85;
}
.tls-row {
  display: flex;
  align-items: center;
  gap: 14px;
  height: 28px;
}
.relay-cmd-box {
  margin-top: 12px;
  padding: 8px 10px;
  border-radius: 8px;
  background: rgba(128, 128, 128, 0.08);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.relay-cmd-text {
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.empty-inline {
  font-size: 12.5px;
  opacity: 0.65;
  padding: 8px 0;
}
.rule-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.rule-row {
  padding: 10px 12px;
  border-radius: 10px;
  background: rgba(128, 128, 128, 0.06);
  border: 1px solid var(--border-color, rgba(128, 128, 128, 0.14));
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}
.rule-main {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
  flex: 1;
}
.rule-name {
  font-weight: 700;
  font-size: 13px;
}
.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex-shrink: 0;
  background: rgba(128, 128, 128, 0.45);
}
.status-dot.active { background: #22c55e; box-shadow: 0 0 0 2px rgba(34, 197, 94, 0.22); }
.status-dot.connecting { background: #3b82f6; }
.status-dot.error { background: #ef4444; }
.err-tag {
  font-size: 11px;
  color: #ef4444;
}
.rule-addrs {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
}
.pub-addr {
  font-weight: 600;
  color: var(--accent, #0a84ff);
}
.mini-copy {
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.6;
  cursor: pointer;
  padding: 2px;
  display: inline-flex;
  align-items: center;
}
.mini-copy:hover { opacity: 1; }
.rule-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rule-stats {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  font-size: 11px;
  line-height: 1.35;
  margin-right: 4px;
}

.modal-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.modal-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.proto-switch {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px;
  padding: 3px;
  border-radius: 9px;
  background: rgba(128, 128, 128, 0.1);
}
.proto-btn {
  border: none;
  background: transparent;
  color: inherit;
  padding: 6px 10px;
  border-radius: 7px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  opacity: 0.7;
}
.proto-btn.active {
  background: var(--accent-soft, rgba(59, 130, 246, 0.18));
  color: var(--accent, #0a84ff);
  opacity: 1;
}
.err-banner {
  padding: 8px 10px;
  border-radius: 8px;
  font-size: 12px;
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(239, 68, 68, 0.3);
  color: #ef4444;
}
</style>
