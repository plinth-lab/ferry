package connect

const mobileCompanionHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, viewport-fit=cover" />
  <title>Ferry 设备互联</title>
  <style>
    :root {
      --bg: #f4f6fa; --card: #ffffff; --sub: #f0f3f8; --border: rgba(15,23,42,0.1);
      --text: #0f172a; --muted: #64748b; --accent: #007aff; --ok: #16a34a; --warn: #d97706;
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: #0b1120; --card: #131c31; --sub: #1c2842; --border: rgba(255,255,255,0.1);
        --text: #f1f5f9; --muted: #94a3b8; --accent: #38bdf8; --ok: #4ade80; --warn: #fbbf24;
      }
    }
    * { box-sizing: border-box; -webkit-tap-highlight-color: transparent; }
    body {
      margin: 0; font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", sans-serif;
      background: var(--bg); color: var(--text); min-height: 100vh; padding-bottom: 76px;
    }
    .wrap { max-width: 640px; margin: 0 auto; padding: 14px; }
    .hdr {
      display: flex; align-items: center; justify-content: space-between; gap: 10px;
      padding: 12px 14px; border-radius: 14px; background: var(--card); border: 1px solid var(--border);
      margin-bottom: 12px;
    }
    .brand { display: flex; align-items: center; gap: 10px; }
    .logo {
      width: 34px; height: 34px; border-radius: 9px;
      background: linear-gradient(135deg, #0b1b3b, #0e4a8a 50%, #06b6d4);
      display: grid; place-items: center; color: #fff; font-weight: 800; font-size: 16px;
    }
    .title { font-weight: 700; font-size: 15px; }
    .sub { font-size: 12px; color: var(--muted); }
    .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ok); display: inline-block; margin-right: 5px; }
    .card {
      background: var(--card); border: 1px solid var(--border); border-radius: 14px;
      padding: 14px; margin-bottom: 12px;
    }
    .card h3 { margin: 0 0 8px; font-size: 14px; }
    .muted { font-size: 12.5px; color: var(--muted); line-height: 1.5; }
    .mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
    input, textarea {
      width: 100%; border-radius: 10px; border: 1px solid var(--border); background: var(--sub);
      color: var(--text); padding: 10px 12px; font-size: 14px; font-family: inherit; outline: none;
    }
    textarea { min-height: 92px; resize: vertical; }
    .btn {
      display: inline-flex; align-items: center; justify-content: center; gap: 6px;
      border: none; border-radius: 10px; padding: 10px 14px; font-size: 13.5px; font-weight: 600;
      cursor: pointer; background: var(--accent); color: #fff; text-decoration: none;
    }
    .btn.sec { background: var(--sub); color: var(--text); border: 1px solid var(--border); }
    .btn.sm { padding: 6px 10px; font-size: 12px; border-radius: 8px; }
    .btn.full { width: 100%; }
    .row { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
    .list { display: flex; flex-direction: column; gap: 8px; margin-top: 10px; }
    .item {
      padding: 10px 12px; border-radius: 10px; background: var(--sub); border: 1px solid var(--border);
      display: flex; flex-direction: column; gap: 6px;
    }
    .item-body { font-size: 13.5px; white-space: pre-wrap; word-break: break-all; max-height: 140px; overflow-y: auto; }
    .item-meta { display: flex; align-items: center; justify-content: space-between; font-size: 11.5px; color: var(--muted); gap: 8px; }
    .tabs {
      position: fixed; left: 0; right: 0; bottom: 0; z-index: 20;
      background: var(--card); border-top: 1px solid var(--border);
      display: grid; grid-template-columns: repeat(3, 1fr); padding: 6px 8px calc(6px + env(safe-area-inset-bottom));
    }
    .tab-btn {
      border: none; background: transparent; color: var(--muted); padding: 8px 4px;
      border-radius: 10px; font-size: 12.5px; font-weight: 600; cursor: pointer;
    }
    .tab-btn.active { color: var(--accent); background: rgba(0,122,255,0.1); }
    .kv {
      display: flex; align-items: center; justify-content: space-between; gap: 8px;
      padding: 9px 11px; border-radius: 10px; background: var(--sub); border: 1px solid var(--border);
      margin-top: 8px;
    }
    .progress {
      height: 6px; border-radius: 99px; background: var(--sub); overflow: hidden; margin-top: 8px; display: none;
    }
    .progress > div { height: 100%; width: 0%; background: var(--accent); transition: width 0.15s; }
    .toast {
      position: fixed; top: 14px; left: 50%; transform: translateX(-50%); z-index: 99;
      padding: 8px 14px; border-radius: 99px; background: #0f172a; color: #fff; font-size: 12.5px;
      box-shadow: 0 6px 20px rgba(0,0,0,0.22); opacity: 0; pointer-events: none; transition: opacity 0.2s;
    }
    .toast.show { opacity: 1; }
    .hidden { display: none !important; }
  </style>
</head>
<body>
  <div id="toast" class="toast"></div>
  <div class="wrap">
    <div class="hdr">
      <div class="brand">
        <div class="logo">F</div>
        <div>
          <div class="title" id="hostTitle">Ferry 设备互联</div>
          <div class="sub" id="connSub">连接中...</div>
        </div>
      </div>
      <span id="devPill" class="sub mono"></span>
    </div>

    <!-- Pairing View -->
    <div id="pairView" class="card hidden">
      <h3>配对到电脑端 Ferry</h3>
      <p class="muted">请输入电脑端「设备互联」显示的 6 位配对码，或直接用相机扫描电脑端二维码自动连接。</p>
      <div style="display:flex;flex-direction:column;gap:10px;margin-top:10px">
        <input id="pinInput" inputmode="numeric" maxlength="6" placeholder="6 位配对码，例如 541210" style="text-align:center;font-size:20px;letter-spacing:6px;font-weight:700" />
        <input id="nameInput" placeholder="设备名称（可选，如 我的 iPhone）" />
        <button class="btn full" onclick="submitPinPair()">连接设备</button>
      </div>
    </div>

    <!-- Main Companion Views -->
    <div id="mainView" class="hidden">
      <!-- Tab 1: Clipboard -->
      <section id="tabClip">
        <div class="card">
          <h3>发送到电脑剪切板</h3>
          <textarea id="clipInput" placeholder="在此粘贴文字、验证码、链接或日志，点击发送将直接写入电脑剪切板..."></textarea>
          <div class="row" style="margin-top:8px">
            <button class="btn sec sm" onclick="pasteFromPhone()">读取手机粘贴板</button>
            <button class="btn" onclick="sendClip()">发送到电脑</button>
          </div>
        </div>
        <div class="card">
          <div class="row">
            <h3 style="margin:0">共享剪切板历史</h3>
            <button class="btn sec sm" onclick="loadClipboard()">刷新</button>
          </div>
          <div id="clipList" class="list"></div>
        </div>
      </section>

      <!-- Tab 2: Files -->
      <section id="tabFiles" class="hidden">
        <div class="card">
          <h3>传文件到电脑</h3>
          <p class="muted" style="margin:0 0 10px">支持照片、视频、APK/IPA、日志等任意文件，局域网满速直传到电脑下载目录。</p>
          <input id="filePicker" type="file" multiple class="hidden" onchange="uploadFiles(this.files)" />
          <button class="btn full" onclick="document.getElementById('filePicker').click()">选择文件 / 相册发送到电脑</button>
          <div id="uploadProg" class="progress"><div id="uploadBar"></div></div>
          <div id="uploadStat" class="muted" style="margin-top:6px"></div>
        </div>
        <div class="card">
          <div class="row">
            <h3 style="margin:0">互联文件列表</h3>
            <button class="btn sec sm" onclick="loadFiles()">刷新</button>
          </div>
          <div id="fileList" class="list"></div>
        </div>
      </section>

      <!-- Tab 3: Proxy & Capture -->
      <section id="tabProxy" class="hidden">
        <div class="card">
          <h3>一键抓包与代理接入</h3>
          <p class="muted" style="margin:0">手机连同一 Wi-Fi，在手机 Wi-Fi 设置 → 配置代理 → 手动，填入下方地址即可：</p>
          <div class="kv">
            <div>
              <div style="font-weight:600;font-size:13px">HTTPS 抓包代理</div>
              <div id="mitmAddr" class="mono muted">--</div>
            </div>
            <button class="btn sm sec" onclick="copyField('mitmAddr')">复制</button>
          </div>
          <div class="kv">
            <div>
              <div style="font-weight:600;font-size:13px">常规分流代理</div>
              <div id="proxyAddr" class="mono muted">--</div>
            </div>
            <button class="btn sm sec" onclick="copyField('proxyAddr')">复制</button>
          </div>
          <div id="mitmHint" class="muted" style="margin-top:8px"></div>
        </div>

        <div class="card">
          <h3>安装 Ferry 根证书（HTTPS 抓包必备）</h3>
          <p class="muted" style="margin:0 0 10px">下载证书并在手机系统中信任后，电脑端「抓包与断点」即可查看此手机的 HTTPS 明文请求：</p>
          <a class="btn full" href="/ca.crt">下载 Ferry 根证书 (.crt)</a>
          <div class="muted" style="margin-top:10px">
            <b>iOS：</b>下载后前往「设置 → 已下载描述文件」安装，再进入「设置 → 通用 → 关于本机 → 证书信任设置」开启完全信任。<br/>
            <b>Android：</b>前往「设置 → 安全 → 加密与凭据 → 安装证书 → CA 证书」选择下载的 Ferry-Root-CA.crt。
          </div>
        </div>
      </section>
    </div>
  </div>

  <nav id="tabBar" class="tabs hidden">
    <button class="tab-btn active" data-tab="clip" onclick="switchTab('clip')">剪切板</button>
    <button class="tab-btn" data-tab="files" onclick="switchTab('files')">传文件</button>
    <button class="tab-btn" data-tab="proxy" onclick="switchTab('proxy')">抓包 / 代理</button>
  </nav>

  <script>
    let info = null;
    let es = null;
    function toast(text) {
      const el = document.getElementById('toast');
      el.textContent = text;
      el.classList.add('show');
      clearTimeout(el._t);
      el._t = setTimeout(() => el.classList.remove('show'), 2200);
    }
    function fmtBytes(n) {
      if (!n) return '0 B';
      const u = ['B','KB','MB','GB'];
      let i = 0; while (n >= 1024 && i < u.length-1) { n /= 1024; i++; }
      return (i === 0 ? n : n.toFixed(1)) + ' ' + u[i];
    }
    function esc(s) {
      return String(s || '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
    }
    async function copyStr(text, label) {
      try {
        await navigator.clipboard.writeText(text);
        toast('已复制' + (label || ''));
      } catch {
        const ta = document.createElement('textarea');
        ta.value = text; document.body.appendChild(ta); ta.select();
        document.execCommand('copy'); document.body.removeChild(ta);
        toast('已复制' + (label || ''));
      }
    }
    function copyField(id) {
      copyStr(document.getElementById(id).textContent.trim(), '');
    }
    function switchTab(t) {
      document.getElementById('tabClip').classList.toggle('hidden', t !== 'clip');
      document.getElementById('tabFiles').classList.toggle('hidden', t !== 'files');
      document.getElementById('tabProxy').classList.toggle('hidden', t !== 'proxy');
      document.querySelectorAll('.tab-btn').forEach(b => b.classList.toggle('active', b.dataset.tab === t));
    }
    async function boot() {
      const params = new URLSearchParams(location.search);
      const token = params.get('token');
      if (token) {
        const r = await fetch('/m/api/pair', {
          method: 'POST', headers: {'Content-Type':'application/json'},
          body: JSON.stringify({ token })
        });
        if (r.ok) {
          history.replaceState({}, '', '/');
          toast('扫码配对成功');
        }
      }
      const r = await fetch('/m/api/info');
      if (r.status === 401) {
        const pub = await fetch('/m/api/public').then(x => x.json()).catch(() => ({}));
        if (pub.host_name) document.getElementById('hostTitle').textContent = pub.host_name + ' · Ferry';
        document.getElementById('connSub').textContent = '等待配对';
        document.getElementById('pairView').classList.remove('hidden');
        return;
      }
      info = await r.json();
      enterMain();
    }
    async function submitPinPair() {
      const pin = document.getElementById('pinInput').value.trim();
      const name = document.getElementById('nameInput').value.trim();
      if (!pin) return toast('请输入 6 位配对码');
      const r = await fetch('/m/api/pair', {
        method: 'POST', headers: {'Content-Type':'application/json'},
        body: JSON.stringify({ pin, name })
      });
      const d = await r.json();
      if (!r.ok) return toast(d.error || '配对失败');
      toast('配对成功');
      const ir = await fetch('/m/api/info');
      info = await ir.json();
      enterMain();
    }
    function enterMain() {
      document.getElementById('pairView').classList.add('hidden');
      document.getElementById('mainView').classList.remove('hidden');
      document.getElementById('tabBar').classList.remove('hidden');
      document.getElementById('hostTitle').textContent = (info.host_name || 'Ferry') + ' · 已互联';
      document.getElementById('connSub').innerHTML = '<span class="dot"></span>在线 · ' + esc(info.host_ip);
      document.getElementById('devPill').textContent = info.device?.name || '';
      document.getElementById('mitmAddr').textContent = info.host_ip + ':' + info.mitm_port;
      document.getElementById('proxyAddr').textContent = info.host_ip + ':' + info.proxy_port;
      document.getElementById('mitmHint').textContent = info.mitm_running && info.mitm_allow_lan
        ? '电脑端抓包与手机接入均已开启，配置代理后即可实时查看此设备流量。'
        : '提示：请先在电脑端 Ferry「抓包与断点」开启抓包与「手机接入」开关（或点击设备卡上的「抓包此设备」一键开启）。';
      loadClipboard();
      loadFiles();
      startSSE();
    }
    async function pasteFromPhone() {
      try {
        const text = await navigator.clipboard.readText();
        if (text) document.getElementById('clipInput').value = text;
        else toast('手机剪切板为空');
      } catch {
        toast('浏览器限制自动读取，请长按输入框直接粘贴');
      }
    }
    async function sendClip() {
      const content = document.getElementById('clipInput').value;
      if (!content.trim()) return toast('请先输入或粘贴内容');
      const r = await fetch('/m/api/clipboard', {
        method: 'POST', headers: {'Content-Type':'application/json'},
        body: JSON.stringify({ content })
      });
      const d = await r.json();
      if (!r.ok) return toast(d.error || '发送失败');
      document.getElementById('clipInput').value = '';
      toast('已发送到电脑剪切板');
      loadClipboard();
    }
    async function loadClipboard() {
      const r = await fetch('/m/api/clipboard');
      if (!r.ok) return;
      const d = await r.json();
      const box = document.getElementById('clipList');
      const items = d.items || [];
      if (!items.length) {
        box.innerHTML = '<div class="muted" style="text-align:center;padding:18px 0">暂无共享剪切板记录</div>';
        return;
      }
      box.innerHTML = items.map(it =>
        '<div class="item">' +
          '<div class="item-body">' + esc(it.content) + '</div>' +
          '<div class="item-meta"><span>来自 ' + esc(it.from_device_name) + ' · ' + new Date(it.created_at).toLocaleTimeString() + '</span>' +
          '<button class="btn sec sm" data-copy="' + encodeURIComponent(it.content) + '" onclick="copyStr(decodeURIComponent(this.dataset.copy), \'内容\')">复制</button></div>' +
        '</div>'
      ).join('');
    }
    async function loadFiles() {
      const r = await fetch('/m/api/files');
      if (!r.ok) return;
      const d = await r.json();
      const box = document.getElementById('fileList');
      const files = d.files || [];
      if (!files.length) {
        box.innerHTML = '<div class="muted" style="text-align:center;padding:18px 0">暂无互联文件，可从电脑或手机互传</div>';
        return;
      }
      box.innerHTML = files.map(f =>
        '<div class="item">' +
          '<div class="row"><b style="word-break:break-all;font-size:13.5px">' + esc(f.name) + '</b><span class="muted mono">' + fmtBytes(f.size) + '</span></div>' +
          '<div class="item-meta"><span>来自 ' + esc(f.from_device_name) + '</span>' +
          '<a class="btn sm" href="/m/api/files/' + encodeURIComponent(f.id) + '/download">下载保存</a></div>' +
        '</div>'
      ).join('');
    }
    function uploadFiles(fileList) {
      const arr = Array.from(fileList || []);
      if (!arr.length) return;
      const prog = document.getElementById('uploadProg');
      const bar = document.getElementById('uploadBar');
      const stat = document.getElementById('uploadStat');
      let idx = 0;
      function next() {
        if (idx >= arr.length) {
          prog.style.display = 'none';
          stat.textContent = '';
          document.getElementById('filePicker').value = '';
          toast('全部文件已发送到电脑');
          loadFiles();
          return;
        }
        const f = arr[idx++];
        prog.style.display = 'block';
        bar.style.width = '0%';
        stat.textContent = '正在发送 (' + idx + '/' + arr.length + ')：' + f.name;
        const fd = new FormData();
        fd.append('file', f);
        const xhr = new XMLHttpRequest();
        xhr.open('POST', '/m/api/files');
        xhr.upload.onprogress = e => {
          if (e.lengthComputable) bar.style.width = Math.round(e.loaded * 100 / e.total) + '%';
        };
        xhr.onload = () => {
          if (xhr.status >= 200 && xhr.status < 300) next();
          else { toast('发送失败: ' + xhr.responseText); prog.style.display = 'none'; }
        };
        xhr.onerror = () => { toast('网络中断，发送失败'); prog.style.display = 'none'; };
        xhr.send(fd);
      }
      next();
    }
    function startSSE() {
      if (es) es.close();
      es = new EventSource('/m/api/events');
      es.onmessage = ev => {
        try {
          const m = JSON.parse(ev.data);
          if (m.type === 'clipboard' || m.type === 'clipboard_cleared') loadClipboard();
          else if (m.type === 'file_added' || m.type === 'file_deleted') loadFiles();
        } catch {}
      };
    }
    boot();
  </script>
</body>
</html>`
