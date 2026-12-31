export interface CustomGroup {
  id: string
  name: string
  type: 'select' | 'url-test' | 'fallback'
  enabled: boolean
  source_profile?: string
  filter?: string
  exclude?: string
  nodes?: string[]
  include_direct?: boolean
}

export interface NodeInfo {
  name: string
  original_name: string
  type: string
  profile_id: string
  profile_name: string
}

export interface ServicePreset {
  id: string
  name: string
  category: string
  desc: string
}

export interface RouteRule {
  id: string
  enabled: boolean
  type: 'DOMAIN-SUFFIX' | 'DOMAIN' | 'DOMAIN-KEYWORD' | 'GEOSITE' | 'GEOIP' | 'IP-CIDR' | 'IP-CIDR6'
  value: string
  target: string
  targets?: string[]
  strategy?: 'fallback' | 'url-test' | 'select'
  note?: string
}

export interface ProfileMeta {
  id: string
  name: string
  type: string
  url?: string
  file: string
  override_file?: string
  prefix?: string
  updated_at: number
  upload?: number
  download?: number
  total?: number
  expire?: number
  selected?: Record<string, string>
}

export interface MitmRule {
  id: string
  name: string
  enabled: boolean
  action: 'map_local' | 'rewrite' | 'breakpoint'
  method?: string
  url_pattern: string
  phase?: string
  mock_status?: number
  mock_body?: string
  delay_ms?: number
  replace_find?: string
  replace_with?: string
}

export interface FlowSummary {
  id: string
  seq: number
  started_at: number
  duration_ms: number
  client_ip?: string
  scheme: string
  method: string
  host: string
  path: string
  url: string
  status_code: number
  content_type?: string
  decrypted: boolean
  modified: boolean
  rule_action?: string
  rule_name?: string
  error?: string
  req_size: number
  resp_size: number
}

export interface FlowRecord extends FlowSummary {
  req_headers?: Record<string, string>
  req_body?: string
  req_truncated?: boolean
  resp_headers?: Record<string, string>
  resp_body?: string
  resp_truncated?: boolean
}

export interface PendingBreakpoint {
  id: string
  flow_id: string
  rule_name: string
  phase: string
  method: string
  url: string
  status_code?: number
  headers: Record<string, string>
  body: string
  created_at: number
  timeout_sec: number
}

const DEFAULT_DAEMON = 'http:' + '//127.0.0.1:19090'

function detectBasePath(): string {
  const m = location.pathname.match(/^(\/p\/[^/]+)/)
  return m ? m[1] : ''
}

export const isWailsRuntime = (): boolean => {
  const w = window as unknown as Record<string, unknown>
  return (
    location.protocol === 'wails:' ||
    location.hostname === 'wails.localhost' ||
    Boolean(w.go && (w.go as Record<string, unknown>).main)
  )
}

let cachedDaemonOrigin: string | null = null

export async function initApiOrigin(): Promise<string> {
  if (cachedDaemonOrigin !== null) return cachedDaemonOrigin
  if (isWailsRuntime()) {
    try {
      const w = window as unknown as { go?: { main?: { App?: { GetDaemonURL?: () => Promise<string> } } } }
      const url = await w.go?.main?.App?.GetDaemonURL?.()
      cachedDaemonOrigin = (url || DEFAULT_DAEMON).replace(/\/+$/, '')
    } catch {
      cachedDaemonOrigin = DEFAULT_DAEMON
    }
  } else {
    cachedDaemonOrigin = ''
  }
  return cachedDaemonOrigin
}

export function apiURL(path: string): string {
  if (cachedDaemonOrigin) {
    return `${cachedDaemonOrigin}${path}`
  }
  if (isWailsRuntime()) {
    return `${DEFAULT_DAEMON}${path}`
  }
  return `${detectBasePath()}${path}`
}

