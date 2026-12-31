const DEFAULT_UI_BASE = 'http://127.0.0.1:19090';
const DEFAULT_CONSOLE_URL = 'http://ferry.hub.localhost';
const BYPASS_LIST = ['127.0.0.1', 'localhost', '*.localhost', '::1', '<local>'];

const ICON_SETS = {
  proxy:   { 16: 'icons/proxy_16.png',   48: 'icons/proxy_48.png',   128: 'icons/proxy_128.png' },
  direct:  { 16: 'icons/direct_16.png',  48: 'icons/direct_48.png',  128: 'icons/direct_128.png' },
  mitm:    { 16: 'icons/mitm_16.png',    48: 'icons/mitm_48.png',    128: 'icons/mitm_128.png' },
  reject:  { 16: 'icons/reject_16.png',  48: 'icons/reject_48.png',  128: 'icons/reject_128.png' },
  offline: { 16: 'icons/offline_16.png', 48: 'icons/offline_48.png', 128: 'icons/offline_128.png' },
};

const MULTI_PART_TLDS = new Set([
  'co.uk', 'org.uk', 'ac.uk', 'co.jp', 'ne.jp', 'or.jp', 'com.cn', 'net.cn', 'org.cn', 'gov.cn',
  'com.hk', 'com.tw', 'com.sg', 'com.au', 'co.kr', 'com.br',
]);

const IGNORED_NET_ERRORS = new Set([
  'net::ERR_ABORTED',
  'net::ERR_BLOCKED_BY_CLIENT',
  'net::ERR_CACHE_MISS',
  'net::ERR_BLOCKED_BY_RESPONSE',
]);

// tabId -> Map<rootDomain, { rootDomain, count, hosts: Set<string>, lastError }>
const tabFailures = new Map();

function extractRootDomain(host) {
  if (!host || /^(\d{1,3}\.){3}\d{1,3}$/.test(host) || host.includes(':') || !host.includes('.')) {
    return host;
  }
  const parts = host.split('.');
  if (parts.length <= 2) return host;
  const last2 = parts.slice(-2).join('.');
  if (MULTI_PART_TLDS.has(last2) && parts.length >= 3) {
    return parts.slice(-3).join('.');
  }
  return last2;
}

