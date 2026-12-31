<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from 'vue'
import { NButton, NInput, NModal, NSwitch, NTag, useMessage } from 'naive-ui'
import { CheckCircle2, Download, Pencil, Plus, RefreshCw, Star, Trash2 } from 'lucide-vue-next'
import { api, fmtBytes, fmtTime, type ProfileMeta } from '../api/ferry'

const emit = defineEmits<{ (e: 'changed'): void }>()
const msg = useMessage()
const loading = ref(false)
const busyId = ref('')
const updatingId = ref('')
const activeId = ref('')
const enabledIds = ref<string[]>([])
const profiles = ref<ProfileMeta[]>([])

// Add new remote subscription
const newName = ref('')
const newURL = ref('')
const adding = ref(false)
const importingVerge = ref(false)

// Edit subscription modal
const editModalOpen = ref(false)
const savingEdit = ref(false)
const editForm = ref({
  id: '',
  type: 'remote',
  name: '',
  prefix: '',
  url: '',
})

function isEnabled(id: string): boolean {
  return enabledIds.value.includes(id)
}

const sortedProfiles = computed(() => {
  return [...profiles.value].sort((a, b) => {
    const rank = (p: ProfileMeta) => (p.id === activeId.value ? 0 : isEnabled(p.id) ? 1 : 2)
    return rank(a) - rank(b)
  })
})

async function loadProfiles() {
  loading.value = true
  try {
    const d = await api<{ active_profile_id: string; enabled_profile_ids?: string[]; profiles: ProfileMeta[] }>('/api/profiles')
    activeId.value = d.active_profile_id || ''
    enabledIds.value = d.enabled_profile_ids && d.enabled_profile_ids.length > 0
      ? d.enabled_profile_ids
      : (d.active_profile_id ? [d.active_profile_id] : [])
    profiles.value = d.profiles || []
  } catch (e: any) {
    msg.error('加载订阅失败: ' + e.message)
  } finally {
    loading.value = false
  }
}

async function addRemote() {
  if (!newURL.value.trim()) return msg.warning('请输入订阅 URL')
  adding.value = true
  try {
    await api('/api/profiles/remote', {
      method: 'POST',
      body: JSON.stringify({ name: newName.value.trim(), url: newURL.value.trim() }),
    })
    newName.value = ''
    newURL.value = ''
    msg.success('订阅已添加')
    await loadProfiles()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    adding.value = false
  }
}

async function setPrimary(p: ProfileMeta) {
  if (p.id === activeId.value || busyId.value) return
  busyId.value = p.id
  try {
    const res = await api<{ active_profile_id: string; enabled_profile_ids: string[] }>(
      `/api/profiles/${encodeURIComponent(p.id)}/activate`,
      { method: 'POST' }
    )
    if (res && typeof res === 'object' && res.active_profile_id) {
      activeId.value = res.active_profile_id
      enabledIds.value = res.enabled_profile_ids || enabledIds.value
    } else {
      await loadProfiles()
    }
    msg.success(`已设为主订阅：${p.name || p.id}`)
    emit('changed')
  } catch (e: any) {
    msg.error('设置主订阅失败: ' + e.message)
    await loadProfiles()
  } finally {
    busyId.value = ''
  }
}

async function toggleSub(p: ProfileMeta, val: boolean) {
  if (busyId.value) return
  busyId.value = p.id
  try {
    const res = await api<{ active_profile_id: string; enabled_profile_ids: string[] }>(
      `/api/profiles/${encodeURIComponent(p.id)}/toggle`,
      { method: 'POST', body: JSON.stringify({ enabled: val }) }
    )
    if (res && typeof res === 'object' && Array.isArray(res.enabled_profile_ids)) {
      activeId.value = res.active_profile_id || activeId.value
      enabledIds.value = res.enabled_profile_ids
    } else {
      await loadProfiles()
    }
    msg.success(val ? `已启用：${p.name || p.id}` : `已关闭：${p.name || p.id}`)
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
    await loadProfiles()
  } finally {
    busyId.value = ''
  }
}

function openEditModal(p: ProfileMeta) {
  editForm.value = {
    id: p.id,
    type: p.type || 'remote',
    name: p.name || '',
    prefix: p.prefix || '',
    url: p.url || '',
  }
  editModalOpen.value = true
}