export function wsURL(path: string): string {
  if (cachedDaemonOrigin || isWailsRuntime()) {
    const base = (cachedDaemonOrigin || DEFAULT_DAEMON).replace(/^http/i, 'ws')
    return `${base}${path}`
  }
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${location.host}${detectBasePath()}${path}`
}

export async function api<T = any>(path: string, opts: RequestInit = {}): Promise<T> {
  const res = await fetch(apiURL(path), {
    headers: { 'Content-Type': 'application/json', ...(opts.headers || {}) },
    ...opts,
  })
  const text = await res.text()
  let data: any = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = text
  }
  if (!res.ok) {
    throw new Error((data && (data.error || data.message)) || `HTTP ${res.status}`)
  }
  return data as T
}

export async function openExternalURL(url: string): Promise<void> {
  const w = window as unknown as { go?: { main?: { App?: { OpenExternal?: (u: string) => Promise<void> } } } }
  if (w.go?.main?.App?.OpenExternal) {
    await w.go.main.App.OpenExternal(url)
    return
  }
  window.open(url, '_blank', 'noopener,noreferrer')
}

export function fmtBytes(n: number | undefined | null): string {
  const v = Number(n || 0)
  if (!isFinite(v) || v <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let cur = v
  while (cur >= 1024 && i < units.length - 1) {
    cur /= 1024
    i++
  }
  return `${cur >= 100 || i === 0 ? cur.toFixed(0) : cur.toFixed(1)} ${units[i]}`
}

export function fmtTime(ts: number | undefined): string {
  if (!ts) return '--'
  const ms = ts > 1e12 ? ts : ts * 1000
  const d = new Date(ms)
  return d.toLocaleString('zh-CN', { hour12: false })
}

export async function installTunService(): Promise<string> {
  const w = window as unknown as { go?: { main?: { App?: { InstallTunService?: () => Promise<string> } } } }
  if (w.go?.main?.App?.InstallTunService) {
    return await w.go.main.App.InstallTunService()
  }
  throw new Error('请在桌面端 Ferry.app 中点击授权，或在终端执行: sudo ~/.local/ferry/bin/ferry service install')
}

export async function uninstallTunService(): Promise<string> {
  const w = window as unknown as { go?: { main?: { App?: { UninstallTunService?: () => Promise<string> } } } }
  if (w.go?.main?.App?.UninstallTunService) {
    return await w.go.main.App.UninstallTunService()
  }
  throw new Error('请在桌面端 Ferry.app 中操作，或在终端执行: sudo ~/.local/ferry/bin/ferry service uninstall')
}

export async function getCloseToTray(): Promise<boolean> {
  const w = window as unknown as { go?: { main?: { App?: { GetCloseToTray?: () => Promise<boolean> } } } }
  if (w.go?.main?.App?.GetCloseToTray) {
    return await w.go.main.App.GetCloseToTray()
  }
  return true
}

export async function setCloseToTray(val: boolean): Promise<void> {
  const w = window as unknown as { go?: { main?: { App?: { SetCloseToTray?: (v: boolean) => Promise<void> } } } }
  if (w.go?.main?.App?.SetCloseToTray) {
    await w.go.main.App.SetCloseToTray(val)
  }
}

export interface UpdateAsset {
  name: string
  url: string
  size: number
  sha256?: string
}

export interface UpdateCheckResult {
  repo: string
  current_version: string
  latest_version: string
  has_update: boolean
  no_release_yet?: boolean
  release_url?: string
  published_at?: string
  release_notes?: string
  daemon_asset?: UpdateAsset
  desktop_asset?: UpdateAsset
}

export async function applyDesktopUpdate(url: string, sha256 = ''): Promise<string> {
  const w = window as unknown as {
    go?: { main?: { App?: { ApplyDesktopUpdate?: (u: string, s: string) => Promise<string> } } }
  }
  if (w.go?.main?.App?.ApplyDesktopUpdate) {
    return await w.go.main.App.ApplyDesktopUpdate(url, sha256)
  }
  throw new Error('请在桌面端 Ferry.app 内点击更新桌面壳，或使用 curl 安装脚本更新')
}

export async function checkCATrusted(): Promise<boolean> {
  const w = window as unknown as { go?: { main?: { App?: { CheckCATrusted?: () => Promise<boolean> } } } }
  if (w.go?.main?.App?.CheckCATrusted) {
    return await w.go.main.App.CheckCATrusted()
  }
  return false
}

export async function trustRootCA(): Promise<string> {
  const w = window as unknown as { go?: { main?: { App?: { TrustRootCA?: () => Promise<string> } } } }
  if (w.go?.main?.App?.TrustRootCA) {
    return await w.go.main.App.TrustRootCA()
  }
  throw new Error('请在桌面端 Ferry.app 内点击信任，或打开根证书引导页手动安装')
}
