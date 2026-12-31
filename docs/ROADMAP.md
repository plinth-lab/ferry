# Ferry 产品路线图（全端网络代理、互联与效率摆渡平台）

定位：纯 Go 轻量核心 + 原生多端体验（macOS / Windows / Android / iOS），统一承接 **代理分流、广告拦截、AI MCP 操控、按需抓包、局域网互传、跨端剪切板、内网穿透** 与 **移动端实用工具**。

核心架构原则：**进程与故障半径硬隔离**——代理内核（`ferry`）独立常驻，确保 7×24 稳定不掉网；桌面 UI、剪切板悬浮窗、文件传输与移动端 UI 故障绝不拖垮网络连接。

---

## 阶段 1：核心底座、AI MCP 与桌面客户端（当前落地）

- [x] **代理分流与广告拦截内核**：内嵌 Mihomo（`with_gvisor`），支持三档分流策略（`名单代理 · 默认直连` / `大陆白名单 · 兜底代理` / `订阅原规则`）、Profile 持久化覆写（跨订阅节点组 + DoH DNS）、内置 GeoSite 广告拦截与 24h 自动更新
- [x] **独立全代理端口与双端兼容**：自动分流端口 + 独立全代理端口（仅浏览器全走代理，不污染系统其他软件）+ 兼容 `socks-port` / `http-port`
- [x] **按需 MITM 抓包与断点**：白名单按需 HTTPS 解密、Map Local Mock、双向 Rewrite、Request/Response 实时断点
- [x] **内置 Ferry MCP Server**：支持本机 Streamable HTTP (`/mcp`) 与 stdio (`ferry mcp`)，供同事或 AI 直接测速切节点、查规则、改分流、开关抓包与读取请求/响应
- [x] **Mac & Windows 桌面客户端（Wails v2 + Vue 3 + Naive UI）**：参考签名小工具风格（macOS 半透明毛玻璃 + 菜单栏托盘 / Windows Mica），全部开关平铺化、一键测速与选最快节点、开发者抓包折叠收口；同时复用同一套前端作为 `ferry.hub.localhost` 网页控制台
- [x] **Chrome 伴侣扩展（Ferry 伴侣）**：242px 极简菜单、蓝/灰/橙纯点图标、未加载资源自动捕获与批量补规则

---

## 阶段 2：跨端互联（Mesh）、内网穿透与桌面底部悬浮窗

- [ ] **设备永久信任与多路径直连（`core/mesh`）**
  - Ed25519 公钥配对（一次扫码永久信任，换 Wi-Fi/IP 不掉线、不强制重扫）
  - 局域网 mDNS + 历史 IP 缓存 + 中继多路径并发竞速重连
- [ ] **局域网大文件流式互传 + 零安装 Web Drop**
  - HTTP/2 流式直传与断点续传，跑满千兆 Wi-Fi
  - 临时设备免装 App 扫码网页直传；支持拖拽 `.apk` / `.ipa` 测试包无线直装
- [ ] **跨端剪切板同步 + 类 Paste 底部毛玻璃悬浮窗**
  - SQLite 历史去重 + 缩略图 + 敏感密码自动跳过 + 钉选分组（Pinboard）
  - macOS 原生 `NSPanel`（`.nonactivatingPanel` 不抢焦点、穿透全屏、`⇧⌘V` 呼出回车自动粘贴）
  - Windows 无焦点顶置底部悬浮窗（`WS_EX_NOACTIVATE`）
- [ ] **内网穿透与隧道托管（`core/tunnel` + `ferry-relay`）**
  - 自托管公网 HTTP/TCP 穿透（替代 ngrok），回调自动落入抓包流支持一键重放
  - 统一保活托管本机正向/反向端口转发，并兼任手机离开局域网时的加密 Mesh 中继
- [ ] **统一 Hosts 环境切换 & 本地端口哨兵**
  - 一键切换开发/预发/线上 Hosts，手机接入后自动同步生效
- [ ] **MITM 内存与流式透传加固**
  - `FlowStore` 32 MiB 总字节硬上限、复用上游连接池、大文件与 SSE 流式响应零截断透传

---

## 阶段 3：Android & iOS 移动端（UI 启用 Stringers 规范）

- [ ] **万能扫码（Smart QR Scanner）** *(解决多数手机缺少原生扫码、被迫打开微信扫码的痛点)*
  - 首页 / 快捷磁贴 / 桌面小组件一键直达纯净扫码器，零广告秒开
  - **自动路由分发**：
    1. 识别到 Ferry 内部协议二维码（`ferry://pair` 设备配对、`ferry://mitm` 一键抓包、`ferry://ca` 装证、`ferry://drop` 传文件）→ 直接在 App 内执行对应联动操作
    2. 识别到普通网页链接（HTTP / HTTPS）→ **直接跳转系统默认浏览器打开**（彻底摆脱微信内置浏览器）
    3. 识别到纯文本 / Wi-Fi 配置 / 自定义 Scheme → 一键复制、直连 Wi-Fi、或一键推送到 Mac 剪切板
- [ ] **Android 端（Kotlin + Jetpack Compose + `gomobile` `.aar`）**
  - `VpnService` 本地分流 + **一键联动电脑抓包（支持勾选单个测试 App）**
  - **Shizuku 后台剪切板实时双向同步**（免 Root 监听 `IClipboard`，未启用时自动降级为下拉快捷磁贴）
  - 系统分享面板直接向 Mac/Win 传文件；接收 `.apk` 自动拉起安装
- [ ] **iOS 端（SwiftUI + `gomobile` `.xcframework`）**
  - 主 App 与 `NEPacketTunnelProvider` 内存硬隔离（严格压在 30 MB 内防 50 MB OOM；联动电脑抓包时切纯隧道透传仅占 ~10 MB）
  - 系统 Share Extension 传文件/相册原图 + **快捷指令（Shortcuts）** 支持背面轻点/操作按钮一键推剪切板给电脑