async function saveEdit() {
  if (!editForm.value.name.trim()) {
    return msg.warning('订阅名称不能为空')
  }
  savingEdit.value = true
  try {
    await api(`/api/profiles/${encodeURIComponent(editForm.value.id)}`, {
      method: 'PUT',
      body: JSON.stringify({
        name: editForm.value.name.trim(),
        prefix: editForm.value.prefix.trim(),
        url: editForm.value.url.trim(),
      }),
    })
    editModalOpen.value = false
    msg.success('订阅信息已保存')
    await loadProfiles()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingEdit.value = false
  }
}

async function updateProfile(id: string) {
  updatingId.value = id
  try {
    await api(`/api/profiles/${encodeURIComponent(id)}/update`, { method: 'POST' })
    msg.success('订阅已更新并热重载')
    await loadProfiles()
    emit('changed')
  } catch (e: any) {
    msg.error('更新失败: ' + e.message)
  } finally {
    updatingId.value = ''
  }
}

async function deleteProfile(id: string) {
  try {
    await api(`/api/profiles/${encodeURIComponent(id)}`, { method: 'DELETE' })
    msg.success('已删除订阅')
    await loadProfiles()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function importVerge() {
  importingVerge.value = true
  try {
    const res = await api<any>('/api/import/verge', { method: 'POST', body: JSON.stringify({}) })
    msg.success(`已从 Clash Verge 导入 ${res.imported || 0} 个订阅`)
    await loadProfiles()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    importingVerge.value = false
  }
}

onMounted(loadProfiles)
onActivated(loadProfiles)
</script>

<template>
  <div class="page-stack">
    <div class="card">
      <div class="card-head">
        <div class="card-title">订阅源 <span class="muted" style="font-weight:400">（已启用 {{ enabledIds.length }}）</span></div>
        <NButton size="small" secondary :loading="importingVerge" @click="importVerge">
          <template #icon><Download :size="13" /></template>
          导入 Clash Verge
        </NButton>
      </div>
      <div class="row-gap">
        <NInput v-model:value="newName" size="small" placeholder="名称（可选）" style="width: 170px" />
        <NInput v-model:value="newURL" size="small" placeholder="粘贴 Clash / Mihomo 订阅链接" style="flex: 1" @keyup.enter="addRemote" />
        <NButton size="small" type="primary" :loading="adding" @click="addRemote">
          <template #icon><Plus :size="13" /></template>
          添加
        </NButton>
      </div>
    </div>



    <div class="prof-grid">
      <div
        v-for="p in sortedProfiles"
        :key="p.id"
        class="prof-card"
        :class="{ primary: p.id === activeId, enabled: isEnabled(p.id), switching: busyId === p.id }"
      >
        <div class="prof-top">
          <div class="prof-name">
            <CheckCircle2 v-if="p.id === activeId" :size="15" class="accent" />
            <span :title="p.name || p.id">{{ p.name || p.id }}</span>
          </div>
          <div class="switch-wrap">
            <span class="sw-lbl" :class="{ on: isEnabled(p.id) }">{{ isEnabled(p.id) ? '已启用' : '未启用' }}</span>
            <NSwitch
              :value="isEnabled(p.id)"
              size="small"
              :loading="busyId === p.id"
              @update:value="val => toggleSub(p, val)"
            />
          </div>
        </div>

        <div class="tag-row">
          <NTag v-if="p.id === activeId" size="tiny" type="info" :bordered="false">主订阅</NTag>
          <NTag v-else-if="isEnabled(p.id)" size="tiny" type="success" :bordered="false">合并订阅</NTag>
          <NTag v-else size="tiny" :bordered="false">已停用</NTag>
          <NTag v-if="p.prefix && p.id !== activeId" size="tiny" :bordered="false">前缀: {{ p.prefix }}</NTag>
          <NTag v-if="p.override_file && p.id === activeId" size="tiny" :bordered="false">含 DNS 覆写</NTag>
        </div>

        <div class="prof-meta">
          <span v-if="p.total">流量：{{ fmtBytes((p.upload || 0) + (p.download || 0)) }} / {{ fmtBytes(p.total) }}</span>
          <span>更新：{{ fmtTime(p.updated_at) }}</span>
        </div>

        <div class="prof-foot">
          <NButton
            v-if="p.id !== activeId"
            size="tiny"
            secondary
            type="primary"
            :loading="busyId === p.id"
            @click="setPrimary(p)"
          >
            <template #icon><Star :size="12" /></template>
            设为主订阅
          </NButton>
          <span v-else class="primary-hint">当前主订阅</span>

          <div class="row-gap">
            <NButton size="tiny" quaternary title="编辑名称 / 前缀 / 链接" @click="openEditModal(p)">
              <template #icon><Pencil :size="13" /></template>
              编辑
            </NButton>
            <NButton v-if="p.type === 'remote'" size="tiny" quaternary :loading="updatingId === p.id" title="拉取最新节点" @click="updateProfile(p.id)">
              <template #icon><RefreshCw :size="13" /></template>
            </NButton>
            <NButton size="tiny" quaternary type="error" title="删除订阅" @click="deleteProfile(p.id)">
              <template #icon><Trash2 :size="13" /></template>
            </NButton>
          </div>
        </div>
      </div>
    </div>

    <!-- Edit Subscription Modal -->
    <NModal
      v-model:show="editModalOpen"
      preset="card"
      title="编辑订阅信息"
      style="width: 480px; max-width: 92vw"
      :segmented="{ content: true, footer: 'soft' }"
    >
      <div class="edit-stack">
        <div class="f-col">
          <label class="lbl">订阅名称</label>
          <NInput v-model:value="editForm.name" placeholder="例如：自建东京 VPS、iKuuu 机场" @keyup.enter="saveEdit" />
        </div>
        <div class="f-col">
          <label class="lbl">合并前缀（可选）</label>
          <NInput v-model:value="editForm.prefix" placeholder="留空默认使用订阅名称，如 IKUUU" />
        </div>
        <div class="f-col" v-if="editForm.type === 'remote'">
          <label class="lbl">远程订阅链接</label>
          <NInput v-model:value="editForm.url" type="textarea" :autosize="{ minRows: 2, maxRows: 3 }" />
        </div>
      </div>
      <template #footer>
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="editModalOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="savingEdit" @click="saveEdit">保存</NButton>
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
  display: flex; flex-direction: column; gap: 10px;
}
.card-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.card-title { font-weight: 700; font-size: 13.5px; }
.row-gap { display: flex; align-items: center; gap: 4px; }
.tag-row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.muted { font-size: 12px; color: var(--native-muted); }

.prof-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(310px, 1fr)); gap: 10px; }
.prof-card {
  padding: 13px 15px; border-radius: 10px;
  background: var(--native-surface); border: 1.5px solid var(--native-border);
  display: flex; flex-direction: column; gap: 9px;
  transition: border-color 0.14s, background 0.14s;
}
.prof-card.enabled { border-color: rgba(22, 163, 74, 0.45); }
.prof-card.primary {
  border-color: var(--native-accent);
  background: var(--native-accent-soft);
  box-shadow: inset 0 0 0 1px var(--native-accent);
}
.prof-card.switching { opacity: 0.72; }
.prof-top { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.prof-name { display: flex; align-items: center; gap: 6px; font-weight: 700; font-size: 13.5px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.accent { color: var(--native-accent); flex-shrink: 0; }
.switch-wrap { display: inline-flex; align-items: center; gap: 6px; flex-shrink: 0; }
.sw-lbl { font-size: 11.5px; color: var(--native-muted); }
.sw-lbl.on { color: #16a34a; font-weight: 600; }
.prof-meta { display: flex; flex-direction: column; gap: 2px; font-size: 11.5px; color: var(--native-muted); }
.prof-foot {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding-top: 8px; border-top: 1px solid var(--native-border);
}
.primary-hint { font-size: 11.5px; font-weight: 600; color: var(--native-accent); }

.edit-stack { display: flex; flex-direction: column; gap: 12px; }
.f-col { display: flex; flex-direction: column; gap: 5px; }
.lbl { font-size: 12px; font-weight: 600; color: var(--native-muted); }
</style>
