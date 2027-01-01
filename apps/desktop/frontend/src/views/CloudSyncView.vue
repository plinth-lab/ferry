<script setup lang="ts">
import { onActivated, onMounted, ref } from 'vue'
import {
  NAlert,
  NButton,
  NInput,
  NModal,
  NRadioButton,
  NRadioGroup,
  NSwitch,
  NTag,
  useMessage,
} from 'naive-ui'
import {
  Cloud,
  Download,
  HardDrive,
  History,
  Lock,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
} from 'lucide-vue-next'
import { api, fmtBytes, fmtTime } from '../api/ferry'

const emit = defineEmits<{ (e: 'changed'): void }>()
const msg = useMessage()

interface SyncConfig {
  enabled: boolean
  mode: 'unified' | 'isolated'
  provider: 'webdav' | 's3'
  device_id: string
  device_name: string
  endpoint: string
  bucket: string
  region: string
  prefix: string
  access_key: string
  secret_key: string
  username: string
  password: string
  passphrase: string
  sync_selected_nodes: boolean
  last_sync_rev: number
  last_sync_at: number
  last_sync_error: string
}

interface SyncEvent {
  rev: number
  timestamp: number
  device_id: string
  device_name: string
  summary: string
  profiles: number
  rules: number
  groups: number
}

interface RemoteSource {
  source_id: string
  kind: 'unified' | 'device'
  name: string
  platform?: string
  mode?: string
  is_self: boolean
  rev: number
  updated_at: number
  profiles: number
  rules: number
  groups: number
  pinboards?: number
  pinned?: number
  summary: string
  events?: SyncEvent[]
}

interface PullPreview {
  source_id: string
  source_name: string
  remote_profiles: number
  remote_rules: number
  remote_groups: number
  remote_services: number
  local_profiles: number
  local_rules: number
  local_groups: number
  local_only_profs: number
  local_only_rules: number
  local_only_groups: number
  remote_pinboards?: number
  remote_pinned?: number
  local_pinboards?: number
  local_pinned?: number
  local_only_pinboards?: number
}

interface BackupInfo {
  name: string
  created_at: number
  size: number
  profiles: number
  rules: number
  groups: number
}

const cfg = ref<SyncConfig>({
  enabled: false,
  mode: 'isolated',
  provider: 'webdav',
  device_id: '',
  device_name: '',
  endpoint: '',
  bucket: '',
  region: 'auto',
  prefix: 'ferry-sync',
  access_key: '',
  secret_key: '',
  username: '',
  password: '',
  passphrase: '',
  sync_selected_nodes: false,
  last_sync_rev: 0,
  last_sync_at: 0,
  last_sync_error: '',
})

const sources = ref<RemoteSource[]>([])
const backups = ref<BackupInfo[]>([])
const busy = ref(false)
const testing = ref(false)
const previewOpen = ref(false)
const preview = ref<PullPreview | null>(null)

async function loadStatus() {
  try {
    const res = await api<{ config: SyncConfig; sources: RemoteSource[]; backups: BackupInfo[] }>('/api/sync/status')
    if (res.config) cfg.value = { ...cfg.value, ...res.config }
    sources.value = res.sources || []
    backups.value = res.backups || []
  } catch (e: any) {
    msg.error(e.message || '加载云同步状态失败')
  }
}

async function saveConfig(silent = false) {
  busy.value = true
  try {
    const saved = await api<SyncConfig>('/api/sync/config', {
      method: 'POST',
      body: JSON.stringify(cfg.value),
    })
    cfg.value = { ...cfg.value, ...saved }
    if (!silent) msg.success('云同步配置已保存')
  } catch (e: any) {
    msg.error(e.message || '保存失败')
  } finally {
    busy.value = false
  }
}

async function onModeChange(mode: 'unified' | 'isolated') {
  cfg.value.mode = mode
  await saveConfig(true)
  msg.info(mode === 'unified' ? '已切为统一模式（自动三向合并）' : '已切为隔离模式（仅备份，绝不自动覆盖本机）')
}

async function testConn() {
  testing.value = true
  try {
    await saveConfig(true)
    await api('/api/sync/test', { method: 'POST' })
    msg.success('云存储连接验证成功')
  } catch (e: any) {
    msg.error(e.message || '连接验证失败')
  } finally {
    testing.value = false
  }
}

