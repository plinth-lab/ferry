const DEFAULT_UI_BASE = 'http://127.0.0.1:19090';
const DEFAULT_CONSOLE_URL = 'http://ferry.hub.localhost';

const MULTI_PART_TLDS = new Set([
  'co.uk', 'org.uk', 'ac.uk', 'co.jp', 'ne.jp', 'or.jp', 'com.cn', 'net.cn', 'org.cn', 'gov.cn',
  'com.hk', 'com.tw', 'com.sg', 'com.au', 'co.kr', 'com.br',
]);

const st = {
  uiBase: DEFAULT_UI_BASE,
  consoleUrl: DEFAULT_CONSOLE_URL,
  proxyMode: 'system',
  status: null,
  routing: null,
  tabId: null,
  exactHost: '',
  rootHost: '',
  match: null,
  failedDomains: [],
  failedTotal: 0,
};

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

function showToast(msg, isErr = false) {
  const el = document.getElementById('toast');
  el.textContent = msg;
  el.classList.toggle('err', isErr);
  el.classList.remove('hidden');
  clearTimeout(showToast._t);
  showToast._t = setTimeout(() => el.classList.add('hidden'), 2200);
}

async function lpFetch(path, opts = {}) {
  const res = await fetch(st.uiBase + path, {
    headers: { 'Content-Type': 'application/json', ...(opts.headers || {}) },
    ...opts,
  });
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!res.ok) throw new Error((data && data.error) || ('HTTP ' + res.status));
  return data;
}

function syncBackground() {
  if (st.tabId) {
    chrome.runtime.sendMessage({ type: 'syncTab', tabId: st.tabId }).catch?.(() => {});
  } else {
    chrome.runtime.sendMessage({ type: 'refreshBadge' }).catch?.(() => {});
  }
}

function renderModes() {
  const mode = st.proxyMode === 'proxy' ? 'auto' : st.proxyMode;
  document.querySelectorAll('.item[data-mode]').forEach((el) => {
    el.classList.toggle('active', el.dataset.mode === mode);
  });
}

function renderSite() {
  const sec = document.getElementById('siteSection');
  if (!st.exactHost) {
    sec.classList.add('hidden');
    return;
  }
  sec.classList.remove('hidden');
  document.getElementById('siteHost').textContent = st.rootHost;

  const dot = document.getElementById('siteDot');
  const stateEl = document.getElementById('siteState');
  const noteEl = document.getElementById('siteRuleNote');
  const clearBtn = document.getElementById('actClear');
  const mitmBtn = document.getElementById('actMitm');
  const mitmText = document.getElementById('actMitmText');

  const m = st.match;
  if (st.proxyMode === 'direct') {
    dot.className = 'dot dot-gray';
    stateEl.textContent = '直连 ▾';
    noteEl.textContent = 'Chrome 当前处于直接连接模式';
  } else if (st.proxyMode === 'force_proxy') {
    dot.className = 'dot dot-blue';
    stateEl.textContent = '代理 ▾';
    noteEl.textContent = 'Chrome 当前处于全部走代理模式';
  } else if (m) {
    const act = m.effective_action || 'direct';
    dot.className = 'dot ' + (act === 'proxy' ? 'dot-blue' : act === 'reject' ? 'dot-red' : 'dot-gray');
    stateEl.textContent = (act === 'proxy' ? '代理' : act === 'reject' ? '拦截' : '直连') + ' ▾';
    const node = m.effective_node && m.effective_node !== m.effective_target
      ? `${m.effective_target} → ${m.effective_node}`
      : (m.effective_target || 'DIRECT');
    noteEl.textContent = `命中：${m.effective_rule || '默认'} (${node})`;
  }

  clearBtn.classList.toggle('hidden', !(m && m.matched_rule));

  if (m?.mitm_decrypt_all) {
    mitmText.textContent = 'HTTPS 抓包：已全局解密';
    mitmBtn.disabled = true;
  } else if (m?.mitm_decrypted) {
    mitmText.textContent = '✓ 已在 HTTPS 抓包白名单（点击移出）';
    mitmBtn.disabled = false;
  } else {
    mitmText.textContent = '+ 加入 HTTPS 抓包白名单';
    mitmBtn.disabled = false;
  }
}

