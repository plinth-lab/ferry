<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from 'vue'
import { NButton, NInput, NInputNumber, NSwitch, NTag, NTooltip, useDialog, useMessage } from 'naive-ui'
import { ArrowUpCircle, Copy, ExternalLink, FolderOpen, HelpCircle, Pencil, Plus, RefreshCw, RotateCw, Save, Shield, Trash2, X } from 'lucide-vue-next'
import {
  api,
  applyDesktopUpdate,
  fmtBytes,
  getCloseToTray,
  type UpdateCheckResult,
  installTunService,
  isWailsRuntime,
  openExternalURL,
  setCloseToTray,
  uninstallTunService,
} from '../api/ferry'
import { refreshSharedStatus, sharedStatus } from '../store/status'

interface HostRow {
  host: string
  ip: string
}

const props = defineProps<{ highlightTun?: boolean }>()
const emit = defineEmits<{ (e: 'changed'): void; (e: 'open-devtools'): void }>()
const msg = useMessage()
const dialog = useDialog()
const status = sharedStatus

const tunServiceBusy = ref(false)
const tunToggleBusy = ref(false)
const sysProxyBusy = ref(false)
const autostartBusy = ref(false)
const allowLanBusy = ref(false)
const checkingUpdate = ref(false)
const updatingDaemon = ref(false)
const updatingDesktop = ref(false)
const restartingDaemon = ref(false)
const updateInfo = ref<UpdateCheckResult | null>(null)
const closeToTray = ref(true)
const inDesktop = isWailsRuntime()

// Tooltip wrap style (never overflows as a single ultra-wide line!)
const tipStyle = { maxWidth: '280px', lineHeight: '1.55', whiteSpace: 'normal' as const }

const editingPorts = ref(false)
const savingPorts = ref(false)
const draftMixedPort = ref(17890)
const draftHTTPPort = ref(0)
const draftSocksPort = ref(0)
const draftBypassText = ref('')

const editingHosts = ref(false)
const savingHosts = ref(false)
const hostRows = ref<HostRow[]>([])
const draftHostRows = ref<HostRow[]>([])

const bypassList = computed<string[]>(() => status.value?.settings?.sysproxy_bypass || [])

const sysProxySub = computed(() => {
  const st = status.value
  if (!st) return ''
  const owned = !!st.settings?.sysproxy_enabled
  const osOn = !!st.sysproxy?.enabled
  const detail = st.sysproxy?.detail || ''
  if (owned) {
    return `已由 Ferry 接管（${detail}）`
  }
  if (osOn && detail) {
    return `当前由其他程序占用（${detail}），Ferry 未接管`
  }
  return '当前未开启系统代理'
})

const shellCmd = computed(() => {
  const p = status.value?.settings?.mixed_port || 17890
  const hp = status.value?.settings?.http_port || p
  const sp = status.value?.settings?.socks_port || p
  const h = 'http:' + '//127.0.0.1:' + hp
  const s = 'socks5:' + '//127.0.0.1:' + sp
  return `export https_proxy=${h} http_proxy=${h} all_proxy=${s}`
})

function syncFromStatus(st: any) {
  if (!st) return
  const hmap: Record<string, string> = st.settings?.hosts || {}
  hostRows.value = Object.entries(hmap)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([host, ip]) => ({ host, ip }))
  if (!editingPorts.value) {
    syncPortsDraft()
  }
  if (!editingHosts.value) {
    draftHostRows.value = hostRows.value.map(r => ({ ...r }))
  }
}

watch(status, (st) => {
  syncFromStatus(st)
}, { immediate: true })

async function loadStatus() {
  try {
    const st = await refreshSharedStatus()
    syncFromStatus(st)
  } catch (e: any) {
    msg.error(e.message)
  }
}

function confirmAction(title: string, content: string, positiveText: string, onConfirm: () => Promise<void>) {
  dialog.info({
    title,
    content,
    positiveText,
    negativeText: '取消',
    maskClosable: true,
    onPositiveClick: () => {
      void onConfirm()
    },
  })
}

function syncPortsDraft() {
  const s = status.value?.settings
  draftMixedPort.value = s?.mixed_port || 17890
  draftHTTPPort.value = s?.http_port || 0
  draftSocksPort.value = s?.socks_port || 0
  draftBypassText.value = (s?.sysproxy_bypass || []).join(', ')
}

function startEditPorts() {
  syncPortsDraft()
  editingPorts.value = true
}

function cancelEditPorts() {
  editingPorts.value = false
  syncPortsDraft()
}