async function syncNow() {
  if (!cfg.value.endpoint || !cfg.value.passphrase) {
    msg.warning('请先填写云存储地址与端到端加密主口令')
    return
  }
  busy.value = true
  try {
    cfg.value.enabled = true
    await api('/api/sync/config', { method: 'POST', body: JSON.stringify(cfg.value) })
    const res = await api<{ summary: string; status: { config: SyncConfig; sources: RemoteSource[]; backups: BackupInfo[] } }>('/api/sync/now', {
      method: 'POST',
    })
    if (res.status) {
      cfg.value = { ...cfg.value, ...res.status.config }
      sources.value = res.status.sources || []
      backups.value = res.status.backups || []
    }
    msg.success(res.summary || '同步完成')
    emit('changed')
  } catch (e: any) {
    msg.error(e.message || '同步失败')
    await loadStatus()
  } finally {
    busy.value = false
  }
}

async function refreshSources() {
  busy.value = true
  try {
    const res = await api<{ sources: RemoteSource[] }>('/api/sync/sources')
    sources.value = res.sources || []
    msg.success(`已刷新 ${sources.value.length} 个云端版本来源`)
  } catch (e: any) {
    msg.error(e.message || '拉取远端版本列表失败')
  } finally {
    busy.value = false
  }
}

async function openPullPreview(sourceId: string) {
  busy.value = true
  try {
    preview.value = await api<PullPreview>(`/api/sync/preview?source_id=${encodeURIComponent(sourceId)}`)
    previewOpen.value = true
  } catch (e: any) {
    msg.error(e.message || '解密远端快照失败')
  } finally {
    busy.value = false
  }
}

async function applyPull(strategy: 'merge' | 'overwrite' | 'profiles_only' | 'rules_only' | 'pinboards_only') {
  if (!preview.value) return
  busy.value = true
  try {
    const res = await api<{ summary: string; status: { config: SyncConfig; sources: RemoteSource[]; backups: BackupInfo[] } }>('/api/sync/pull', {
      method: 'POST',
      body: JSON.stringify({ source_id: preview.value.source_id, strategy }),
    })
    previewOpen.value = false
    if (res.status) {
      backups.value = res.status.backups || []
    }
    msg.success(res.summary || '已应用远端配置')
    emit('changed')
  } catch (e: any) {
    msg.error(e.message || '应用失败')
  } finally {
    busy.value = false
  }
}

async function restoreBackup(name: string) {
  busy.value = true
  try {
    await api('/api/sync/restore', { method: 'POST', body: JSON.stringify({ name }) })
    msg.success(`已回滚至本地备份 ${name}`)
    emit('changed')
  } catch (e: any) {
    msg.error(e.message || '回滚失败')
  } finally {
    busy.value = false
  }
}

onMounted(loadStatus)
onActivated(loadStatus)
</script>