function renderFailedList() {
  const row = document.getElementById('failedRow');
  if (st.failedTotal > 0 && st.failedDomains.length > 0) {
    document.getElementById('failedLabel').textContent = `${st.failedTotal} 个资源未加载`;
    row.classList.remove('hidden');
  } else {
    row.classList.add('hidden');
  }

  const list = document.getElementById('failedList');
  list.innerHTML = st.failedDomains.map((d) => `
    <label class="fail-row">
      <input type="checkbox" class="fail-cb" value="${d.rootDomain}" checked />
      <span class="fail-cnt">${d.count}</span>
      <span class="fail-dom" title="${d.hosts.join(', ')} (${d.lastError})">*.${d.rootDomain}</span>
    </label>
  `).join('');
}

function showFailedView(open) {
  document.getElementById('menuView').classList.toggle('hidden', open);
  document.getElementById('failedView').classList.toggle('hidden', !open);
  document.body.classList.toggle('wide', open);
}

async function refreshMatch() {
  if (!st.exactHost) return;
  try {
    st.match = await lpFetch('/api/routing/match?host=' + encodeURIComponent(st.exactHost));
    renderSite();
    syncBackground();
  } catch {}
}

async function refreshAll() {
  const saved = await chrome.storage.local.get({
    uiBase: DEFAULT_UI_BASE,
    consoleUrl: DEFAULT_CONSOLE_URL,
    proxyMode: 'system',
  });
  st.uiBase = (saved.uiBase || DEFAULT_UI_BASE).replace(/\/+$/, '');
  st.consoleUrl = saved.consoleUrl || DEFAULT_CONSOLE_URL;
  st.proxyMode = saved.proxyMode === 'proxy' ? 'auto' : (saved.proxyMode || 'system');
  renderModes();

  const params = new URLSearchParams(location.search);
  const overrideHost = (params.get('host') || '').trim().toLowerCase();

  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  st.tabId = tab?.id || null;
  if (overrideHost) {
    st.exactHost = overrideHost;
    st.rootHost = extractRootDomain(overrideHost);
  } else if (tab?.url && /^https?:\/\//i.test(tab.url)) {
    try {
      st.exactHost = new URL(tab.url).hostname.toLowerCase();
      st.rootHost = extractRootDomain(st.exactHost);
    } catch {}
  }

  // Load failed resources for current tab
  if (st.tabId) {
    try {
      const f = await chrome.runtime.sendMessage({ type: 'getTabFailures', tabId: st.tabId });
      st.failedTotal = f?.totalCount || 0;
      st.failedDomains = f?.domains || [];
      renderFailedList();
    } catch {}
  }

  try {
    const [status, routing] = await Promise.all([lpFetch('/api/status'), lpFetch('/api/routing')]);
    st.status = status;
    st.routing = routing;
    document.getElementById('offlineBanner').classList.add('hidden');

    const sysPort = status.sysproxy?.enabled ? `:${status.sysproxy.port}` : '直连';
    document.getElementById('sysSub').textContent = sysPort;
    document.getElementById('mitmSub').textContent = `:${status.mitm?.port || 18888}`;
    document.getElementById('forceSub').textContent = `:${status.settings?.force_proxy_port || 17891}`;
    document.getElementById('autoSub').textContent = `:${status.settings?.mixed_port || 17890}`;

    const bps = status.mitm?.pending_breakpoints || 0;
    const bpRow = document.getElementById('bpRow');
    if (bps > 0) {
      document.getElementById('bpLabel').textContent = `${bps} 个断点待放行`;
      bpRow.classList.remove('hidden');
    } else {
      bpRow.classList.add('hidden');
    }

    const adOn = !!routing.adblock_enabled;
    document.getElementById('adblockDot').className = 'dot ' + (adOn ? 'dot-green' : 'dot-gray');
    const adPill = document.getElementById('adblockState');
    adPill.textContent = adOn ? '开' : '关';
    adPill.classList.toggle('on', adOn);

    await refreshMatch();
  } catch {
    document.getElementById('offlineBanner').classList.remove('hidden');
  }
}

async function selectMode(mode) {
  try {
    if (mode === 'mitm' && st.status && !st.status.mitm?.running) {
      await lpFetch('/api/mitm/config', { method: 'POST', body: JSON.stringify({ enabled: true }) });
    }
    const ports = {
      mixedPort: st.status?.settings?.mixed_port || 17890,
      forceProxyPort: st.status?.settings?.force_proxy_port || 17891,
      mitmPort: st.status?.mitm?.port || 18888,
    };
    const resp = await chrome.runtime.sendMessage({ type: 'setProxyMode', mode, ports });
    if (!resp?.ok) throw new Error(resp?.error || '切换失败');
    st.proxyMode = mode;
    renderModes();
    renderSite();
    showToast(
      mode === 'auto' ? '已切换：自动分流' :
      mode === 'force_proxy' ? '已切换：全部走代理' :
      mode === 'mitm' ? '已切换：MITM 抓包' :
      mode === 'direct' ? '已切换：直接连接' : '已切换：系统代理'
    );
  } catch (e) {
    showToast(e.message, true);
  }
}