async function savePortsAndBypass() {
  savingPorts.value = true
  try {
    const bypass = draftBypassText.value.split(/[,\n]/).map(s => s.trim()).filter(Boolean)
    await api('/api/settings', {
      method: 'POST',
      body: JSON.stringify({
        mixed_port: draftMixedPort.value,
        http_port: draftHTTPPort.value || 0,
        socks_port: draftSocksPort.value || 0,
        sysproxy_bypass: bypass,
      }),
    })
    editingPorts.value = false
    msg.success('端口与绕过设置已保存并热重载')
    await loadStatus()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingPorts.value = false
  }
}

function startEditHosts() {
  draftHostRows.value = hostRows.value.length > 0
    ? hostRows.value.map(r => ({ ...r }))
    : [{ host: '', ip: '' }]
  editingHosts.value = true
}

function cancelEditHosts() {
  editingHosts.value = false
  draftHostRows.value = hostRows.value.map(r => ({ ...r }))
}

function addHostRow() {
  draftHostRows.value.push({ host: '', ip: '' })
}

function removeHostRow(idx: number) {
  draftHostRows.value.splice(idx, 1)
}

async function saveHosts() {
  savingHosts.value = true
  try {
    const parsed: Record<string, string> = {}
    for (const row of draftHostRows.value) {
      const h = row.host.trim()
      const ip = row.ip.trim()
      if (!h && !ip) continue
      if (!h || !ip) {
        msg.warning('请补全每一行的域名和目标 IP，或删除空行')
        return
      }
      parsed[h] = ip
    }
    const enableAfterSave = Object.keys(parsed).length > 0 ? true : !!status.value?.settings?.hosts_enabled
    await api('/api/settings', {
      method: 'POST',
      body: JSON.stringify({
        hosts_enabled: enableAfterSave,
        hosts: parsed,
      }),
    })
    editingHosts.value = false
    msg.success(`Hosts 已保存（${Object.keys(parsed).length} 条）并热重载`)
    await loadStatus()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
  } finally {
    savingHosts.value = false
  }
}

async function patchInstant(payload: Record<string, any>, tip: string) {
  try {
    await api('/api/settings', { method: 'POST', body: JSON.stringify(payload) })
    msg.success(tip)
    await loadStatus()
    emit('changed')
  } catch (e: any) {
    msg.error(e.message)
    await loadStatus()
  }
}

async function copyShellEnv() {
  try {
    await navigator.clipboard.writeText(shellCmd.value)
    msg.success('已复制终端代理命令')
  } catch {
    msg.error('复制失败')
  }
}

async function openDataDir() {
  if (status.value?.data_dir) {
    await openExternalURL('file://' + status.value.data_dir)
  }
}

async function updateCloseBehavior(toTray: boolean) {
  closeToTray.value = toTray
  try {
    await setCloseToTray(toTray)
    msg.success(toTray ? '关闭窗口时将最小化到顶部菜单栏托盘' : '关闭窗口时将直接退出面板（后台内核仍保持运行）')
  } catch (e: any) {
    msg.error(e.message || String(e))
  }
}

function onToggleSysProxy(val: boolean) {
  if (sysProxyBusy.value) return
  confirmAction(
    val ? '开启系统代理？' : '关闭系统代理？',
    val
      ? `将把 macOS 系统 HTTP/HTTPS/SOCKS 代理指向 Ferry (:${status.value?.settings?.mixed_port || 54121})，浏览器及桌面软件会按规则自动分流。`
      : '关闭后将清除 macOS 系统代理设置，未走 TUN 的浏览器与应用将直接联网。',
    val ? '确认开启' : '确认关闭',
    async () => {
      sysProxyBusy.value = true
      try {
        await api('/api/sysproxy', { method: 'POST', body: JSON.stringify({ enabled: val }) })
        msg.success(val ? '系统代理已开启' : '系统代理已关闭')
        await loadStatus()
        emit('changed')
      } catch (e: any) {
        msg.error(e.message)
      } finally {
        sysProxyBusy.value = false
      }
    }
  )
}

function onToggleAutostart(val: boolean) {
  if (autostartBusy.value) return
  confirmAction(
    val ? '开启开机自启？' : '关闭开机自启？',
    val
      ? '开机后后台 Ferry 代理内核会自动拉起，无需手动打开面板即可正常联网。'
      : '关闭后重启电脑不会自动启动 Ferry 后台内核，需手动启动后代理才能工作。',
    val ? '确认开启' : '确认关闭',
    async () => {
      autostartBusy.value = true
      try {
        await api('/api/autostart', { method: 'POST', body: JSON.stringify({ enabled: val }) })
        msg.success(val ? '已启用开机自启' : '已关闭开机自启')
        await loadStatus()
        emit('changed')
      } catch (e: any) {
        msg.error(e.message)
      } finally {
        autostartBusy.value = false
      }
    }
  )
}