<template>
  <div class="sync-page">
    <!-- Top Banner & Mode Selector -->
    <div class="sync-card">
      <div class="sync-head">
        <div>
          <div class="sync-title">
            <Cloud :size="18" />
            <span>加密云同步</span>
            <NTag size="tiny" type="success" :bordered="false">
              <template #icon><Lock :size="11" /></template>
              Argon2id + AES-256-GCM
            </NTag>
          </div>
          <div class="sync-sub">
            端到端密文同步，设备端口/TUN/抓包项仅存本地。
          </div>
        </div>
        <div class="sync-actions">
          <NButton size="small" secondary :loading="busy" @click="refreshSources">
            <template #icon><RefreshCw :size="14" /></template>
            刷新远端版本
          </NButton>
          <NButton size="small" type="primary" :loading="busy" @click="syncNow">
            <template #icon><Cloud :size="14" /></template>
            {{ cfg.mode === 'unified' ? '立即三向同步' : '备份本机并刷新' }}
          </NButton>
        </div>
      </div>

      <div class="mode-row">
        <div class="mode-item" :class="{ active: cfg.mode === 'unified' }" @click="onModeChange('unified')">
          <div class="mode-name">统一模式（主力机推荐）</div>
          <div class="mode-desc">多设备三向自动合并，保持配置一致</div>
        </div>
        <div class="mode-item" :class="{ active: cfg.mode === 'isolated' }" @click="onModeChange('isolated')">
          <div class="mode-name">隔离模式（测试机 / 办公机推荐）</div>
          <div class="mode-desc">仅独立备份本机，手动预览拉取</div>
        </div>
      </div>

      <div class="meta-strip">
        <span>本机设备：<b>{{ cfg.device_name || cfg.device_id }}</b></span>
        <span>上次同步：<b>{{ cfg.last_sync_at ? `v${cfg.last_sync_rev} · ${fmtTime(cfg.last_sync_at)}` : '尚未同步' }}</b></span>
        <span v-if="cfg.last_sync_error" class="err-text">错误：{{ cfg.last_sync_error }}</span>
      </div>
    </div>

    <div class="sync-grid">
      <!-- Left Column: Provider Config -->
      <div class="sync-card">
        <div class="sec-head">
          <HardDrive :size="15" />
          <span>云存储后端与加密口令</span>
        </div>

        <div class="form-grid">
          <div class="field">
            <label>存储协议</label>
            <NRadioGroup v-model:value="cfg.provider" size="small">
              <NRadioButton value="webdav">WebDAV</NRadioButton>
              <NRadioButton value="s3">S3 / R2</NRadioButton>
            </NRadioGroup>
          </div>

          <div class="field">
            <label>本机显示名称</label>
            <NInput v-model:value="cfg.device_name" size="small" placeholder="例如：MacBook Pro 主力机" />
          </div>

          <div class="field">
            <label>{{ cfg.provider === 's3' ? 'S3 / R2 Endpoint URL' : 'WebDAV 服务地址' }}</label>
            <NInput
              v-model:value="cfg.endpoint"
              size="small"
              :placeholder="cfg.provider === 's3' ? 'https://<account>.r2.cloudflarestorage.com' : 'https://dav.jianguoyun.com/dav'"
            />
          </div>

          <template v-if="cfg.provider === 'webdav'">
            <div class="field-2col">
              <div class="field">
                <label>WebDAV 用户名</label>
                <NInput v-model:value="cfg.username" size="small" placeholder="账号邮箱" />
              </div>
              <div class="field">
                <label>应用密码 / Token</label>
                <NInput v-model:value="cfg.password" size="small" type="password" show-password-on="click" />
              </div>
            </div>
          </template>
          <template v-else>
            <div class="field-2col">
              <div class="field">
                <label>Bucket 名称</label>
                <NInput v-model:value="cfg.bucket" size="small" placeholder="ferry-sync" />
              </div>
              <div class="field">
                <label>Region</label>
                <NInput v-model:value="cfg.region" size="small" placeholder="auto" />
              </div>
            </div>
            <div class="field-2col">
              <div class="field">
                <label>Access Key ID</label>
                <NInput v-model:value="cfg.access_key" size="small" />
              </div>
              <div class="field">
                <label>Secret Access Key</label>
                <NInput v-model:value="cfg.secret_key" size="small" type="password" show-password-on="click" />
              </div>
            </div>
          </template>

          <div class="field-2col">
            <div class="field">
              <label>远端目录前缀</label>
              <NInput v-model:value="cfg.prefix" size="small" placeholder="ferry-sync" />
            </div>
            <div class="field">
              <label>端到端加密主口令（仅存本地）</label>
              <NInput v-model:value="cfg.passphrase" size="small" type="password" show-password-on="click" placeholder="多端一致即可解密" />
            </div>
          </div>

          <div class="switch-row">
            <div>
              <div class="sw-title">同步当前各组已选节点</div>
              <div class="sw-desc">关闭时各设备独立选节点</div>
            </div>
            <NSwitch v-model:value="cfg.sync_selected_nodes" size="small" />
          </div>

          <div class="btn-row">
            <NButton size="small" secondary :loading="testing" @click="testConn">测试连通性</NButton>
            <NButton size="small" type="primary" :loading="busy" @click="saveConfig(false)">保存后端配置</NButton>
          </div>
        </div>
      </div>

      <!-- Right Column: Remote Sources & Version Events + Local Pre-Sync Backups -->
      <div class="right-col">
        <div class="sync-card">
          <div class="sec-head">
            <History :size="15" />
            <span>各设备配置快照与版本事件 ({{ sources.length }})</span>
          </div>

          <div v-if="sources.length === 0" class="empty-box">
            暂无远端快照，配置后端后点击右上角同步。
          </div>

          <div v-else class="source-list">
            <div v-for="src in sources" :key="src.source_id" class="source-item">
              <div class="src-top">
                <div class="src-info">
                  <div class="src-name">
                    <span>{{ src.name }}</span>
                    <NTag size="tiny" :type="src.kind === 'unified' ? 'info' : 'default'" :bordered="false">
                      {{ src.kind === 'unified' ? `统一池 v${src.rev}` : `${src.platform || 'device'} · v${src.rev}` }}
                    </NTag>
                    <NTag v-if="src.is_self" size="tiny" type="success" :bordered="false">本机</NTag>
                  </div>
                  <div class="src-meta">
                    {{ src.profiles }} 订阅 · {{ src.rules }} 规则 · {{ src.groups }} 自定义组<template v-if="src.pinboards"> · {{ src.pinboards }} 片段组 ({{ src.pinned || 0 }})</template> · 更新于 {{ fmtTime(src.updated_at) }}
                  </div>
                  <div v-if="src.summary" class="src-summary">{{ src.summary }}</div>
                </div>
                <NButton
                  v-if="!src.is_self"
                  size="tiny"
                  type="primary"
                  secondary
                  :loading="busy"
                  @click="openPullPreview(src.source_id)"
                >
                  <template #icon><Download :size="12" /></template>
                  预览拉取
                </NButton>
              </div>

              <div v-if="src.events && src.events.length > 0" class="event-timeline">
                <div v-for="ev in src.events.slice(0, 5)" :key="ev.rev + '-' + ev.timestamp" class="ev-row">
                  <span class="ev-rev">v{{ ev.rev }}</span>
                  <span class="ev-dev">{{ ev.device_name }}</span>
                  <span class="ev-sum">{{ ev.summary }}</span>
                  <span class="ev-time">{{ fmtTime(ev.timestamp) }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="sync-card">
          <div class="sec-head">
            <ShieldCheck :size="15" />
            <span>覆盖前本地安全备份 ({{ backups.length }})</span>
          </div>
          <div v-if="backups.length === 0" class="empty-box">
            同步/覆盖前自动保留最近 5 份本地快照。
          </div>
          <div v-else class="backup-list">
            <div v-for="bk in backups" :key="bk.name" class="bk-row">
              <div>
                <div class="bk-name">{{ bk.name }}</div>
                <div class="bk-meta">
                  {{ bk.profiles }} 订阅 · {{ bk.rules }} 规则 · {{ bk.groups }} 组 · {{ fmtBytes(bk.size) }} · {{ fmtTime(bk.created_at) }}
                </div>
              </div>
              <NButton size="tiny" secondary :loading="busy" @click="restoreBackup(bk.name)">
                <template #icon><RotateCcw :size="12" /></template>
                一键回滚
              </NButton>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Diff Preview & Strategy Pull Modal -->
    <NModal v-model:show="previewOpen" preset="card" :title="`从「${preview?.source_name || ''}」拉取配置`" style="width: 480px; max-width: 92vw">
      <div v-if="preview" class="preview-body">
        <div class="preview-stats">
          <div>远端快照：<b>{{ preview.remote_profiles }}</b> 份订阅 · <b>{{ preview.remote_rules }}</b> 条规则 · <b>{{ preview.remote_groups }}</b> 个自定义组 · <b>{{ preview.remote_pinboards || 0 }}</b> 片段组 ({{ preview.remote_pinned || 0 }}条)</div>
          <div>本机当前：<b>{{ preview.local_profiles }}</b> 份订阅 · <b>{{ preview.local_rules }}</b> 条规则 · <b>{{ preview.local_groups }}</b> 个自定义组 · <b>{{ preview.local_pinboards || 0 }}</b> 片段组 ({{ preview.local_pinned || 0 }}条)</div>
        </div>
        <NAlert
          v-if="preview.local_only_profs > 0 || preview.local_only_rules > 0 || preview.local_only_groups > 0"
          type="warning"
          :bordered="false"
          title="检测到本机独有配置"
        >
          本机有 {{ preview.local_only_profs }} 份独有订阅、{{ preview.local_only_rules }} 条独有规则、{{ preview.local_only_groups }} 个独有组。执行任何拉取前都会自动保存本地备份。
        </NAlert>
        <div class="pull-choices">
          <NButton type="primary" block :loading="busy" @click="applyPull('merge')">
            智能合并（保留本机独有 + 更新远端）
          </NButton>
          <div class="pull-row2">
            <NButton secondary style="flex:1" :loading="busy" @click="applyPull('profiles_only')">仅拉取订阅</NButton>
            <NButton secondary style="flex:1" :loading="busy" @click="applyPull('rules_only')">仅拉取规则与组</NButton>
            <NButton secondary style="flex:1" :loading="busy" @click="applyPull('pinboards_only')">仅拉取片段组</NButton>
          </div>
          <NButton type="error" ghost block :loading="busy" @click="applyPull('overwrite')">
            完全覆盖本机
          </NButton>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.sync-page {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.sync-card {
  background: var(--native-surface);
  border: 1px solid var(--native-border);
  border-radius: 12px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sync-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  flex-wrap: wrap;
}
.sync-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 15px;
  font-weight: 600;
}
.sync-sub {
  margin-top: 4px;
  font-size: 12px;
  color: var(--native-muted);
}
.sync-actions {
  display: flex;
  gap: 8px;
}
.mode-row {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}
.mode-item {
  border: 1px solid var(--native-border);
  border-radius: 10px;
  padding: 12px;
  cursor: pointer;
  background: var(--native-surface-subtle);
  transition: all 0.16s ease;
}
.mode-item.active {
  border-color: #007aff;
  background: rgba(0, 122, 255, 0.08);
}
.mode-name {
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 4px;
}
.mode-desc {
  font-size: 12px;
  color: var(--native-muted);
  line-height: 1.5;
}
.meta-strip {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 12px;
  color: var(--native-muted);
}
.err-text {
  color: #e5484d;
}
.sync-grid {
  display: grid;
  grid-template-columns: minmax(340px, 1fr) minmax(360px, 1.15fr);
  gap: 14px;
  align-items: start;
}
.right-col {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.sec-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
}
.form-grid {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.field label {
  font-size: 12px;
  color: var(--native-muted);
}
.field-2col {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.switch-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--native-surface-subtle);
}
.sw-title {
  font-size: 12.5px;
  font-weight: 500;
}
.sw-desc {
  font-size: 11.5px;
  color: var(--native-muted);
}
.btn-row {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 4px;
}
.empty-box {
  font-size: 12px;
  color: var(--native-muted);
  padding: 14px;
  border-radius: 8px;
  background: var(--native-surface-subtle);
  line-height: 1.6;
}
.source-list, .backup-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.source-item {
  border: 1px solid var(--native-border);
  border-radius: 10px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.src-top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 10px;
}
.src-name {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
}
.src-meta {
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--native-muted);
}
.src-summary {
  margin-top: 3px;
  font-size: 12px;
  color: var(--native-text);
}
.event-timeline {
  background: var(--native-surface-subtle);
  border-radius: 8px;
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.ev-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11.5px;
  color: var(--native-muted);
}
.ev-rev {
  font-family: ui-monospace, monospace;
  font-weight: 600;
  color: #007aff;
}
.ev-dev {
  font-weight: 500;
  color: var(--native-text);
}
.ev-sum {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bk-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  padding: 9px 10px;
  border-radius: 8px;
  background: var(--native-surface-subtle);
}
.bk-name {
  font-size: 12px;
  font-family: ui-monospace, monospace;
  font-weight: 600;
}
.bk-meta {
  font-size: 11.5px;
  color: var(--native-muted);
  margin-top: 2px;
}
.preview-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.preview-stats {
  font-size: 12.5px;
  line-height: 1.7;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--native-surface-subtle);
}
.pull-choices {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pull-row2 {
  display: flex;
  gap: 8px;
}
</style>