async function applySiteRule(target) {
  if (!st.rootHost) return;
  try {
    await lpFetch('/api/routing/rules', {
      method: 'POST',
      body: JSON.stringify({
        enabled: true,
        type: 'DOMAIN-SUFFIX',
        value: st.rootHost,
        target,
        note: 'Chrome 伴侣添加',
      }),
    });
    showToast(`${st.rootHost} → ${target}`);
    await refreshMatch();
  } catch (e) {
    showToast(e.message, true);
  }
}

async function clearSiteRule() {
  const id = st.match?.matched_rule?.id;
  if (!id) return;
  try {
    await lpFetch('/api/routing/rules/' + encodeURIComponent(id), { method: 'DELETE' });
    showToast('已恢复默认规则');
    await refreshMatch();
  } catch (e) {
    showToast(e.message, true);
  }
}

async function toggleSiteMitm() {
  if (!st.rootHost) return;
  try {
    if (st.match?.mitm_decrypted) {
      await lpFetch('/api/mitm/allowlist/remove', { method: 'POST', body: JSON.stringify({ host: st.exactHost }) });
      showToast('已移出抓包白名单');
    } else {
      await lpFetch('/api/mitm/allowlist/add', { method: 'POST', body: JSON.stringify({ host: `*.${st.rootHost}` }) });
      showToast(`已加入白名单 *.${st.rootHost}`);
    }
    await refreshMatch();
  } catch (e) {
    showToast(e.message, true);
  }
}

async function toggleAdBlock() {
  const next = !(st.routing && st.routing.adblock_enabled);
  try {
    await lpFetch('/api/routing/config', { method: 'POST', body: JSON.stringify({ adblock_enabled: next }) });
    showToast(next ? '已开启广告拦截' : '已关闭广告拦截');
    await refreshAll();
  } catch (e) {
    showToast(e.message, true);
  }
}

async function applyBatchFailed() {
  const checked = Array.from(document.querySelectorAll('.fail-cb:checked')).map((cb) => cb.value);
  if (!checked.length) return showToast('请至少勾选一个域名', true);
  const target = document.getElementById('batchTarget').value;
  const rules = checked.map((dom) => ({
    enabled: true,
    type: 'DOMAIN-SUFFIX',
    value: dom,
    target,
    note: '未加载资源批量添加',
  }));
  try {
    await lpFetch('/api/routing/rules/batch', { method: 'POST', body: JSON.stringify({ rules }) });
    if (st.tabId) {
      await chrome.runtime.sendMessage({ type: 'clearTabFailures', tabId: st.tabId });
      chrome.tabs.reload(st.tabId);
    }
    showFailedView(false);
    showToast(`已添加 ${rules.length} 条规则并刷新页面`);
    await refreshAll();
  } catch (e) {
    showToast(e.message, true);
  }
}

document.querySelectorAll('.item[data-mode]').forEach((el) => {
  el.addEventListener('click', () => selectMode(el.dataset.mode));
});
document.getElementById('retryBtn').addEventListener('click', refreshAll);
document.getElementById('failedRow').addEventListener('click', () => showFailedView(true));
document.getElementById('backBtn').addEventListener('click', () => showFailedView(false));
document.getElementById('batchCancelBtn').addEventListener('click', () => showFailedView(false));
document.getElementById('batchApplyBtn').addEventListener('click', applyBatchFailed);
document.getElementById('bpRow').addEventListener('click', () => chrome.tabs.create({ url: st.consoleUrl }));
document.getElementById('consoleRow').addEventListener('click', () => chrome.tabs.create({ url: st.consoleUrl }));
document.getElementById('siteToggleRow').addEventListener('click', () => {
  document.getElementById('siteDrawer').classList.toggle('hidden');
});
document.getElementById('actProxy').addEventListener('click', () => applySiteRule('PROXY'));
document.getElementById('actDirect').addEventListener('click', () => applySiteRule('DIRECT'));
document.getElementById('actReject').addEventListener('click', () => applySiteRule('REJECT'));
document.getElementById('actClear').addEventListener('click', clearSiteRule);
document.getElementById('actMitm').addEventListener('click', toggleSiteMitm);
document.getElementById('adblockRow').addEventListener('click', toggleAdBlock);

refreshAll();