function onToggleAllowLan(val: boolean) {
  if (allowLanBusy.value) return
  confirmAction(
    val ? '开启局域网连接 (Allow LAN)？' : '关闭局域网连接？',
    val
      ? `开启后将监听 0.0.0.0:${status.value?.settings?.mixed_port || 54121}，同 Wi-Fi 下的手机和其他设备可连接本机代理；公共 Wi-Fi 环境下建议关闭。`
      : '关闭后仅允许本机 127.0.0.1 访问代理端口，同局域网设备将无法再经本机代理。',
    val ? '确认开启' : '确认关闭',
    async () => {
      allowLanBusy.value = true
      try {
        await patchInstant({ allow_lan: val }, val ? '已开启局域网连接' : '已关闭局域网连接')
      } finally {
        allowLanBusy.value = false
      }
    }
  )
}

function onToggleTun(val: boolean) {
  if (tunToggleBusy.value) return
  confirmAction(
    val ? '开启 TUN 虚拟网卡模式？' : '关闭 TUN 虚拟网卡模式？',
    val
      ? '将创建系统虚拟网卡透明接管全机流量（终端、游戏、反重力等无需环境变量），已自动排除内网、Tailscale 与 *.localhost。'
      : '关闭后将撤销虚拟网卡，仅靠系统代理转发浏览器等应用的流量；系统服务权限会继续保留，随时可再一键开启。',
    val ? '确认开启' : '确认关闭',
    async () => {
      tunToggleBusy.value = true
      try {
        await api('/api/tun', { method: 'POST', body: JSON.stringify({ enabled: val }) })
        msg.success(val ? 'TUN 虚拟网卡已开启' : 'TUN 模式已关闭')
        await loadStatus()
        emit('changed')
      } catch (e: any) {
        msg.error(e.message)
      } finally {
        tunToggleBusy.value = false
      }
    }
  )
}

function onToggleTunService(val: boolean) {
  if (tunServiceBusy.value) return
  if (val) {
    confirmAction(
      '安装系统服务模式（解锁 TUN 权限）？',
      '将请求一次 macOS 管理员密码，把 Ferry 后台升级为系统级 LaunchDaemon 服务。授权一次后即可随时免密开关 TUN 虚拟网卡。',
      '继续授权',
      async () => {
        if (!inDesktop) {
          const cmd = `sudo ${status.value?.exec_path || '~/.local/ferry/bin/ferry'} service install --data-dir "${status.value?.data_dir || '~/.config/ferry'}"`
          try {
            await navigator.clipboard.writeText(cmd)
            msg.info('已复制授权命令到剪贴板，在终端粘贴执行一次即可永久解锁 TUN')
          } catch {
            msg.info(cmd)
          }
          return
        }
        tunServiceBusy.value = true
        try {
          const tip = await installTunService()
          msg.success(tip)
          await loadStatus()
          emit('changed')
        } catch (e: any) {
          const text = e?.message || String(e)
          if (text.includes('已取消')) msg.info(text)
          else msg.error(text)
        } finally {
          tunServiceBusy.value = false
        }
      }
    )
  } else {
    confirmAction(
      '撤销系统服务模式（退回普通用户态）？',
      '将请求一次 macOS 管理员密码，移除 root 级 LaunchDaemon 并切回普通用户 LaunchAgent。撤销后 TUN 虚拟网卡会被停用（普通系统代理不受影响）；若在密码框点击取消，当前服务与 TUN 状态将保持不变。',
      '确认撤销',
      async () => {
        if (!inDesktop) {
          const cmd = `sudo ${status.value?.exec_path || '~/.local/ferry/bin/ferry'} service uninstall --data-dir "${status.value?.data_dir || '~/.config/ferry'}"`
          try {
            await navigator.clipboard.writeText(cmd)
            msg.info('已复制卸载命令到剪贴板，请在终端执行')
          } catch {
            msg.info(cmd)
          }
          return
        }
        tunServiceBusy.value = true
        try {
          const tip = await uninstallTunService()
          await api('/api/tun', { method: 'POST', body: JSON.stringify({ enabled: false }) }).catch(() => {})
          msg.success(tip)
          await loadStatus()
          emit('changed')
        } catch (e: any) {
          const text = e?.message || String(e)
          if (text.includes('已取消')) msg.info(text)
          else msg.error(text)
        } finally {
          tunServiceBusy.value = false
        }
      }
    )
  }
}


async function checkUpdate() {
  checkingUpdate.value = true
  try {
    const res = await api<UpdateCheckResult>('/api/update/check')
    updateInfo.value = res
    if (res.no_release_yet) {
      msg.info(`GitHub (${res.repo}) 暂未发布 Release 版本`)
    } else if (res.has_update) {
      msg.success(`发现新版本 v${res.latest_version}`)
    } else {
      msg.success(`当前已是最新版本 v${res.current_version}`)
    }
  } catch (e: any) {
    msg.error('检查更新失败: ' + e.message)
  } finally {
    checkingUpdate.value = false
  }
}