function parseHttpHost(urlStr) {
  if (!urlStr || !/^https?:\/\//i.test(urlStr)) return '';
  try {
    return new URL(urlStr).hostname.toLowerCase();
  } catch {
    return '';
  }
}

function isLocalHost(host) {
  return (
    !host ||
    host === '127.0.0.1' ||
    host === 'localhost' ||
    host === '::1' ||
    host.endsWith('.localhost')
  );
}

function recordTabFailure(tabId, urlStr, errorStr) {
  if (typeof tabId !== 'number' || tabId < 0) return;
  if (IGNORED_NET_ERRORS.has(errorStr)) return;
  const host = parseHttpHost(urlStr);
  if (isLocalHost(host)) return;

  const root = extractRootDomain(host);
  let bucket = tabFailures.get(tabId);
  if (!bucket) {
    bucket = new Map();
    tabFailures.set(tabId, bucket);
  }
  let entry = bucket.get(root);
  if (!entry) {
    entry = { rootDomain: root, count: 0, hosts: new Set(), lastError: '' };
    bucket.set(root, entry);
  }
  entry.count += 1;
  entry.hosts.add(host);
  entry.lastError = errorStr || 'failed';
}

function getTabFailureSummary(tabId) {
  const bucket = tabFailures.get(tabId);
  if (!bucket || bucket.size === 0) {
    return { totalCount: 0, domains: [] };
  }
  let totalCount = 0;
  const domains = [];
  for (const item of bucket.values()) {
    totalCount += item.count;
    domains.push({
      rootDomain: item.rootDomain,
      count: item.count,
      hosts: Array.from(item.hosts),
      lastError: item.lastError,
    });
  }
  domains.sort((a, b) => b.count - a.count || a.rootDomain.localeCompare(b.rootDomain));
  return { totalCount, domains };
}

async function getConfig() {
  return chrome.storage.local.get({
    uiBase: DEFAULT_UI_BASE,
    consoleUrl: DEFAULT_CONSOLE_URL,
    proxyMode: 'system', // 'direct' | 'system' | 'mitm' | 'force_proxy' | 'auto'
  });
}

async function applyChromeProxy(mode, ports) {
  let config;
  if (mode === 'direct') {
    config = { mode: 'direct' };
  } else if (mode === 'auto' || mode === 'proxy') {
    // Support legacy 'proxy' alias as 'auto'
    mode = 'auto';
    const port = ports?.mixedPort || 17890;
    config = {
      mode: 'fixed_servers',
      rules: {
        singleProxy: { scheme: 'http', host: '127.0.0.1', port },
        bypassList: BYPASS_LIST,
      },
    };
  } else if (mode === 'force_proxy') {
    const port = ports?.forceProxyPort || 17891;
    config = {
      mode: 'fixed_servers',
      rules: {
        singleProxy: { scheme: 'http', host: '127.0.0.1', port },
        bypassList: BYPASS_LIST,
      },
    };
  } else if (mode === 'mitm') {
    const port = ports?.mitmPort || 18888;
    config = {
      mode: 'fixed_servers',
      rules: {
        singleProxy: { scheme: 'http', host: '127.0.0.1', port },
        bypassList: BYPASS_LIST,
      },
    };
  } else {
    mode = 'system';
    config = { mode: 'system' };
  }

  await chrome.proxy.settings.set({ value: config, scope: 'regular' });
  await chrome.storage.local.set({ proxyMode: mode });
}

async function fetchStatus(uiBase) {
  try {
    const res = await fetch(`${uiBase}/api/status`, { cache: 'no-store' });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

async function fetchMatch(uiBase, host) {
  try {
    const res = await fetch(`${uiBase}/api/routing/match?host=${encodeURIComponent(host)}`, { cache: 'no-store' });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

async function setActionVisual(tabId, { iconKey, badgeText, badgeColor, title }) {
  const path = ICON_SETS[iconKey] || ICON_SETS.offline;
  const target = typeof tabId === 'number' ? { tabId } : {};
  try {
    await chrome.action.setIcon({ ...target, path });
    await chrome.action.setBadgeText({ ...target, text: badgeText || '' });
    if (badgeColor && badgeText) {
      await chrome.action.setBadgeBackgroundColor({ ...target, color: badgeColor });
    }
    if (chrome.action.setBadgeTextColor && badgeText) {
      await chrome.action.setBadgeTextColor({ ...target, color: '#ffffff' });
    }
    if (title) {
      await chrome.action.setTitle({ ...target, title });
    }
  } catch {}
}

async function syncTabVisual(tab, preloadedStatus = undefined) {
  const { uiBase: rawBase, proxyMode: rawMode } = await getConfig();
  const proxyMode = rawMode === 'proxy' ? 'auto' : rawMode;
  const uiBase = (rawBase || DEFAULT_UI_BASE).replace(/\/+$/, '');
  const status = preloadedStatus === undefined ? await fetchStatus(uiBase) : preloadedStatus;
  const tabId = tab?.id;
  const host = parseHttpHost(tab?.url || '');
  const failInfo = typeof tabId === 'number' ? getTabFailureSummary(tabId) : { totalCount: 0, domains: [] };

  if (!status) {
    await setActionVisual(tabId, {
      iconKey: 'offline',
      badgeText: '',
      title: 'Ferry 未连接（请启动 ferry 服务）',
    });
    return { online: false, host, iconKey: 'offline', badgeText: '' };
  }

  const pendingBps = status?.mitm?.pending_breakpoints || 0;
  let iconKey = 'direct';
  let routeLine = '非网页标签';
  let match = null;

  if (proxyMode === 'mitm') {
    iconKey = 'mitm';
    routeLine = host ? `${host} → MITM 抓包 :${status.mitm?.port || 18888}` : 'MITM 抓包模式';
  } else if (proxyMode === 'force_proxy') {
    iconKey = isLocalHost(host) ? 'direct' : 'proxy';
    routeLine = isLocalHost(host)
      ? `${host || '本地页面'} → 本地直连`
      : `${host} → 全部走代理 (:${status.settings?.force_proxy_port || 17891})`;
  } else if (proxyMode === 'direct') {
    iconKey = 'direct';
    routeLine = host ? `${host} → 浏览器直接连接` : '浏览器直接连接';
  } else if (!host || isLocalHost(host)) {
    iconKey = 'direct';
    routeLine = host ? `${host} → 本地直连` : '浏览器内置页';
  } else {
    match = await fetchMatch(uiBase, host);
    const act = match?.effective_action || 'direct';
    iconKey = act === 'proxy' ? 'proxy' : act === 'reject' ? 'reject' : 'direct';
    const target = match?.effective_target || 'DIRECT';
    const node = match?.effective_node || target;
    const rule = match?.effective_rule || '';
    const desc = act === 'proxy'
      ? `走代理 (${target}${node && node !== target ? ' → ' + node : ''})`
      : act === 'reject'
        ? `已拦截 (${target})`
        : '直连';
    routeLine = `${host} → ${desc}${rule ? ' · ' + rule : ''}`;
  }

  // Pure numeric badge ONLY when breakpoints or failed resources exist (zero text letters!)
  let badgeText = '';
  let badgeColor = '';
  if (pendingBps > 0) {
    badgeText = String(pendingBps);
    badgeColor = '#dc2626';
  } else if (failInfo.totalCount > 0) {
    badgeText = failInfo.totalCount > 99 ? '99+' : String(failInfo.totalCount);
    badgeColor = '#d97706';
  }

  const modeLabel = {
    direct: '直接连接',
    system: '系统代理',
    mitm: 'MITM 抓包',
    force_proxy: '全部走代理',
    auto: '自动分流',
  }[proxyMode] || proxyMode;

  const extra = [];
  if (failInfo.totalCount > 0) extra.push(`${failInfo.totalCount} 个资源未加载`);
  if (pendingBps > 0) extra.push(`${pendingBps} 个断点等待放行`);
  const title = `Ferry [${modeLabel}]\n${routeLine}` + (extra.length ? '\n' + extra.join(' · ') : '');

  await setActionVisual(tabId, { iconKey, badgeText, badgeColor, title });
  return {
    online: true,
    host,
    iconKey,
    badgeText,
    failedCount: failInfo.totalCount,
    failedDomains: failInfo.domains,
    title,
    match,
  };
}

async function syncActiveTab() {
  const { uiBase: rawBase } = await getConfig();
  const uiBase = (rawBase || DEFAULT_UI_BASE).replace(/\/+$/, '');
  const status = await fetchStatus(uiBase);
  const tabs = await chrome.tabs.query({ active: true });
  if (!tabs.length) {
    await syncTabVisual(null, status);
    return null;
  }
  let first = null;
  for (const t of tabs) {
    const res = await syncTabVisual(t, status);
    if (!first) first = res;
  }
  return first;
}

// Clear per-tab failure list on top-level page navigation
chrome.webRequest.onBeforeRequest.addListener(
  (details) => {
    if (details.tabId >= 0 && details.type === 'main_frame') {
      tabFailures.delete(details.tabId);
    }
  },
  { urls: ['http://*/*', 'https://*/*'], types: ['main_frame'] }
);

// Track failed subresources/requests per tab (ZeroOmega-style "N个资源未加载")
chrome.webRequest.onErrorOccurred.addListener(
  (details) => {
    if (details.tabId < 0) return;
    recordTabFailure(details.tabId, details.url, details.error);
    chrome.tabs.get(details.tabId).then((tab) => {
      if (tab && tab.active) syncTabVisual(tab);
    }).catch(() => {});
  },
  { urls: ['http://*/*', 'https://*/*'] }
);

chrome.tabs.onRemoved.addListener((tabId) => {
  tabFailures.delete(tabId);
});

chrome.runtime.onInstalled.addListener(() => {
  chrome.alarms.create('lp-poll', { periodInMinutes: 0.5 });
  syncActiveTab();
});

chrome.runtime.onStartup.addListener(() => {
  chrome.alarms.create('lp-poll', { periodInMinutes: 0.5 });
  syncActiveTab();
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === 'lp-poll') syncActiveTab();
});

chrome.tabs.onActivated.addListener(async ({ tabId }) => {
  try {
    const tab = await chrome.tabs.get(tabId);
    await syncTabVisual(tab);
  } catch {}
});

chrome.tabs.onUpdated.addListener((tabId, changeInfo, tab) => {
  if (tab.active && (changeInfo.url || changeInfo.status === 'complete')) {
    syncTabVisual(tab);
  }
});

chrome.windows.onFocusChanged.addListener((windowId) => {
  if (windowId !== chrome.windows.WINDOW_ID_NONE) {
    syncActiveTab();
  }
});

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg?.type === 'setProxyMode') {
    applyChromeProxy(msg.mode, msg.ports)
      .then(() => syncActiveTab())
      .then((vis) => sendResponse({ ok: true, visual: vis }))
      .catch((err) => sendResponse({ ok: false, error: err.message }));
    return true;
  }
  if (msg?.type === 'refreshBadge') {
    syncActiveTab()
      .then((vis) => sendResponse({ ok: true, visual: vis }))
      .catch((err) => sendResponse({ ok: false, error: err.message }));
    return true;
  }
  if (msg?.type === 'syncTab' && msg.tabId) {
    chrome.tabs.get(msg.tabId)
      .then((tab) => syncTabVisual(tab))
      .then((vis) => sendResponse({ ok: true, visual: vis }))
      .catch((err) => sendResponse({ ok: false, error: err.message }));
    return true;
  }
  if (msg?.type === 'getTabFailures') {
    sendResponse(getTabFailureSummary(msg.tabId));
    return false;
  }
  if (msg?.type === 'clearTabFailures') {
    tabFailures.delete(msg.tabId);
    syncActiveTab().then(() => sendResponse({ ok: true }));
    return true;
  }
});
