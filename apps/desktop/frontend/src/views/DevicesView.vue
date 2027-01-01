<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { NButton, NCheckbox, NCheckboxGroup, NInput, NModal, NProgress, NSelect, NSwitch, NTag, NTooltip, useMessage } from 'naive-ui'
import {
  Bug,
  ClipboardCopy,
  Copy,
  Download,
  Eye,
  FileArchive,
  FileText,
  Film,
  FolderOpen,
  FolderPlus,
  Image as ImageIcon,
  Laptop,
  Lock,
  MessageSquare,
  Paperclip,
  Package,
  Pencil,
  QrCode,
  Radar,
  RefreshCw,
  Search,
  Send,
  ShieldCheck,
  Smartphone,
  Trash2,
  Upload,
  UserPlus,
  Users,
  Wifi,
} from 'lucide-vue-next'
import { api, apiURL, fmtBytes } from '../api/ferry'

interface DeviceGroup {
  id: string
  name: string
  note?: string
  is_personal: boolean
  key_version?: number
  invite_code: string
  invite_token: string
  clipboard_enabled: boolean
  auto_clipboard: boolean
  auto_accept_files: boolean
  allow_config_sync?: boolean
  member_ids?: string[]
  device_count: number
  online_count: number
  created_at: number
}

interface ConnectedDevice {
  id: string
  fingerprint?: string
  name: string
  platform: string
  ip: string
  port?: number
  group_id: string
  group_name?: string
  group_ids?: string[]
  group_names?: string[]
  paired_at: number
  last_seen: number
  online: boolean
  auto_accept?: boolean
}

interface MessageFileRef {
  file_id?: string
  name: string
  size: number
  mime_type?: string
  local_path?: string
  exists_on_disk: boolean
}

interface MessageFileBatch {
  offer_id?: string
  encrypted?: boolean
  status: string
  direction?: string
  files: MessageFileRef[]
}

interface ChatMessage {
  id: string
  group_id: string
  kind: 'clipboard' | 'text' | 'file' | 'image'
  sender_id: string
  sender_name: string
  created_at: number
  text?: string
  image_id?: string
  width?: number
  height?: number
  ocr_text?: string
  file_batch?: MessageFileBatch
}

interface NearbyPeer {
  id: string
  name: string
  platform: string
  ip: string
  port: number
  visibility: string
  last_seen: number
}

interface ClipboardItem {
  id: string
  group_id: string
  content: string
  from_device_id: string
  from_device_name: string
  created_at: number
}

interface TransferFile {
  id: string
  name: string
  size: number
  mime_type?: string
  stored_path?: string
  from_device_id: string
  from_device_name: string
  direction: 'received' | 'sent'
  from_public?: boolean
  encrypted?: boolean
  created_at: number
}

const emit = defineEmits<{
  (e: 'changed'): void
  (e: 'capture-device', dev: { ip: string; name: string }): void
}>()

const msg = useMessage()
const connectStatus = ref<any>(null)
const activeGroupId = ref('personal')
const selectedIP = ref('')
const qrBust = ref(Date.now())
const busyToggle = ref(false)
const busyConfig = ref(false)
const discovering = ref(false)
const rotating = ref(false)

// Unified Group Chat Message Stream & Clipboard
const chatMessages = ref<ChatMessage[]>([])
const chatInput = ref('')
const sendingChat = ref(false)
const clipItems = ref<ClipboardItem[]>([])
const clipInput = ref('')
const sendingClip = ref(false)

// Files
const files = ref<TransferFile[]>([])
const fileFilter = ref('')
const fileInputRef = ref<HTMLInputElement | null>(null)
const dragging = ref(false)
const uploading = ref(false)
const uploadHint = ref('')
const uploadPercent = ref(0)
const uploadSpeed = ref('')
const previewImgUrl = ref('')
const previewImgName = ref('')

// Modals
const qrModalOpen = ref(false)
const hostRenameOpen = ref(false)
const hostNameDraft = ref('')
const createGroupOpen = ref(false)
const newGroupName = ref('')
const newGroupNote = ref('')
const editGroupOpen = ref(false)
const editGroupName = ref('')
const editGroupNote = ref('')
const membersModalOpen = ref(false)
const selectedMemberIds = ref<string[]>([])
const savingMembers = ref(false)
const renameOpen = ref(false)
const renameDevId = ref('')
const renameDraft = ref('')
const renameGroupId = ref('personal')
const savingRename = ref(false)

// Authorize nearby peer into a group
const authPeerOpen = ref(false)
const authPeer = ref<NearbyPeer | null>(null)
const authPeerPin = ref('')
const authPeerGroupId = ref('personal')
const authingPeer = ref(false)

// Two-phase Send-to-Peer modal (with optional AES-256 passcode)
const sendPeerOpen = ref(false)
const sendTarget = ref<{ name: string; ip: string; port: number; remoteToken?: string; inGroup?: boolean } | null>(null)
const sendFiles = ref<File[]>([])
const sendEncrypted = ref(false)
const sendPasscode = ref('')
const sendingPeer = ref(false)
const peerFileInputRef = ref<HTMLInputElement | null>(null)

const rightTab = ref<'chat' | 'files'>('chat')
let es: EventSource | null = null

const groups = computed<DeviceGroup[]>(() => connectStatus.value?.groups || [])
const activeGroup = computed<DeviceGroup | null>(() =>
  groups.value.find(g => g.id === activeGroupId.value) || groups.value[0] || null
)
const devices = computed<ConnectedDevice[]>(() => connectStatus.value?.devices || [])
const nearbyPeers = computed<NearbyPeer[]>(() => {
  const pairedFPs = new Set(devices.value.map(d => d.fingerprint).filter(Boolean))
  const pairedIPs = new Set(devices.value.map(d => `${d.ip}:${d.port || 19095}`))
  return (connectStatus.value?.nearby_peers || []).filter((p: NearbyPeer) =>
    !pairedFPs.has(p.id) && !pairedIPs.has(`${p.ip}:${p.port}`)
  )
})
const lanIPs = computed<string[]>(() => connectStatus.value?.lan_ips || [])
const activeIP = computed(() => selectedIP.value || lanIPs.value[0] || '')
const groupOptions = computed(() => groups.value.map(g => ({ label: g.name, value: g.id })))

const activeGroupPairURL = computed(() => {
  if (!activeIP.value || !activeGroup.value || !connectStatus.value?.port) return ''
  return `http://${activeIP.value}:${connectStatus.value.port}/pair?token=${activeGroup.value.invite_token}`
})

const qrSrc = computed(() => {
  if (!connectStatus.value?.running || !activeGroup.value) return ''
  const qs = new URLSearchParams()
  if (activeIP.value) qs.set('ip', activeIP.value)
  qs.set('group_id', activeGroup.value.id)
  qs.set('_t', String(qrBust.value))
  return apiURL('/api/connect/qr.svg?' + qs.toString())
})

const formattedGroupPIN = computed(() => {
  const pin = String(activeGroup.value?.invite_code || connectStatus.value?.pair_pin || '')
  return pin.length === 6 ? `${pin.slice(0, 3)} ${pin.slice(3)}` : (pin || '------')
})

function devicesInGroup(gid: string): ConnectedDevice[] {
  return devices.value.filter(d => {
    if (Array.isArray(d.group_ids) && d.group_ids.length > 0) {
      return d.group_ids.includes(gid)
    }
    return (d.group_id || 'personal') === gid
  })
}

const filteredFiles = computed(() => {
  const kw = fileFilter.value.trim().toLowerCase()
  if (!kw) return files.value
  return files.value.filter(f =>
    f.name.toLowerCase().includes(kw) || (f.from_device_name || '').toLowerCase().includes(kw)
  )
})

function random6Digits(): string {
  return String(Math.floor(100000 + Math.random() * 900000))
}

function fileExt(name: string): string {
  const idx = name.lastIndexOf('.')
  return idx >= 0 ? name.slice(idx + 1).toLowerCase() : ''
}

function isImageFile(f: TransferFile): boolean {
  const ext = fileExt(f.name)
  return (f.mime_type || '').startsWith('image/') || ['png', 'jpg', 'jpeg', 'webp', 'gif', 'bmp'].includes(ext)
}

function fileBadge(f: TransferFile): { label: string; kind: 'apk' | 'img' | 'zip' | 'vid' | 'doc' } {
  const ext = fileExt(f.name)
  if (['apk', 'apks', 'xapk', 'apkm', 'ipa'].includes(ext)) return { label: ext.toUpperCase(), kind: 'apk' }
  if (isImageFile(f)) return { label: '图片', kind: 'img' }
  if (['zip', 'tar', 'gz', 'tgz', '7z', 'rar'].includes(ext)) return { label: '压缩包', kind: 'zip' }
  if (['mp4', 'mov', 'mkv', 'webm'].includes(ext)) return { label: '视频', kind: 'vid' }
  return { label: ext ? ext.toUpperCase().slice(0, 6) : '文件', kind: 'doc' }
}