async function waitDaemonBackOnline() {
  for (let i = 0; i < 20; i++) {
    await new Promise(r => setTimeout(r, 600))
    try {
      const st = await api<any>('/api/status')
      if (st && st.version) {
        status.value = st
        emit('changed')
        return true
      }
    } catch {}
  }
  return false
}

function onRestartDaemon() {
  if (restartingDaemon.value) return
  confirmAction(
    '重启后台内核（免 sudo）？',
    '将通过系统守护进程无感重启后台 Ferry 内核，期间系统代理配置与 TUN 管理员权限会自动保留，约 2 秒恢复。',
    '确认重启',
    async () => {
      restartingDaemon.value = true
      try {
        await api('/api/restart', { method: 'POST' })
        msg.info('正在重启后台内核，请稍候 2 秒...')
        const ok = await waitDaemonBackOnline()
        if (ok) msg.success('后台内核已重启就绪')
        else msg.warning('重启耗时较长，请稍后刷新查看')
      } catch (e: any) {
        msg.error(e.message)
      } finally {
        restartingDaemon.value = false
      }
    }
  )
}

function onApplyDaemonUpdate() {
  const asset = updateInfo.value?.daemon_asset
  if (!asset) return msg.warning('该 Release 未包含当前平台的内核包')
  confirmAction(
    `更新后台内核到 v${updateInfo.value?.latest_version}？`,
    `将经本机代理从 GitHub Releases 下载 ${asset.name}（${fmtBytes(asset.size)}），完成 SHA256 校验后原子替换并免 sudo 自动重启内核（无需重新输入管理员密码）。`,
    '立即更新内核',
    async () => {
      updatingDaemon.value = true
      try {
        await api('/api/update/apply', {
          method: 'POST',
          body: JSON.stringify({ url: asset.url, sha256: asset.sha256 || '' }),
        })
        msg.info('内核已替换，正在自动拉起新版本...')
        const ok = await waitDaemonBackOnline()
        if (ok) {
          msg.success(`后台内核已升级至 v${status.value?.version}`)
          await checkUpdate()
        }
      } catch (e: any) {
        msg.error('更新内核失败: ' + e.message)
      } finally {
        updatingDaemon.value = false
      }
    }
  )
}

function onApplyDesktopUpdate() {
  const asset = updateInfo.value?.desktop_asset
  if (!asset) return msg.warning('该 Release 未包含当前平台的桌面端安装包')
  confirmAction(
    `更新桌面端 Ferry.app 到 v${updateInfo.value?.latest_version}？`,
    `将下载 ${asset.name}（${fmtBytes(asset.size)}），完成 SHA256 校验、自动清除隔离标记并重启 Ferry.app（后台代理保持不断网）。`,
    '立即更新桌面端',
    async () => {
      updatingDesktop.value = true
      try {
        const tip = await applyDesktopUpdate(asset.url, asset.sha256 || '')
        msg.success(tip)
      } catch (e: any) {
        msg.error('更新桌面端失败: ' + (e?.message || String(e)))
      } finally {
        updatingDesktop.value = false
      }
    }
  )
}

onMounted(async () => {
  syncFromStatus(status.value)
  void loadStatus()
  if (inDesktop) {
    closeToTray.value = await getCloseToTray()
  }
})

onActivated(() => {
  syncFromStatus(status.value)
  void loadStatus()
})
</script>