function fileDownloadURL(f: TransferFile): string {
  return apiURL(`/api/connect/files/${encodeURIComponent(f.id)}/download`)
}

function openImagePreview(f: TransferFile) {
  previewImgUrl.value = fileDownloadURL(f)
  previewImgName.value = f.name
}

async function loadMessagesForGroup() {
  const gid = activeGroup.value?.id || 'personal'
  try {
    const res = await api<{ messages: ChatMessage[] }>(`/api/connect/messages?group_id=${encodeURIComponent(gid)}`)
    chatMessages.value = res.messages || []
  } catch {
    chatMessages.value = []
  }
}

async function loadClipboardForGroup() {
  const gid = activeGroup.value?.id || 'personal'
  try {
    const cl = await api<{ items: ClipboardItem[] }>(`/api/connect/clipboard?group_id=${encodeURIComponent(gid)}`)
    clipItems.value = cl.items || []
  } catch {
    clipItems.value = []
  }
  await loadMessagesForGroup()
}

async function loadAll() {
  try {
    const [st, fl] = await Promise.all([
      api<any>('/api/connect/status'),
      api<{ files: TransferFile[] }>('/api/connect/files'),
    ])
    connectStatus.value = st
    if (!selectedIP.value && st.lan_ips?.length) selectedIP.value = st.lan_ips[0]
    if (!st.groups?.some((g: DeviceGroup) => g.id === activeGroupId.value)) {
      activeGroupId.value = st.groups?.[0]?.id || 'personal'
    }
    files.value = fl.files || []
    await loadClipboardForGroup()
  } catch (e: any) {
    msg.error('加载失败: ' + e.message)
  }
}

watch(activeGroupId, () => {
  qrBust.value = Date.now()
  loadClipboardForGroup()
})

async function updateConfig(patch: Record<string, any>, toastText?: string) {
  if (busyConfig.value) return
  busyConfig.value = true
  try {
    const res = await api<any>('/api/connect/config', {
      method: 'POST',
      body: JSON.stringify(patch),
    })
    connectStatus.value = res.connect
    qrBust.value = Date.now()
    if (toastText) msg.success(toastText)
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    busyConfig.value = false
  }
}

async function toggleConnect(val: boolean) {
  if (busyToggle.value) return
  busyToggle.value = true
  try {
    const res = await api<any>('/api/connect/config', {
      method: 'POST',
      body: JSON.stringify({ enabled: val }),
    })
    connectStatus.value = res.connect
    qrBust.value = Date.now()
    msg.success(val ? `互联已开启 (:${res.connect?.port || 19095})` : '互联已关闭')
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    busyToggle.value = false
  }
}

function openHostRename() {
  hostNameDraft.value = connectStatus.value?.device_name || ''
  hostRenameOpen.value = true
}

async function saveHostRename() {
  const n = hostNameDraft.value.trim()
  if (!n) return msg.warning('请输入本机名称')
  await updateConfig({ device_name: n }, `本机名称已改为「${n}」`)
  hostRenameOpen.value = false
}