<template>
  <div class="page-stack" v-if="status">
    <!-- 1. System & Network Switches -->
    <div class="card">
      <div class="card-head">
        <div class="card-title">系统与网络开关</div>
        <div class="row-gap">
          <NButton size="small" secondary @click="copyShellEnv">
            <template #icon><Copy :size="13" /></template>
            复制终端代理命令
          </NButton>
          <NButton size="small" quaternary @click="openDataDir">
            <template #icon><FolderOpen :size="13" /></template>
            打开配置目录
          </NButton>
        </div>
      </div>

      <div class="toggle-grid">
        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">系统代理</div>
            <div class="muted">{{ sysProxySub }}</div>
          </div>
          <NSwitch :value="!!status.settings?.sysproxy_enabled" :loading="sysProxyBusy" @update:value="onToggleSysProxy" />
        </div>

        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">开机自启</div>
            <div class="muted">{{ status.autostart?.detail || '--' }}</div>
          </div>
          <NSwitch :value="!!status.autostart?.enabled" :loading="autostartBusy" @update:value="onToggleAutostart" />
        </div>

        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">局域网连接（Allow LAN）</div>
            <div class="muted">允许局域网设备接入</div>
          </div>
          <NSwitch :value="!!status.settings?.allow_lan" :loading="allowLanBusy" @update:value="onToggleAllowLan" />
        </div>

        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">IPv6 代理支持</div>
            <div class="muted">需要双栈网络环境时开启</div>
          </div>
          <NSwitch :value="!!status.settings?.ipv6" @update:value="v => patchInstant({ ipv6: v }, v ? '已启用 IPv6' : '已关闭 IPv6')" />
        </div>

        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">Hosts 覆写</div>
            <div class="muted">优先使用下方自定义 Hosts</div>
          </div>
          <NSwitch :value="!!status.settings?.hosts_enabled" @update:value="v => patchInstant({ hosts_enabled: v }, v ? '已开启 Hosts 覆写' : '已关闭 Hosts 覆写')" />
        </div>

        <div class="toggle-tile" v-if="inDesktop">
          <div class="tile-body">
            <div class="tile-title">关闭窗口行为</div>
            <div class="muted">仅影响面板，内核后台常驻</div>
          </div>
          <div class="seg-group">
            <button class="seg-btn" :class="{ active: closeToTray }" @click="updateCloseBehavior(true)">缩到托盘</button>
            <button class="seg-btn" :class="{ active: !closeToTray }" @click="updateCloseBehavior(false)">直接退出</button>
          </div>
        </div>
      </div>

      <div class="shell-preview mono">{{ shellCmd }}</div>
    </div>

    <!-- 2. TUN Virtual Network Card -->
    <div id="ferry-tun-card" class="card" :class="{ 'tun-highlight': props.highlightTun }">
      <div v-if="props.highlightTun && !status.engine?.tun_privileged" class="tun-guide-banner">
        开启 TUN 虚拟网卡需要管理员权限：请先打开下方「系统服务模式（TUN 底层权限）」开关完成一次授权，之后即可随时免密一键开关 TUN。
      </div>

      <div class="card-head">
        <div class="row-gap">
          <Shield :size="15" />
          <div class="card-title">TUN 虚拟网卡</div>
          <NTag size="tiny" :bordered="false" :type="status.engine?.tun_privileged ? 'success' : 'warning'">
            {{ status.engine?.tun_privileged ? '服务模式已就绪' : '需先开启系统服务模式' }}
          </NTag>
        </div>
      </div>

      <div class="toggle-grid">
        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">
              <span>系统服务模式（TUN 底层权限）</span>
              <NTooltip trigger="hover" :style="tipStyle">
                <template #trigger><HelpCircle :size="13" class="help-ic" /></template>
                开启后将后台升级为管理员 LaunchDaemon 以解锁 TUN；关闭即撤销系统服务、退回普通用户态 LaunchAgent（点击后先弹出说明确认，取消密码授权不会影响当前状态）。
              </NTooltip>
            </div>
            <div class="muted">
              {{ status.engine?.tun_privileged ? '管理员服务已就绪' : '授权一次即可免密开关 TUN' }}
            </div>
          </div>
          <NSwitch :value="!!status.engine?.tun_privileged" :loading="tunServiceBusy" @update:value="onToggleTunService" />
        </div>

        <div class="toggle-tile">
          <div class="tile-body">
            <div class="tile-title">TUN 虚拟网卡开关</div>
            <div class="muted">
              {{ status.engine?.tun_privileged ? '全机透明代理（免配环境变量）' : '需先开启系统服务模式' }}
            </div>
          </div>
          <NSwitch
            :value="!!status.engine?.tun_active"
            :disabled="!status.engine?.tun_privileged"
            :loading="tunToggleBusy"
            @update:value="onToggleTun"
          />
        </div>
      </div>

      <div class="tun-bar">
        <div class="row-gap">
          <span class="lbl-tip">
            协议栈
            <NTooltip trigger="hover" :style="tipStyle">
              <template #trigger><HelpCircle :size="13" class="help-ic" /></template>
              mixed（推荐）：TCP 走系统栈更快，UDP 走 gVisor 更稳；gvisor：全用户态兼容性强但略费 CPU；system：全系统内核栈，个别环境下 UDP 易异常。日常保持 mixed 即可。
            </NTooltip>
            ：
          </span>
          <div class="seg-group">
            <button
              v-for="st in ['mixed', 'gvisor', 'system']"
              :key="st"
              class="seg-btn"
              :class="{ active: (status.settings?.tun_stack || 'mixed') === st }"
              @click="patchInstant({ tun_stack: st }, 'TUN 协议栈已切换为 ' + st)"
            >{{ st === 'mixed' ? 'mixed (推荐)' : st }}</button>
          </div>
        </div>
        <div class="row-gap">
          <span class="lbl-tip">
            严格路由 (Strict Route)
            <NTooltip trigger="hover" :style="tipStyle">
              <template #trigger><HelpCircle :size="13" class="help-ic" /></template>
              默认建议关闭。开启后会强制锁定全机所有连接走 TUN 防漏网，但在 macOS 上可能影响隔空投送、局域网设备或本地服务；仅在发现个别软件绕过 TUN 时开启。
            </NTooltip>
            ：
          </span>
          <NSwitch
            :value="!!status.settings?.tun_strict_route"
            size="small"
            @update:value="v => patchInstant({ tun_strict_route: v }, v ? '已开启 Strict Route' : '已关闭 Strict Route')"
          />
        </div>
      </div>
      <div class="muted" :title="(status.settings?.tun_exclude_routes || []).join(' / ')">
        已自动排除内网与 Tailscale 网段，保留 <span class="mono">/etc/hosts</span> 与 <span class="mono">*.local</span> 解析。
      </div>
    </div>

    <!-- 3. Ports & Bypass (Read-only by default) -->
    <div class="card">
      <div class="card-head">
        <div class="card-title">端口与系统代理绕过</div>
        <div class="row-gap">
          <template v-if="!editingPorts">
            <NButton size="small" secondary @click="startEditPorts">
              <template #icon><Pencil :size="13" /></template>
              编辑
            </NButton>
          </template>
          <template v-else>
            <NButton size="small" quaternary @click="cancelEditPorts" :disabled="savingPorts">
              <template #icon><X :size="13" /></template>
              取消
            </NButton>
            <NButton size="small" type="primary" :loading="savingPorts" @click="savePortsAndBypass">
              <template #icon><Save :size="13" /></template>
              保存并重载
            </NButton>
          </template>
        </div>
      </div>

      <template v-if="!editingPorts">
        <div class="port-grid">
          <div class="ro-tile">
            <div class="lbl">混合端口（HTTP + SOCKS5）</div>
            <div class="ro-val mono">:{{ status.settings?.mixed_port }}</div>
          </div>
          <div class="ro-tile">
            <div class="lbl">独立 HTTP 端口</div>
            <div class="ro-val mono" :class="{ muted: !status.settings?.http_port }">
              {{ status.settings?.http_port ? ':' + status.settings.http_port : '未启用' }}
            </div>
          </div>
          <div class="ro-tile">
            <div class="lbl">独立 SOCKS5 端口</div>
            <div class="ro-val mono" :class="{ muted: !status.settings?.socks_port }">
              {{ status.settings?.socks_port ? ':' + status.settings.socks_port : '未启用' }}
            </div>
          </div>
        </div>
        <div class="form-col">
          <div class="lbl">系统代理绕过列表（{{ bypassList.length }} 项）</div>
          <div class="chip-wrap">
            <NTag v-for="item in bypassList" :key="item" size="small" :bordered="false" class="mono">{{ item }}</NTag>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="port-grid">
          <div class="port-item">
            <label class="lbl">混合端口（HTTP + SOCKS5，推荐）</label>
            <NInputNumber v-model:value="draftMixedPort" size="small" :min="1024" :max="65535" :show-button="false" />
          </div>
          <div class="port-item">
            <label class="lbl">独立 HTTP 端口（0 = 不启用）</label>
            <NInputNumber v-model:value="draftHTTPPort" size="small" :min="0" :max="65535" :show-button="false" />
          </div>
          <div class="port-item">
            <label class="lbl">独立 SOCKS5 端口（0 = 不启用）</label>
            <NInputNumber v-model:value="draftSocksPort" size="small" :min="0" :max="65535" :show-button="false" />
          </div>
        </div>

        <div class="form-col">
          <label class="lbl">系统代理绕过列表（逗号或换行分隔）</label>
          <NInput v-model:value="draftBypassText" type="textarea" :rows="2" />
        </div>
      </template>
    </div>

    <!-- 4. Custom Hosts (Row-based, locked by default) -->
    <div class="card">
      <div class="card-head">
        <div class="row-gap">
          <div class="card-title">自定义 Hosts</div>
          <NTag size="tiny" :bordered="false" :type="status.settings?.hosts_enabled ? 'success' : 'default'">
            {{ status.settings?.hosts_enabled ? '已启用' : '未启用' }} · {{ hostRows.length }} 条
          </NTag>
        </div>
        <div class="row-gap">
          <template v-if="!editingHosts">
            <NButton size="small" quaternary @click="emit('open-devtools')">
              多环境切换 →
            </NButton>
            <NButton size="small" secondary @click="startEditHosts">
              <template #icon><Pencil :size="13" /></template>
              编辑
            </NButton>
          </template>
          <template v-else>
            <NButton size="small" secondary @click="addHostRow">
              <template #icon><Plus :size="13" /></template>
              添加一行
            </NButton>
            <NButton size="small" quaternary @click="cancelEditHosts" :disabled="savingHosts">
              <template #icon><X :size="13" /></template>
              取消
            </NButton>
            <NButton size="small" type="primary" :loading="savingHosts" @click="saveHosts">
              <template #icon><Save :size="13" /></template>
              保存 Hosts
            </NButton>
          </template>
        </div>
      </div>

      <template v-if="!editingHosts">
        <div v-if="hostRows.length === 0" class="empty-inline">
          暂无自定义 Hosts（系统 /etc/hosts 已自动生效）。
        </div>
        <div v-else class="host-list">
          <div v-for="row in hostRows" :key="row.host" class="host-ro-row mono">
            <span class="host-col">{{ row.host }}</span>
            <span class="muted">→</span>
            <span class="ip-col">{{ row.ip }}</span>
          </div>
        </div>
      </template>

      <template v-else>
        <div v-if="draftHostRows.length === 0" class="empty-inline">
          当前已清空，点击「保存 Hosts」生效，或点「添加一行」继续添加。
        </div>
        <div v-else class="host-edit-list">
          <div class="host-edit-head">
            <span>域名 / 匹配规则</span>
            <span>目标 IP</span>
            <span></span>
          </div>
          <div v-for="(row, idx) in draftHostRows" :key="idx" class="host-edit-row">
            <NInput v-model:value="row.host" size="small" placeholder="例如 api.dev.local 或 *.test.internal" />
            <NInput v-model:value="row.ip" size="small" placeholder="例如 127.0.0.1 或 192.168.31.10" />
            <NButton size="small" quaternary type="error" title="删除该行" @click="removeHostRow(idx)">
              <template #icon><Trash2 :size="14" /></template>
            </NButton>
          </div>
        </div>
      </template>
    </div>

    <!-- 5. Version, GitHub Releases Updater & Runtime Info -->
    <div class="card">
      <div class="card-head">
        <div class="row-gap">
          <div class="card-title">版本与运行环境</div>
          <NTag size="tiny" type="info" :bordered="false" class="mono">v{{ status.version }}</NTag>
        </div>
        <div class="row-gap">
          <NButton size="small" secondary :loading="restartingDaemon" @click="onRestartDaemon">
            <template #icon><RotateCw :size="13" /></template>
            重启内核（免 sudo）
          </NButton>
          <NButton size="small" type="primary" :loading="checkingUpdate" @click="checkUpdate">
            <template #icon><RefreshCw :size="13" /></template>
            检查更新
          </NButton>
        </div>
      </div>

      <div v-if="updateInfo" class="update-box" :class="{ available: updateInfo.has_update }">
        <div class="update-head">
          <div class="row-gap">
            <ArrowUpCircle v-if="updateInfo.has_update" :size="15" style="color: var(--native-accent)" />
            <span class="update-title">
              {{
                updateInfo.no_release_yet
                  ? `仓库 ${updateInfo.repo} 暂未发布首个 Release`
                  : updateInfo.has_update
                    ? `发现新版本 v${updateInfo.latest_version}（当前 v${updateInfo.current_version}）`
                    : `当前已是最新版本 v${updateInfo.current_version}`
              }}
            </span>
          </div>
          <div class="row-gap">
            <NButton v-if="updateInfo.release_url" size="tiny" quaternary @click="openExternalURL(updateInfo.release_url!)">
              <template #icon><ExternalLink :size="12" /></template>
              GitHub Release
            </NButton>
            <NButton
              v-if="updateInfo.has_update && updateInfo.daemon_asset"
              size="tiny"
              type="primary"
              :loading="updatingDaemon"
              @click="onApplyDaemonUpdate"
            >更新内核（免 sudo · {{ fmtBytes(updateInfo.daemon_asset.size) }}）</NButton>
            <NButton
              v-if="updateInfo.has_update && updateInfo.desktop_asset && inDesktop"
              size="tiny"
              secondary
              type="primary"
              :loading="updatingDesktop"
              @click="onApplyDesktopUpdate"
            >更新桌面端（{{ fmtBytes(updateInfo.desktop_asset.size) }}）</NButton>
          </div>
        </div>
        <div v-if="updateInfo.release_notes" class="update-notes">{{ updateInfo.release_notes }}</div>
      </div>

      <div class="tun-bar" style="margin-bottom: 4px">
        <div class="row-gap">
          <span class="lbl-tip">内核日志级别：</span>
          <div class="seg-group">
            <button
              v-for="lv in ['warning', 'error', 'info']"
              :key="lv"
              class="seg-btn"
              :class="{ active: (status.settings?.log_level || 'warning') === lv }"
              @click="patchInstant({ log_level: lv }, '日志级别已切换为 ' + lv)"
            >{{ lv === 'warning' ? 'warning (推荐)' : lv }}</button>
          </div>
        </div>
      </div>

      <div class="kv-grid mono">
        <div>Ferry 版本：v{{ status.version }}</div>
        <div>内核：Mihomo {{ status.engine?.core_version }}</div>
        <div>PID：{{ status.pid }}</div>
        <div>自动分流端口：:{{ status.settings?.mixed_port }}</div>
        <div>全部走代理端口：:{{ status.settings?.force_proxy_port }}</div>
        <div>MITM 抓包端口：:{{ status.mitm?.port }}</div>
        <div style="grid-column: 1 / -1">配置目录：{{ status.data_dir }}</div>
      </div>
    </div>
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
.card-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.card-title { font-weight: 700; font-size: 13.5px; }
.row-gap { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.toggle-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 10px; }
.toggle-tile {
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
  padding: 10px 12px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.tile-body { min-width: 0; flex: 1; }
.tile-title {
  display: inline-flex; align-items: center; gap: 5px;
  font-weight: 600; font-size: 13px; margin-bottom: 2px;
}
.shell-preview {
  padding: 8px 10px; border-radius: 7px; font-size: 11.5px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  color: var(--native-muted); word-break: break-all;
}
.tun-bar {
  display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px;
  padding: 9px 12px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.seg-group { display: inline-flex; gap: 3px; padding: 2px; border-radius: 7px; background: var(--native-surface); border: 1px solid var(--native-border); flex-shrink: 0; }
.seg-btn {
  border: none; background: transparent; color: var(--native-muted);
  border-radius: 5px; padding: 3px 9px; font-size: 11.5px; font-weight: 600; cursor: pointer; font-family: inherit;
  white-space: nowrap;
}
.seg-btn.active { background: var(--native-accent); color: #fff; }

.port-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; }
.port-item { display: flex; flex-direction: column; gap: 5px; }
.ro-tile {
  padding: 9px 12px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 4px;
}
.ro-val { font-size: 14px; font-weight: 700; }
.chip-wrap { display: flex; flex-wrap: wrap; gap: 6px; }
.form-col { display: flex; flex-direction: column; gap: 6px; }
.lbl { font-size: 12px; color: var(--native-muted); font-weight: 600; }
.muted { font-size: 11.5px; color: var(--native-muted); font-weight: 400; line-height: 1.45; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }

.empty-inline {
  padding: 14px 12px; border-radius: 8px; text-align: center; font-size: 12px;
  color: var(--native-muted); background: var(--native-surface-subtle); border: 1px dashed var(--native-border);
}
.host-list { display: flex; flex-direction: column; gap: 6px; }
.host-ro-row {
  display: flex; align-items: center; gap: 10px; padding: 7px 11px; border-radius: 7px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
}
.host-col { font-weight: 600; min-width: 200px; }
.ip-col { color: var(--native-accent); font-weight: 600; }

.host-edit-list { display: flex; flex-direction: column; gap: 8px; }
.host-edit-head {
  display: grid; grid-template-columns: 1.3fr 1fr 32px; gap: 8px;
  font-size: 11.5px; font-weight: 600; color: var(--native-muted); padding: 0 2px;
}
.host-edit-row {
  display: grid; grid-template-columns: 1.3fr 1fr 32px; gap: 8px; align-items: center;
}

.tun-highlight {
  border-color: var(--native-accent) !important;
  box-shadow: 0 0 0 2px var(--native-accent-soft);
}
.tun-guide-banner {
  padding: 8px 11px; border-radius: 7px; font-size: 12px; font-weight: 600;
  background: var(--native-accent-soft); color: var(--native-accent);
  border: 1px solid rgba(0, 122, 255, 0.25);
}
.lbl-tip { display: inline-flex; align-items: center; gap: 4px; font-size: 12px; color: var(--native-muted); font-weight: 600; }
.help-ic { opacity: 0.7; cursor: help; flex-shrink: 0; }
.help-ic:hover { opacity: 1; color: var(--native-accent); }
.update-box {
  padding: 10px 12px; border-radius: 8px;
  background: var(--native-surface-subtle); border: 1px solid var(--native-border);
  display: flex; flex-direction: column; gap: 7px;
}
.update-box.available {
  border-color: rgba(0, 122, 255, 0.45);
  background: var(--native-accent-soft);
}
.update-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.update-title { font-weight: 700; font-size: 12.5px; }
.update-notes { font-size: 11.5px; color: var(--native-muted); white-space: pre-wrap; line-height: 1.5; max-height: 120px; overflow-y: auto; }
.kv-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px 12px; color: var(--native-muted); }
</style>