async function scanNearby() {
  if (discovering.value) return
  discovering.value = true
  try {
    const res = await api<{ nearby_peers: NearbyPeer[] }>('/api/connect/discover')
    if (connectStatus.value) {
      connectStatus.value = { ...connectStatus.value, nearby_peers: res.nearby_peers || [] }
    }
    msg.info(`扫描完成，发现 ${nearbyPeers.value.length} 台未入组设备`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    discovering.value = false
  }
}

async function createGroup() {
  const name = newGroupName.value.trim()
  const note = newGroupNote.value.trim()
  if (!name) return msg.warning('请输入分组名称')
  try {
    const res = await api<any>('/api/connect/groups', {
      method: 'POST',
      body: JSON.stringify({ name, note }),
    })
    connectStatus.value = res.connect
    if (res.group?.id) activeGroupId.value = res.group.id
    newGroupName.value = ''
    newGroupNote.value = ''
    createGroupOpen.value = false
    msg.success(`已创建分组「${name}」`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

function openEditGroupModal() {
  if (!activeGroup.value) return
  editGroupName.value = activeGroup.value.name
  editGroupNote.value = activeGroup.value.note || ''
  editGroupOpen.value = true
}

async function saveEditGroup() {
  if (!activeGroup.value) return
  const name = editGroupName.value.trim()
  if (!name) return msg.warning('分组名称不能为空')
  await patchGroup(activeGroup.value.id, { name, note: editGroupNote.value.trim() }, '分组信息已更新')
  editGroupOpen.value = false
}

function openMembersModal() {
  if (!activeGroup.value) return
  selectedMemberIds.value = devicesInGroup(activeGroup.value.id).map(d => d.id)
  membersModalOpen.value = true
}

async function saveGroupMembers() {
  if (!activeGroup.value || savingMembers.value) return
  savingMembers.value = true
  try {
    await patchGroup(activeGroup.value.id, { member_ids: selectedMemberIds.value }, `已更新「${activeGroup.value.name}」成员`)
    membersModalOpen.value = false
  } finally {
    savingMembers.value = false
  }
}

async function patchGroup(groupId: string, patch: Record<string, any>, toastText?: string) {
  try {
    const res = await api<any>(`/api/connect/groups/${encodeURIComponent(groupId)}`, {
      method: 'POST',
      body: JSON.stringify(patch),
    })
    connectStatus.value = res.connect
    qrBust.value = Date.now()
    if (toastText) msg.success(toastText)
    await loadClipboardForGroup()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function deleteGroup(g: DeviceGroup) {
  try {
    const res = await api<any>(`/api/connect/groups/${encodeURIComponent(g.id)}`, { method: 'DELETE' })
    connectStatus.value = res.connect
    activeGroupId.value = 'personal'
    msg.success(`已删除分组「${g.name}」`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function rotateGroupCode() {
  if (!activeGroup.value || rotating.value) return
  rotating.value = true
  try {
    await patchGroup(activeGroup.value.id, { rotate_code: true }, '验证码与二维码已刷新')
  } finally {
    rotating.value = false
  }
}

function openAuthPeerModal(p: NearbyPeer) {
  authPeer.value = p
  authPeerPin.value = ''
  authPeerGroupId.value = activeGroupId.value || 'personal'
  authPeerOpen.value = true
}

async function submitAuthPeer() {
  if (!authPeer.value) return
  if (!authPeerPin.value.trim()) return msg.warning('请输入对方设备显示的 6 位验证码')
  authingPeer.value = true
  try {
    const res = await api<any>('/api/connect/authorize-peer', {
      method: 'POST',
      body: JSON.stringify({
        ip: authPeer.value.ip,
        port: authPeer.value.port,
        peer_id: authPeer.value.id,
        name: authPeer.value.name,
        platform: authPeer.value.platform,
        pin: authPeerPin.value.trim(),
        group_id: authPeerGroupId.value,
      }),
    })
    connectStatus.value = res.connect
    activeGroupId.value = authPeerGroupId.value
    authPeerOpen.value = false
    msg.success(`已将「${authPeer.value.name}」授权加入分组`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    authingPeer.value = false
  }
}

function openSendToPeerModal(target: { name: string; ip: string; port: number; inGroup?: boolean }) {
  sendTarget.value = target
  sendFiles.value = []
  sendEncrypted.value = !target.inGroup
  sendPasscode.value = random6Digits()
  sendPeerOpen.value = true
}

function onPeerFilesPicked(list: FileList | null) {
  if (!list || list.length === 0) return
  sendFiles.value = [...sendFiles.value, ...Array.from(list)]
}

async function submitSendToPeer() {
  if (!sendTarget.value || sendFiles.value.length === 0 || sendingPeer.value) return
  if (sendEncrypted.value && !sendPasscode.value.trim()) {
    return msg.warning('加密传输需设置提取码')
  }
  sendingPeer.value = true
  try {
    const fd = new FormData()
    fd.append('target_ip', sendTarget.value.ip)
    fd.append('target_port', String(sendTarget.value.port || 19095))
    fd.append('encrypted', sendEncrypted.value ? 'true' : 'false')
    if (sendEncrypted.value) fd.append('passcode', sendPasscode.value.trim())
    for (const f of sendFiles.value) fd.append('files', f, f.name)

    const resp = await fetch(apiURL('/api/connect/send-peer'), { method: 'POST', body: fd })
    const data = await resp.json().catch(() => ({}))
    if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`)
    msg.success(`已发送 ${sendFiles.value.length} 个文件给 ${sendTarget.value.name}`)
    sendPeerOpen.value = false
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    sendingPeer.value = false
  }
}

async function copyText(text: string, label: string) {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    msg.success(`已复制${label}`)
  } catch {
    msg.error('复制失败')
  }
}

function openRename(dev: ConnectedDevice) {
  renameDevId.value = dev.id
  renameDraft.value = dev.name
  renameGroupId.value = dev.group_id || 'personal'
  renameOpen.value = true
}

async function saveRename() {
  if (!renameDraft.value.trim()) return msg.warning('请输入设备名称')
  savingRename.value = true
  try {
    let res = await api<any>(`/api/connect/devices/${encodeURIComponent(renameDevId.value)}/rename`, {
      method: 'POST',
      body: JSON.stringify({ name: renameDraft.value.trim() }),
    })
    res = await api<any>(`/api/connect/devices/${encodeURIComponent(renameDevId.value)}/move-group`, {
      method: 'POST',
      body: JSON.stringify({ group_id: renameGroupId.value }),
    })
    connectStatus.value = res.connect
    renameOpen.value = false
    msg.success('设备信息已更新')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingRename.value = false
  }
}

async function toggleDeviceAutoAccept(dev: ConnectedDevice, val: boolean) {
  try {
    const res = await api<any>(`/api/connect/devices/${encodeURIComponent(dev.id)}/auto-accept`, {
      method: 'POST',
      body: JSON.stringify({ auto_accept: val }),
    })
    connectStatus.value = res.connect
    msg.success(val ? `「${dev.name}」已设为静默接收` : `「${dev.name}」已恢复弹窗确认`)
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function removeDevice(dev: ConnectedDevice) {
  try {
    const res = await api<any>(`/api/connect/devices/${encodeURIComponent(dev.id)}`, { method: 'DELETE' })
    connectStatus.value = res.connect
    msg.success(`已移除：${dev.name}`)
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function captureThisDevice(dev: ConnectedDevice) {
  try {
    await api('/api/mitm/config', { method: 'POST', body: JSON.stringify({ enabled: true, allow_lan: true }) })
    emit('changed')
    emit('capture-device', { ip: dev.ip, name: dev.name })
  } catch (e: any) {
    msg.error('开启抓包失败: ' + e.message)
  }
}

async function sendClipboardText() {
  const txt = clipInput.value
  if (!txt.trim()) return
  sendingClip.value = true
  try {
    await api('/api/connect/clipboard', {
      method: 'POST',
      body: JSON.stringify({ group_id: activeGroupId.value, content: txt, write_host_os: false }),
    })
    clipInput.value = ''
    await loadClipboardForGroup()
    msg.success(`已发送到「${activeGroup.value?.name || '当前组'}」`)
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    sendingClip.value = false
  }
}

async function pushCurrentMacClipboard() {
  sendingClip.value = true
  try {
    await api('/api/connect/clipboard', {
      method: 'POST',
      body: JSON.stringify({ group_id: activeGroupId.value, from_host_os: true }),
    })
    await loadClipboardForGroup()
    msg.success('已推送本机剪切板')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    sendingClip.value = false
  }
}

async function writeClipToMac(it: ClipboardItem) {
  try {
    await api('/api/connect/clipboard', {
      method: 'POST',
      body: JSON.stringify({ group_id: it.group_id || activeGroupId.value, content: it.content, write_host_os: true }),
    })
    msg.success('已复制到本机剪切板')
  } catch {
    await copyText(it.content, '文本')
  }
}

async function clearClipboard() {
  try {
    await api(`/api/connect/clipboard?group_id=${encodeURIComponent(activeGroupId.value)}`, { method: 'DELETE' })
    clipItems.value = []
  } catch (e: any) {
    msg.error(e.message)
  }
}

async function sendChatMessage() {
  const txt = chatInput.value.trim()
  if (!txt || sendingChat.value) return
  sendingChat.value = true
  try {
    const syncClip = !!activeGroup.value?.clipboard_enabled
    await api('/api/connect/messages', {
      method: 'POST',
      body: JSON.stringify({
        group_id: activeGroupId.value,
        text: txt,
        sync_clipboard: syncClip,
      }),
    })
    chatInput.value = ''
    await loadMessagesForGroup()
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    sendingChat.value = false
  }
}

async function clearGroupMessages() {
  try {
    await api(`/api/connect/messages?group_id=${encodeURIComponent(activeGroupId.value)}`, { method: 'DELETE' })
    chatMessages.value = []
    msg.success('已清空本组消息记录')
  } catch (e: any) {
    msg.error(e.message)
  }
}

function quickImageURL(imageId?: string): string {
  if (!imageId) return ''
  return apiURL(`/api/connect/quick/images/${encodeURIComponent(imageId)}`)
}

function quickImageThumbURL(imageId?: string): string {
  if (!imageId) return ''
  return apiURL(`/api/connect/quick/images/${encodeURIComponent(imageId)}?thumb=1`)
}

function openChatImagePreview(m: ChatMessage) {
  if (!m.image_id) return
  previewImgUrl.value = quickImageURL(m.image_id)
  previewImgName.value = m.width && m.height ? `剪贴板图片 (${m.width}×${m.height})` : '剪贴板图片'
}

async function copyChatImage(m: ChatMessage) {
  if (!m.image_id) return
  const w = window as any
  if (w.go?.main?.App?.CopyQuickImage) {
    try {
      await w.go.main.App.CopyQuickImage(m.image_id)
      msg.success('已复制图片到本机剪切板')
      return
    } catch {}
  }
  try {
    const resp = await fetch(quickImageURL(m.image_id))
    const blob = await resp.blob()
    const ClipboardItemCtor = (window as any).ClipboardItem
    if (ClipboardItemCtor && navigator.clipboard?.write) {
      await navigator.clipboard.write([new ClipboardItemCtor({ [blob.type || 'image/png']: blob })])
      msg.success('已复制图片到本机剪切板')
      return
    }
  } catch {}
  msg.error('浏览器环境暂不支持直接写入图片，请点击预览右键复制')
}

async function copyBubbleText(text: string) {
  if (!text) return
  try {
    await api('/api/connect/quick/ignore-hash', {
      method: 'POST',
      body: JSON.stringify({ text }),
    }).catch(() => {})
    await navigator.clipboard.writeText(text)
    msg.success('已复制到本机剪切板')
  } catch {
    await copyText(text, '文本')
  }
}

function revealFileById(fileId: string) {
  if (!fileId) return
  api(`/api/connect/files/${encodeURIComponent(fileId)}/reveal`, { method: 'POST' }).catch((e: any) => msg.error(e.message))
}

async function uploadSelectedFiles(list: FileList | File[] | null) {
  if (!list || list.length === 0) return
  const arr = Array.from(list)
  uploading.value = true
  let okCount = 0
  for (let i = 0; i < arr.length; i++) {
    const f = arr[i]
    uploadHint.value = `上传 (${i + 1}/${arr.length}) ${f.name}`
    uploadPercent.value = 0
    uploadSpeed.value = ''
    const startMs = performance.now()
    try {
      await new Promise<void>((resolve, reject) => {
        const xhr = new XMLHttpRequest()
        xhr.open('POST', apiURL('/api/connect/files'))
        xhr.upload.onprogress = ev => {
          if (ev.lengthComputable && ev.total > 0) {
            uploadPercent.value = Math.min(99, Math.round((ev.loaded / ev.total) * 100))
            const sec = (performance.now() - startMs) / 1000
            if (sec > 0.15) uploadSpeed.value = fmtBytes(ev.loaded / sec) + '/s'
          }
        }
        xhr.onload = () => {
          if (xhr.status >= 200 && xhr.status < 300) {
            uploadPercent.value = 100
            resolve()
          } else {
            reject(new Error(`HTTP ${xhr.status}`))
          }
        }
        xhr.onerror = () => reject(new Error('网络异常'))
        const fd = new FormData()
        fd.append('file', f, f.name)
        xhr.send(fd)
      })
      okCount++
    } catch (e: any) {
      msg.error(`${f.name} 上传失败: ${e.message}`)
    }
  }
  uploading.value = false
  uploadHint.value = ''
  if (fileInputRef.value) fileInputRef.value.value = ''
  if (okCount > 0) {
    msg.success(`已存入互传池 (${okCount} 个)`)
    await loadAll()
  }
}

function onDropFiles(e: DragEvent) {
  dragging.value = false
  if (e.dataTransfer?.files?.length) uploadSelectedFiles(e.dataTransfer.files)
}

function onWindowPaste(e: ClipboardEvent) {
  const dt = e.clipboardData
  if (!dt || uploading.value) return
  const pastedFiles: File[] = []
  if (dt.files?.length) {
    for (const f of Array.from(dt.files)) pastedFiles.push(f)
  } else if (dt.items?.length) {
    for (const item of Array.from(dt.items)) {
      if (item.kind === 'file') {
        const f = item.getAsFile()
        if (f) pastedFiles.push(f)
      }
    }
  }
  if (pastedFiles.length === 0) return
  e.preventDefault()
  rightTab.value = 'files'
  const normalized = pastedFiles.map((f, idx) => {
    if (f.name && f.name !== 'image.png' && f.name !== 'blob') return f
    const ext = (f.type.split('/')[1] || 'png').replace('jpeg', 'jpg')
    const ts = new Date().toISOString().replace(/[-:T]/g, '').slice(0, 14)
    return new File([f], `paste_${ts}${idx > 0 ? '_' + idx : ''}.${ext}`, { type: f.type || 'image/png' })
  })
  uploadSelectedFiles(normalized)
}

async function revealFile(f: TransferFile) {
  try { await api(`/api/connect/files/${encodeURIComponent(f.id)}/reveal`, { method: 'POST' }) }
  catch (e: any) { msg.error(e.message) }
}

async function openSaveDir() {
  try { await api('/api/connect/files/open-dir', { method: 'POST' }) }
  catch (e: any) { msg.error(e.message) }
}

async function deleteFile(f: TransferFile) {
  try {
    await api(`/api/connect/files/${encodeURIComponent(f.id)}?disk=1`, { method: 'DELETE' })
    files.value = files.value.filter(x => x.id !== f.id)
  } catch (e: any) {
    msg.error(e.message)
  }
}

function fmtTime(ts: number): string {
  if (!ts) return '--'
  const ms = ts < 1e12 ? ts * 1000 : ts
  const d = new Date(ms)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function closeSSE() {
  if (es) {
    es.close()
    es = null
  }
}

function openSSE() {
  closeSSE()
  try {
    es = new EventSource(apiURL('/api/connect/events'))
    es.onmessage = ev => {
      try {
        const d = JSON.parse(ev.data)
        if (d.type === 'clipboard' && d.payload) {
          if (!d.payload.group_id || d.payload.group_id === activeGroupId.value) {
            clipItems.value = [d.payload, ...clipItems.value.filter(x => x.id !== d.payload.id)].slice(0, 50)
          }
        } else if (d.type === 'clipboard_cleared') {
          if (!d.payload?.group_id || d.payload.group_id === activeGroupId.value) clipItems.value = []
        } else if (d.type === 'message_added' && d.payload) {
          if (!d.payload.group_id || d.payload.group_id === activeGroupId.value) {
            chatMessages.value = [d.payload, ...chatMessages.value.filter(x => x.id !== d.payload.id)].slice(0, 200)
          }
        } else if (d.type === 'messages_cleared') {
          if (!d.payload?.group_id || d.payload.group_id === activeGroupId.value) chatMessages.value = []
        } else if (d.type === 'file_added' && d.payload) {
          files.value = [d.payload, ...files.value.filter(x => x.id !== d.payload.id)]
        } else if (d.type === 'file_deleted' && d.payload?.id) {
          files.value = files.value.filter(x => x.id !== d.payload.id)
        } else if ((d.type === 'device_updated' || d.type === 'status_changed') && d.payload) {
          connectStatus.value = d.payload
          emit('changed')
        }
      } catch {}
    }
  } catch {}
}

let viewActive = false
function onAppSuspend() {
  closeSSE()
}
function onAppResume() {
  if (!viewActive) return
  loadAll()
  openSSE()
}

onMounted(() => {
  viewActive = true
  loadAll()
  openSSE()
  window.addEventListener('paste', onWindowPaste)
  window.addEventListener('ferry:suspend', onAppSuspend)
  window.addEventListener('ferry:resume', onAppResume)
})
onActivated(() => {
  viewActive = true
  loadAll()
  openSSE()
  window.addEventListener('paste', onWindowPaste)
})
onDeactivated(() => {
  viewActive = false
  closeSSE()
  window.removeEventListener('paste', onWindowPaste)
})
onUnmounted(() => {
  viewActive = false
  window.removeEventListener('paste', onWindowPaste)
  window.removeEventListener('ferry:suspend', onAppSuspend)
  window.removeEventListener('ferry:resume', onAppResume)
  closeSSE()
})
</script>

<template>
  <div class="dev-shell" v-if="connectStatus">
    <!-- Top Compact Control Strip -->
    <div class="top-card">
      <div class="row-gap">
        <div class="tb-switch" :class="{ active: connectStatus.running }">
          <Wifi :size="14" />
          <span>互联 :{{ connectStatus.port }}</span>
          <NSwitch :value="!!connectStatus.enabled" :loading="busyToggle" size="small" @update:value="toggleConnect" />
        </div>

        <button class="host-pill" title="点击修改本机互联名称" @click="openHostRename">
          <Laptop :size="13" />
          <span>{{ connectStatus.device_name }}</span>
          <Pencil :size="11" class="muted" />
        </button>

        <div class="seg-group" title="控制附近设备能否发现你及发送文件">
          <button
            v-for="v in [{id:'nearby',lbl:'附近可见'},{id:'groups',lbl:'仅组内'},{id:'hidden',lbl:'隐身'}]"
            :key="v.id"
            class="seg-btn"
            :class="{ active: (connectStatus.visibility || 'nearby') === v.id }"
            @click="updateConfig({ visibility: v.id })"
          >{{ v.lbl }}</button>
        </div>

        <div class="seg-group" title="收到文件时的处理策略">
          <button
            v-for="m in [{id:'confirm',lbl:'弹窗确认'},{id:'auto_trusted',lbl:'信任静默'},{id:'auto_all',lbl:'全部静默'}]"
            :key="m.id"
            class="seg-btn"
            :class="{ active: (connectStatus.receive_mode || 'confirm') === m.id }"
            @click="updateConfig({ receive_mode: m.id })"
          >{{ m.lbl }}</button>
        </div>
      </div>

      <div class="row-gap">
        <NButton v-if="connectStatus.running" size="tiny" type="primary" secondary @click="qrModalOpen = true">
          <template #icon><QrCode :size="13" /></template>
          验证码 {{ formattedGroupPIN }}
        </NButton>
        <NButton size="tiny" secondary title="打开接收目录" @click="openSaveDir">
          <template #icon><FolderOpen :size="13" /></template>
        </NButton>
        <NButton size="tiny" quaternary title="刷新" @click="loadAll">
          <template #icon><RefreshCw :size="13" /></template>
        </NButton>
      </div>
    </div>

    <!-- Main 2-Column Workspace -->
    <div class="dev-grid">
      <!-- LEFT COLUMN: Device Groups + Nearby Peers -->
      <div class="col-stack">
        <!-- 1. Authorized Device Groups -->
        <div class="card">
          <div class="card-head">
            <div class="row-gap">
              <Users :size="15" />
              <div class="card-title">互联设备分组</div>
            </div>
            <NButton size="tiny" secondary @click="createGroupOpen = true">
              <template #icon><FolderPlus :size="12" /></template>
              新建组
            </NButton>
          </div>

          <!-- Group Pills -->
          <div class="group-tabs">
            <button
              v-for="g in groups"
              :key="g.id"
              class="grp-pill"
              :class="{ active: activeGroupId === g.id }"
              @click="activeGroupId = g.id"
            >
              <span>{{ g.name }}</span>
              <span class="grp-cnt mono">{{ g.online_count }}/{{ g.device_count }}</span>
            </button>
          </div>

          <!-- Active Group Note & Policy Strip -->
          <div v-if="activeGroup" class="grp-policy-box">
            <div v-if="activeGroup.note" class="grp-note">{{ activeGroup.note }}</div>
            <div class="grp-policy-bar">
              <div class="row-gap">
                <label class="mini-sw" title="开启后仅本组设备互通剪切板">
                  <span>剪切板</span>
                  <NSwitch
                    :value="activeGroup.clipboard_enabled"
                    size="small"
                    @update:value="v => patchGroup(activeGroup!.id, { clipboard_enabled: v }, v ? `已开启「${activeGroup!.name}」剪切板` : '已关闭组剪切板')"
                  />
                </label>
                <label v-if="activeGroup.is_personal" class="mini-sw" title="仅「我的设备」支持自动监听本机 Cmd+C">
                  <span>自动 Cmd+C</span>
                  <NSwitch
                    :value="activeGroup.auto_clipboard"
                    size="small"
                    @update:value="v => patchGroup(activeGroup!.id, { auto_clipboard: v }, v ? '已开启 Cmd+C 自动同步' : '已关闭自动同步')"
                  />
                </label>
                <label class="mini-sw" title="组内设备发来文件免弹窗自动保存">
                  <span>静默收件</span>
                  <NSwitch
                    :value="activeGroup.auto_accept_files"
                    size="small"
                    @update:value="v => patchGroup(activeGroup!.id, { auto_accept_files: v })"
                  />
                </label>
                <label class="mini-sw" title="允许本组设备拉取本机的代理订阅与分流规则">
                  <span>配置同步</span>
                  <NSwitch
                    :value="!!activeGroup.allow_config_sync"
                    size="small"
                    @update:value="v => patchGroup(activeGroup!.id, { allow_config_sync: v }, v ? '已允许本组同步配置' : '已关闭本组配置同步')"
                  />
                </label>
              </div>
              <div class="row-gap">
                <NButton size="tiny" secondary title="多对多勾选好友拉入或移出本组" @click="openMembersModal">
                  <template #icon><Users :size="12" /></template>
                  拉人
                </NButton>
                <NButton size="tiny" quaternary title="编辑分组名称与备注" @click="openEditGroupModal">
                  <template #icon><Pencil :size="12" /></template>
                </NButton>
                <NButton size="tiny" quaternary title="查看配对二维码与验证码" @click="qrModalOpen = true">
                  <template #icon><QrCode :size="12" /></template>
                </NButton>
                <NButton v-if="!activeGroup.is_personal" size="tiny" quaternary type="error" title="删除分组" @click="deleteGroup(activeGroup)">
                  <template #icon><Trash2 :size="12" /></template>
                </NButton>
              </div>
            </div>
          </div>

          <!-- Devices in Active Group -->
          <div v-if="activeGroup && devicesInGroup(activeGroup.id).length === 0" class="empty-inline">
            本组暂无设备，点右上角「验证码」扫码加入，或在下方附近设备授权入组。
          </div>
          <div v-else-if="activeGroup" class="device-list">
            <div v-for="dev in devicesInGroup(activeGroup.id)" :key="dev.id" class="device-row">
              <div class="dev-icon">
                <Smartphone v-if="dev.platform === 'iOS' || dev.platform === 'Android'" :size="15" />
                <Laptop v-else :size="15" />
                <span class="online-dot" :class="{ on: dev.online }"></span>
              </div>
              <div class="dev-info">
                <div class="dev-name-line">
                  <span class="dev-name">{{ dev.name }}</span>
                  <NTag size="tiny" :bordered="false" :type="dev.online ? 'success' : 'default'">{{ dev.platform }}</NTag>
                  <NTag v-if="(dev.group_names?.length || 0) > 1" size="tiny" :bordered="false" type="info" :title="(dev.group_names || []).join(' / ')">
                    {{ dev.group_names?.length }} 组
                  </NTag>
                </div>
                <div class="muted mono">{{ dev.ip }} · {{ fmtTime(dev.last_seen) }}</div>
              </div>
              <div class="dev-ops">
                <NTooltip trigger="hover">
                  <template #trigger>
                    <NButton
                      size="tiny"
                      :type="dev.auto_accept ? 'success' : 'default'"
                      quaternary
                      @click="toggleDeviceAutoAccept(dev, !dev.auto_accept)"
                    >
                      <template #icon><ShieldCheck :size="13" /></template>
                    </NButton>
                  </template>
                  {{ dev.auto_accept ? '已允许该设备静默收文件（点击取消）' : '设为静默接收该设备文件' }}
                </NTooltip>
                <NButton
                  v-if="dev.port"
                  size="tiny"
                  secondary
                  title="发送文件到此设备"
                  @click="openSendToPeerModal({ name: dev.name, ip: dev.ip, port: dev.port, inGroup: true })"
                >
                  <template #icon><Send :size="12" /></template>
                </NButton>
                <NButton
                  v-if="activeGroup.is_personal"
                  size="tiny"
                  type="primary"
                  secondary
                  title="聚焦抓包该设备流量"
                  @click="captureThisDevice(dev)"
                >
                  <template #icon><Bug :size="12" /></template>
                </NButton>
                <NButton size="tiny" quaternary title="改名 / 换组" @click="openRename(dev)">
                  <template #icon><Pencil :size="12" /></template>
                </NButton>
                <NButton size="tiny" quaternary type="error" title="移除设备" @click="removeDevice(dev)">
                  <template #icon><Trash2 :size="12" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </div>

        <!-- 2. Nearby Discovered Devices (Unpaired LAN Peers) -->
        <div class="card grow-card">
          <div class="card-head">
            <div class="row-gap">
              <Radar :size="15" />
              <div class="card-title">附近设备 ({{ nearbyPeers.length }})</div>
            </div>
            <NButton size="tiny" secondary :loading="discovering" @click="scanNearby">
              <template #icon><RefreshCw :size="12" /></template>
              扫描
            </NButton>
          </div>

          <div v-if="nearbyPeers.length === 0" class="empty-inline">
            未发现其他开启「附近可见」的 Ferry 设备。
          </div>
          <div v-else class="device-list">
            <div v-for="p in nearbyPeers" :key="p.id" class="device-row">
              <div class="dev-icon">
                <Smartphone v-if="p.platform === 'Android' || p.platform === 'iOS'" :size="15" />
                <Laptop v-else :size="15" />
                <span class="online-dot on"></span>
              </div>
              <div class="dev-info">
                <div class="dev-name-line">
                  <span class="dev-name">{{ p.name }}</span>
                  <NTag size="tiny" :bordered="false">{{ p.platform }}</NTag>
                </div>
                <div class="muted mono">{{ p.ip }}:{{ p.port }}</div>
              </div>
              <div class="dev-ops">
                <NButton size="tiny" secondary type="primary" @click="openSendToPeerModal({ name: p.name, ip: p.ip, port: p.port, inGroup: false })">
                  <template #icon><Send :size="12" /></template>
                  传文件
                </NButton>
                <NButton size="tiny" quaternary title="输对方验证码加入互联组" @click="openAuthPeerModal(p)">
                  <template #icon><UserPlus :size="13" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- RIGHT COLUMN: Unified Group Chat Stream + LAN File Pool -->
      <div class="card right-card">
        <input ref="fileInputRef" type="file" multiple style="display:none" @change="e => uploadSelectedFiles((e.target as HTMLInputElement).files)" />
        <div class="card-head">
          <div class="seg-group">
            <button class="seg-btn" :class="{ active: rightTab === 'chat' }" @click="rightTab = 'chat'">
              <MessageSquare :size="12" style="margin-right:4px;vertical-align:-2px" />
              {{ activeGroup?.name || '分组' }} · 消息流 ({{ chatMessages.length }})
            </button>
            <button class="seg-btn" :class="{ active: rightTab === 'files' }" @click="rightTab = 'files'">
              互传文件 ({{ files.length }})
            </button>
          </div>
          <div class="row-gap" v-if="rightTab === 'chat'">
            <NButton v-if="activeGroup?.clipboard_enabled" size="tiny" type="primary" secondary :loading="sendingClip" @click="pushCurrentMacClipboard">
              <template #icon><ClipboardCopy :size="12" /></template>
              推本机剪切板
            </NButton>
            <NButton size="tiny" quaternary type="error" :disabled="chatMessages.length === 0" @click="clearGroupMessages">
              清空
            </NButton>
          </div>
          <span v-else class="muted mono save-dir-hint" :title="connectStatus.save_dir">
            {{ connectStatus.save_dir }}
          </span>
        </div>

        <!-- TAB A: Unified Group Chat Message Stream (Clipboard Bubbles + Text + Temp File Cards) -->
        <template v-if="rightTab === 'chat'">
          <div class="scroll-list chat-stream">
            <div v-if="chatMessages.length === 0" class="empty-inline">
              「{{ activeGroup?.name || '当前分组' }}」暂无消息记录。发送文字、同步剪切板或收发文件都会以气泡形式留痕。
            </div>
            <div
              v-for="m in chatMessages"
              :key="m.id"
              class="chat-bubble"
              :class="{ self: m.sender_id === 'host' || m.sender_id === connectStatus.self_id, 'is-file': m.kind === 'file' }"
            >
              <div class="chat-meta">
                <div class="row-gap">
                  <span class="chat-sender">{{ m.sender_name || '设备' }}</span>
                  <NTag v-if="m.kind === 'clipboard'" size="tiny" :bordered="false" type="info">剪切板</NTag>
                  <NTag v-else-if="m.kind === 'image'" size="tiny" :bordered="false" type="warning">
                    图片{{ m.width && m.height ? ` ${m.width}×${m.height}` : '' }}
                  </NTag>
                  <NTag v-else-if="m.kind === 'file'" size="tiny" :bordered="false" type="success">
                    {{ m.file_batch?.encrypted ? '加密文件' : '临时文件' }}
                  </NTag>
                </div>
                <span class="muted mono">{{ fmtTime(m.created_at) }}</span>
              </div>

              <!-- File Metadata Card -->
              <div v-if="m.kind === 'file' && m.file_batch" class="chat-file-card">
                <div v-for="(fr, idx) in m.file_batch.files" :key="idx" class="chat-file-row">
                  <FileText :size="15" style="color: var(--native-accent); flex-shrink: 0" />
                  <div class="chat-file-info">
                    <div class="chat-file-name">{{ fr.name }}</div>
                    <div class="muted mono">
                      {{ fmtBytes(fr.size) }} ·
                      {{ m.file_batch.status === 'rejected' ? '已拒绝' : (fr.local_path && !fr.exists_on_disk ? '本地文件已清理' : (m.file_batch.status === 'downloaded' ? '已落盘' : '临时分享')) }}
                    </div>
                  </div>
                  <div class="row-gap" v-if="fr.file_id && fr.exists_on_disk">
                    <NButton size="tiny" quaternary title="在访达中显示" @click="revealFileById(fr.file_id)">
                      <template #icon><FolderOpen :size="12" /></template>
                    </NButton>
                  </div>
                </div>
              </div>

              <!-- Image Bubble -->
              <div v-else-if="m.kind === 'image' && m.image_id" class="chat-image-card">
                <div class="chat-image-wrap" title="点击查看大图" @click="openChatImagePreview(m)">
                  <img :src="quickImageThumbURL(m.image_id)" alt="图片消息" class="chat-image-thumb" loading="lazy" decoding="async" />
                </div>
                <div class="chat-image-bar">
                  <span v-if="m.ocr_text" class="chat-ocr-snippet" :title="m.ocr_text">OCR: {{ m.ocr_text.replace(/\s+/g, ' ').slice(0, 60) }}</span>
                  <span v-else class="muted">点击图片可放大预览</span>
                  <div class="row-gap">
                    <NButton v-if="m.ocr_text" size="tiny" quaternary @click="copyBubbleText(m.ocr_text || '')">
                      复制文字
                    </NButton>
                    <NButton size="tiny" secondary type="primary" @click="copyChatImage(m)">
                      <template #icon><Copy :size="11" /></template>
                      复制图片
                    </NButton>
                  </div>
                </div>
              </div>

              <!-- Clipboard / Text Bubble -->
              <div v-else class="chat-body" title="点击复制到本机剪切板" @click="copyBubbleText(m.text || '')">
                <span class="chat-text">{{ m.text }}</span>
                <Copy :size="12" class="muted clip-copy-ico" />
              </div>
            </div>
          </div>

          <!-- Unified Composer -->
          <div class="clip-compose">
            <NInput
              v-model:value="chatInput"
              type="textarea"
              :rows="2"
              :placeholder="activeGroup?.clipboard_enabled ? `发往「${activeGroup.name}」（同步写入组剪切板，Cmd+Enter 发送）` : `发消息到「${activeGroup?.name || ''}」（Cmd+Enter 发送）`"
              @keydown.meta.enter.prevent="sendChatMessage"
              @keydown.ctrl.enter.prevent="sendChatMessage"
            />
            <div class="compose-foot">
              <div class="row-gap">
                <NButton size="tiny" secondary title="上传文件到局域网互传池" @click="fileInputRef?.click()">
                  <template #icon><Paperclip :size="12" /></template>
                  传文件
                </NButton>
                <span class="muted">
                  {{ activeGroup?.auto_clipboard ? '已开启 Cmd+C 自动入流' : (activeGroup?.clipboard_enabled ? '组剪切板已开启' : '仅消息留痕（组剪切板未开）') }}
                </span>
              </div>
              <NButton size="tiny" type="primary" :loading="sendingChat" :disabled="!chatInput.trim()" @click="sendChatMessage">
                <template #icon><Send :size="12" /></template>
                发送
              </NButton>
            </div>
          </div>
        </template>

        <!-- TAB B: LAN Files Pool -->
        <template v-else>
          <div
            class="dropzone"
            :class="{ drag: dragging }"
            @dragover.prevent="dragging = true"
            @dragleave.prevent="dragging = false"
            @drop.prevent="onDropFiles"
            @click="fileInputRef?.click()"
          >
            <Upload :size="18" style="color: var(--native-accent)" />
            <div class="dz-title">{{ uploading ? uploadHint : '拖拽、点选或 Cmd+V 粘贴文件到互传池' }}</div>
            <div v-if="uploading" class="dz-progress">
              <NProgress type="line" :percentage="uploadPercent" :show-indicator="false" :height="5" />
              <span class="mono muted">{{ uploadPercent }}% {{ uploadSpeed }}</span>
            </div>
          </div>

          <div v-if="files.length > 3" class="file-search-row">
            <NInput v-model:value="fileFilter" size="tiny" clearable placeholder="搜索文件名或来源...">
              <template #prefix><Search :size="12" /></template>
            </NInput>
          </div>

          <div class="scroll-list">
            <div v-if="filteredFiles.length === 0" class="empty-inline">暂无文件记录。</div>
            <div v-for="f in filteredFiles" :key="f.id" class="file-row">
              <div v-if="isImageFile(f)" class="file-thumb" title="放大预览" @click="openImagePreview(f)">
                <img :src="fileDownloadURL(f)" :alt="f.name" loading="lazy" />
              </div>
              <div v-else class="file-ico" :class="fileBadge(f).kind">
                <Package v-if="fileBadge(f).kind === 'apk'" :size="15" />
                <FileArchive v-else-if="fileBadge(f).kind === 'zip'" :size="15" />
                <Film v-else-if="fileBadge(f).kind === 'vid'" :size="15" />
                <ImageIcon v-else-if="fileBadge(f).kind === 'img'" :size="15" />
                <FileText v-else :size="15" />
              </div>

              <div class="file-main">
                <div class="file-name" :title="f.name">{{ f.name }}</div>
                <div class="row-gap">
                  <NTag size="tiny" :bordered="false" :type="f.from_public ? 'warning' : (f.direction === 'received' ? 'success' : 'info')">
                    {{ f.from_public ? '非组内' : (f.direction === 'received' ? '收到' : '发出') }}
                  </NTag>
                  <NTag v-if="f.encrypted" size="tiny" :bordered="false" type="info">
                    <template #icon><Lock :size="10" /></template>已解密
                  </NTag>
                  <span class="muted mono">{{ fmtBytes(f.size) }}</span>
                  <span class="muted">· {{ f.from_device_name }} · {{ fmtTime(f.created_at) }}</span>
                </div>
              </div>
              <div class="row-gap">
                <NButton v-if="isImageFile(f)" size="tiny" quaternary title="预览" @click="openImagePreview(f)">
                  <template #icon><Eye :size="12" /></template>
                </NButton>
                <NButton size="tiny" quaternary title="在访达中定位" @click="revealFile(f)">
                  <template #icon><FolderOpen :size="12" /></template>
                </NButton>
                <NButton size="tiny" quaternary tag="a" :href="fileDownloadURL(f)" title="下载">
                  <template #icon><Download :size="12" /></template>
                </NButton>
                <NButton size="tiny" quaternary type="error" title="删除" @click="deleteFile(f)">
                  <template #icon><Trash2 :size="12" /></template>
                </NButton>
              </div>
            </div>
          </div>
        </template>
      </div>
    </div>

    <!-- Group QR & Invite Code Modal -->
    <NModal v-model:show="qrModalOpen" preset="card" :title="`加入「${activeGroup?.name || ''}」分组`" style="width: 420px; max-width: 92vw">
      <div v-if="connectStatus.running && activeGroup" class="pair-box">
        <div class="qr-frame">
          <img v-if="qrSrc" :src="qrSrc" alt="二维码" class="qr-img" />
        </div>
        <div class="pair-meta">
          <div class="muted">6 位群验证码</div>
          <div class="pin-code mono">{{ formattedGroupPIN }}</div>
          <div v-if="lanIPs.length > 1" class="ip-pills">
            <button v-for="ip in lanIPs" :key="ip" class="ip-pill mono" :class="{ active: activeIP === ip }" @click="selectedIP = ip; qrBust = Date.now()">{{ ip }}</button>
          </div>
          <div class="muted mono">{{ activeIP }}:{{ connectStatus.port }}</div>
          <div class="row-gap" style="margin-top:4px">
            <NButton size="tiny" secondary @click="copyText(activeGroup.invite_code, '验证码')">复制验证码</NButton>
            <NButton size="tiny" quaternary @click="copyText(activeGroupPairURL, '扫码链接')">复制链接</NButton>
            <NButton size="tiny" quaternary :loading="rotating" @click="rotateGroupCode">换码</NButton>
          </div>
        </div>
      </div>
    </NModal>

    <!-- Two-Phase Send Files to Peer Modal -->
    <NModal v-model:show="sendPeerOpen" preset="card" :title="`发送文件给「${sendTarget?.name || ''}」`" style="width: 440px; max-width: 92vw">
      <div class="col-stack">
        <div class="muted mono" v-if="sendTarget">目标：{{ sendTarget.ip }}:{{ sendTarget.port }}（对方确认后开始传输）</div>
        <input ref="peerFileInputRef" type="file" multiple style="display:none" @change="e => onPeerFilesPicked((e.target as HTMLInputElement).files)" />
        <NButton size="small" secondary @click="peerFileInputRef?.click()">
          <template #icon><Upload :size="13" /></template>
          选择文件（已选 {{ sendFiles.length }} 个）
        </NButton>
        <div v-if="sendFiles.length" class="mini-file-list">
          <div v-for="(f, i) in sendFiles" :key="i" class="mini-file-row">
            <span class="file-name">{{ f.name }}</span>
            <span class="muted mono">{{ fmtBytes(f.size) }}</span>
          </div>
        </div>
        <div class="enc-box">
          <div style="display:flex;align-items:center;justify-content:space-between">
            <span style="display:inline-flex;align-items:center;gap:6px;font-size:12.5px;font-weight:600">
              <Lock :size="13" /> AES-256 加密传输（需提取码）
            </span>
            <NSwitch v-model:value="sendEncrypted" size="small" />
          </div>
          <div v-if="sendEncrypted" class="row-gap" style="margin-top:8px">
            <NInput v-model:value="sendPasscode" size="small" placeholder="4-8 位提取码" style="flex:1" />
            <NButton size="small" secondary @click="copyText(sendPasscode, '提取码')">复制提取码</NButton>
          </div>
        </div>
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="sendPeerOpen = false">取消</NButton>
          <NButton size="small" type="primary" :disabled="sendFiles.length === 0" :loading="sendingPeer" @click="submitSendToPeer">
            {{ sendingPeer ? '等待对方确认并传输...' : '发送' }}
          </NButton>
        </div>
      </div>
    </NModal>

    <!-- Authorize Nearby Peer into Group Modal -->
    <NModal v-model:show="authPeerOpen" preset="card" :title="`授权「${authPeer?.name || ''}」加入分组`" style="width: 390px; max-width: 92vw">
      <div class="col-stack">
        <NSelect v-model:value="authPeerGroupId" size="small" :options="groupOptions" placeholder="选择目标分组" />
        <NInput v-model:value="authPeerPin" size="small" placeholder="输入对方屏幕上的 6 位验证码" @keyup.enter="submitAuthPeer" />
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="authPeerOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="authingPeer" @click="submitAuthPeer">验证并加入</NButton>
        </div>
      </div>
    </NModal>

    <!-- Host Rename Modal -->
    <NModal v-model:show="hostRenameOpen" preset="card" title="修改本机互联名称" style="width: 360px; max-width: 90vw">
      <div class="col-stack">
        <NInput v-model:value="hostNameDraft" placeholder="如：水舟的 MacBook" @keyup.enter="saveHostRename" />
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="hostRenameOpen = false">取消</NButton>
          <NButton size="small" type="primary" @click="saveHostRename">保存</NButton>
        </div>
      </div>
    </NModal>

    <!-- Create Group Modal (Name + Optional Note) -->
    <NModal v-model:show="createGroupOpen" preset="card" title="新建互联分组" style="width: 380px; max-width: 90vw">
      <div class="col-stack">
        <NInput v-model:value="newGroupName" placeholder="分组名称（如：测试机、工作组）" @keyup.enter="createGroup" />
        <NInput v-model:value="newGroupNote" placeholder="备注（可选，如：仅传安装包，不同步剪切板）" @keyup.enter="createGroup" />
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="createGroupOpen = false">取消</NButton>
          <NButton size="small" type="primary" @click="createGroup">创建</NButton>
        </div>
      </div>
    </NModal>

    <!-- Edit Group Name & Note Modal -->
    <NModal v-model:show="editGroupOpen" preset="card" title="编辑分组名称与备注" style="width: 380px; max-width: 90vw">
      <div class="col-stack">
        <NInput v-model:value="editGroupName" placeholder="分组名称" @keyup.enter="saveEditGroup" />
        <NInput v-model:value="editGroupNote" placeholder="备注（可选）" @keyup.enter="saveEditGroup" />
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="editGroupOpen = false">取消</NButton>
          <NButton size="small" type="primary" @click="saveEditGroup">保存</NButton>
        </div>
      </div>
    </NModal>

    <!-- Many-to-Many Group Members Modal -->
    <NModal v-model:show="membersModalOpen" preset="card" :title="`管理「${activeGroup?.name || ''}」成员（可多组并存）`" style="width: 420px; max-width: 92vw">
      <div class="col-stack">
        <div v-if="devices.length === 0" class="empty-inline">
          暂无已配对好友设备，请先扫码或输入验证码配对。
        </div>
        <NCheckboxGroup v-else v-model:value="selectedMemberIds">
          <div class="member-check-list">
            <label v-for="d in devices" :key="d.id" class="member-check-row">
              <NCheckbox :value="d.id" />
              <div class="dev-info">
                <div class="dev-name-line">
                  <span class="dev-name">{{ d.name }}</span>
                  <NTag size="tiny" :bordered="false" :type="d.online ? 'success' : 'default'">{{ d.platform }}</NTag>
                </div>
                <div class="muted mono">{{ d.ip }} · 当前在：{{ (d.group_names || [d.group_name || '我的设备']).join('、') }}</div>
              </div>
            </label>
          </div>
        </NCheckboxGroup>
        <div class="muted" style="font-size:11.5px">同一台设备可同时加入多个分组；移出成员后该组将自动轮换密钥。</div>
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="membersModalOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="savingMembers" @click="saveGroupMembers">保存成员</NButton>
        </div>
      </div>
    </NModal>

    <!-- Device Rename & Move Group Modal -->
    <NModal v-model:show="renameOpen" preset="card" title="编辑设备" style="width: 380px; max-width: 90vw">
      <div class="col-stack">
        <NInput v-model:value="renameDraft" placeholder="设备名称" @keyup.enter="saveRename" />
        <NSelect v-model:value="renameGroupId" size="small" :options="groupOptions" />
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <NButton size="small" quaternary @click="renameOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="savingRename" @click="saveRename">保存</NButton>
        </div>
      </div>
    </NModal>

    <!-- Image Lightbox Modal -->
    <NModal :show="!!previewImgUrl" preset="card" :title="previewImgName || '图片预览'" style="width: 720px; max-width: 92vw" @update:show="v => { if (!v) previewImgUrl = '' }">
      <div class="img-lightbox"><img v-if="previewImgUrl" :src="previewImgUrl" :alt="previewImgName" /></div>
    </NModal>
  </div>
</template>

<style scoped>
.dev-shell { display: flex; flex-direction: column; gap: 10px; height: 100%; min-height: 0; }
.top-card {
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px;
  padding: 8px 12px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
}
.row-gap { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.tb-switch {
  display: inline-flex; align-items: center; gap: 6px; padding: 3px 9px; border-radius: 7px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border); font-size: 12px; font-weight: 600;
}
.tb-switch.active { border-color: var(--native-accent); background: var(--native-accent-soft); }
.host-pill {
  display: inline-flex; align-items: center; gap: 5px; padding: 4px 9px; border-radius: 7px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  color: var(--native-text); font-size: 12px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.host-pill:hover { border-color: var(--native-accent); }

.dev-grid {
  display: grid; grid-template-columns: 390px minmax(0, 1fr); gap: 10px;
  flex: 1; min-height: 0;
}
@media (max-width: 960px) { .dev-grid { grid-template-columns: 1fr; } }
.col-stack { display: flex; flex-direction: column; gap: 10px; min-height: 0; }
.card {
  display: flex; flex-direction: column; gap: 9px; padding: 11px 13px; border-radius: 10px;
  background: var(--native-surface); border: 1px solid var(--native-border);
}
.grow-card, .right-card { flex: 1; min-height: 0; overflow: hidden; }
.card-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.card-title { font-size: 13px; font-weight: 700; }
.muted { font-size: 11.5px; color: var(--native-muted); }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }

.group-tabs { display: flex; flex-wrap: wrap; gap: 6px; }
.grp-pill {
  display: inline-flex; align-items: center; gap: 5px; padding: 4px 10px; border-radius: 7px;
  border: 1px solid var(--native-border); background: var(--native-surface-subtle);
  color: var(--native-text); font-size: 12px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.grp-pill.active { border-color: var(--native-accent); background: var(--native-accent-soft); color: var(--native-accent); }
.grp-cnt { font-size: 10.5px; opacity: 0.75; }

.grp-policy-bar {
  display: flex; align-items: center; justify-content: space-between; gap: 6px; flex-wrap: wrap;
  padding: 6px 8px; border-radius: 7px; background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.mini-sw { display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; color: var(--native-muted); }

.device-list { display: flex; flex-direction: column; gap: 6px; overflow-y: auto; max-height: 240px; }
.device-row {
  display: flex; align-items: center; gap: 8px; padding: 7px 9px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.dev-icon {
  position: relative; width: 30px; height: 30px; border-radius: 8px; flex-shrink: 0;
  display: flex; align-items: center; justify-content: center;
  background: var(--native-surface); border: 1px solid var(--native-border);
}
.online-dot {
  position: absolute; right: -2px; bottom: -2px; width: 8px; height: 8px;
  border-radius: 50%; background: #94a3b8; border: 2px solid var(--native-surface);
}
.online-dot.on { background: #22c55e; }
.dev-info { flex: 1; min-width: 0; }
.dev-name-line { display: flex; align-items: center; gap: 5px; }
.dev-name { font-size: 12.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dev-ops { display: flex; align-items: center; gap: 2px; flex-shrink: 0; }

.seg-group { display: inline-flex; gap: 2px; padding: 2px; border-radius: 7px; background: var(--native-surface-subtle); border: 1px solid var(--native-border); }
.seg-btn {
  border: none; background: transparent; color: var(--native-muted); border-radius: 5px;
  padding: 3px 9px; font-size: 11.5px; font-weight: 600; cursor: pointer; font-family: inherit;
}
.seg-btn.active { background: var(--native-accent); color: #fff; }

.clip-compose { display: flex; flex-direction: column; gap: 6px; }
.compose-foot { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.scroll-list { flex: 1; min-height: 0; overflow-y: auto; display: flex; flex-direction: column; gap: 6px; }
.clip-item {
  padding: 8px 10px; border-radius: 8px; cursor: pointer;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  transition: border-color 0.12s;
}
.clip-item:hover { border-color: var(--native-accent); }
.clip-body { font-size: 12.5px; line-height: 1.45; white-space: pre-wrap; word-break: break-word; max-height: 96px; overflow: hidden; }
.clip-meta { display: flex; align-items: center; justify-content: space-between; margin-top: 5px; }
.clip-copy-ico { opacity: 0.6; }

.dropzone {
  display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4px;
  padding: 13px 12px; border-radius: 9px; cursor: pointer;
  border: 1.5px dashed var(--native-border); background: var(--native-surface-subtle);
  transition: border-color 0.15s, background 0.15s;
}
.dropzone:hover, .dropzone.drag { border-color: var(--native-accent); background: var(--native-accent-soft); }
.dz-title { font-size: 12.5px; font-weight: 600; }
.dz-progress { width: 100%; max-width: 300px; display: flex; align-items: center; gap: 8px; }
.file-search-row { margin-top: -2px; }

.file-row {
  display: flex; align-items: center; gap: 9px; padding: 7px 9px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.file-thumb {
  width: 34px; height: 34px; border-radius: 7px; overflow: hidden; flex-shrink: 0; cursor: pointer;
  border: 1px solid var(--native-border); background: var(--native-surface);
}
.file-thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
.file-ico {
  width: 34px; height: 34px; border-radius: 7px; flex-shrink: 0;
  display: flex; align-items: center; justify-content: center;
  background: var(--native-surface); border: 1px solid var(--native-border); color: var(--native-accent);
}
.file-ico.apk { color: #16a34a; }
.file-ico.zip { color: #d97706; }
.file-ico.vid { color: #9333ea; }
.file-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.file-name { font-size: 12.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.empty-inline {
  padding: 14px 10px; text-align: center; font-size: 12px; color: var(--native-muted);
  border-radius: 8px; background: var(--native-surface-subtle);
}
.off-guide {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px;
  padding: 24px 16px; text-align: center;
}
.off-title { font-size: 13.5px; font-weight: 700; }

.pair-box { display: flex; gap: 14px; align-items: center; }
.qr-frame { width: 148px; height: 148px; flex-shrink: 0; border-radius: 10px; padding: 6px; background: #fff; border: 1px solid var(--native-border); }
.qr-img { width: 100%; height: 100%; display: block; }
.pair-meta { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 6px; }
.pin-code { font-size: 24px; font-weight: 800; letter-spacing: 2px; color: var(--native-accent); }
.ip-pills { display: flex; flex-wrap: wrap; gap: 4px; }
.ip-pill {
  padding: 2px 7px; border-radius: 5px; font-size: 11px; cursor: pointer;
  border: 1px solid var(--native-border); background: var(--native-surface-subtle); color: var(--native-muted);
}
.ip-pill.active { border-color: var(--native-accent); color: var(--native-accent); background: var(--native-accent-soft); }

.mini-file-list { max-height: 110px; overflow-y: auto; display: flex; flex-direction: column; gap: 4px; padding: 6px 8px; border-radius: 7px; background: var(--native-surface-subtle); }
.mini-file-row { display: flex; justify-content: space-between; gap: 8px; font-size: 12px; }
.enc-box { padding: 9px 10px; border-radius: 8px; background: var(--native-surface-subtle); border: 1px solid var(--native-border); }
.img-lightbox { display: flex; align-items: center; justify-content: center; max-height: 70vh; overflow: auto; }
.img-lightbox img { max-width: 100%; max-height: 68vh; border-radius: 8px; }

.grp-policy-box { display: flex; flex-direction: column; gap: 6px; }
.grp-note { font-size: 11.5px; color: var(--native-text-muted); padding: 0 2px; line-height: 1.4; word-break: break-word; }
.save-dir-hint { max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chat-stream { display: flex; flex-direction: column; gap: 8px; flex: 1; min-height: 0; overflow-y: auto; padding-right: 2px; }
.chat-bubble {
  display: flex; flex-direction: column; gap: 6px; padding: 9px 11px; border-radius: 10px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.chat-bubble.self { background: var(--native-accent-soft); border-color: color-mix(in srgb, var(--native-accent) 28%, var(--native-border)); }
.chat-meta { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 11.5px; }
.chat-sender { font-weight: 600; color: var(--native-text); }
.chat-body {
  display: flex; align-items: flex-end; justify-content: space-between; gap: 8px;
  cursor: pointer; font-size: 12.5px; line-height: 1.45; white-space: pre-wrap; word-break: break-word;
}
.chat-text { flex: 1; min-width: 0; }
.chat-image-card { display: flex; flex-direction: column; gap: 6px; }
.chat-image-wrap {
  border-radius: 8px; overflow: hidden; cursor: zoom-in; max-height: 220px;
  display: flex; align-items: center; justify-content: flex-start;
  background: var(--native-surface); border: 1px solid var(--native-border); padding: 4px;
}
.chat-image-thumb { max-width: 100%; max-height: 210px; object-fit: contain; border-radius: 5px; display: block; }
.chat-image-bar { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 11.5px; }
.chat-ocr-snippet {
  flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  color: var(--native-text-2); font-size: 11px;
}
.chat-file-card { display: flex; flex-direction: column; gap: 6px; }
.chat-file-row {
  display: flex; align-items: center; gap: 8px; padding: 7px 9px; border-radius: 8px;
  background: var(--native-surface); border: 1px solid var(--native-border);
}
.chat-file-info { flex: 1; min-width: 0; }
.chat-file-name { font-size: 12.5px; font-weight: 600; word-break: break-all; }
.member-check-list { display: flex; flex-direction: column; gap: 8px; max-height: 280px; overflow-y: auto; }
.member-check-row {
  display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border); cursor: pointer;
}
</style>
