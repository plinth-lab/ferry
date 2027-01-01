import Combine
import Foundation
import NetworkExtension
import UIKit

@MainActor
final class FerryStore: ObservableObject {
    @Published var initialized = false
    @Published var coreVersion = "Mihomo"
    @Published var runtimePlatform = "ios/arm64"
    @Published var vpnStatus: NEVPNStatus = .disconnected
    @Published var localProxyRunning = false
    @Published var localProxyPort: Int32 = 0
    @Published var busy = false
    @Published var testingGroup: String? = nil
    @Published var toastMessage: String? = nil
    @Published var lastErrorMessage: String? = nil

    // Proxy & subscriptions
    @Published var status: FerryStatusSnapshot? = nil
    @Published var groupsPayload: GroupsPayload? = nil
    @Published var delays: [String: Int] = [:]

    // LAN Connect & messaging
    @Published var connectStatus: ConnectStatusSnapshot? = nil
    @Published var nearbyPeers: [NearbyPeerModel] = []
    @Published var scanningPeers = false
    @Published var activeChatGroupId = "personal"
    @Published var messages: [ChatMessageModel] = []

    // Pinboards
    @Published var quickState: QuickStatePayload? = nil

    // Cloud Sync & MITM
    @Published var cloudSyncStatus: CloudSyncStatusPayload? = nil
    @Published var mitmStatus: LocalMitmStatusModel? = nil

    private let bridge = FerryCoreBridge.shared
    private var tunnelManager: NETunnelProviderManager?
    private var vpnObserver: Any?
    private var toastClearTask: Task<Void, Never>?

    var isProxyActive: Bool {
        vpnStatus == .connected || vpnStatus == .connecting || localProxyRunning
    }

    var activeMode: String {
        status?.mode ?? "rule"
    }

    var activePreset: String {
        status?.routingPreset ?? "cn_bypass"
    }

    var adblockEnabled: Bool {
        status?.adblockEnabled ?? false
    }

    var profiles: [FerryProfileMeta] {
        status?.profiles ?? []
    }

    var enabledProfileIDs: Set<String> {
        Set(status?.enabledProfileIDs ?? [])
    }

    var vpnStatusLabel: String {
        if localProxyRunning {
            return "本地回环代理运行中 (127.0.0.1:\(localProxyPort))"
        }
        switch vpnStatus {
        case .connected:
            let extMode = AppGroupStorage.sharedDefaults.string(forKey: AppGroupStorage.keyLastTunnelMode) ?? ""
            if extMode == "proxy_fallback" {
                return "VPN 扩展运行中（HTTP 代理模式）"
            }
            return "VPN 隧道已连接"
        case .connecting: return "正在建立 VPN 隧道..."
        case .reasserting: return "正在重连 VPN 隧道..."
        case .disconnecting: return "正在断开..."
        case .invalid: return "未配置 VPN 描述文件"
        default: return "未连接"
        }
    }

    func bootstrap() async {
        if initialized { return }
        do {
            try await Task.detached(priority: .userInitiated) {
                try FerryCoreBridge.shared.ensureInitialized(memoryLimitMB: 64)
            }.value
            initialized = true
            coreVersion = bridge.coreVersion
            runtimePlatform = bridge.runtimePlatform
            bridge.setConnectEventListener { [weak self] _ in
                Task { @MainActor [weak self] in
                    await self?.refreshConnectAndMessages()
                }
            }
            await loadTunnelManager()
            await refreshAll()
        } catch {
            lastErrorMessage = error.localizedDescription
            showToast("内核初始化失败：\(error.localizedDescription)")
        }
    }

    func showToast(_ text: String) {
        toastMessage = text
        toastClearTask?.cancel()
        toastClearTask = Task {
            try? await Task.sleep(nanoseconds: 2_800_000_000)
            if !Task.isCancelled {
                toastMessage = nil
            }
        }
    }

    func refreshAll() async {
        guard initialized else { return }
        var decodeErrs: [String] = []

        // When VPN Extension is live, prefer its authoritative runtime status/groups via IPC (P1-19).
        var liveStatus: FerryStatusSnapshot? = nil
        var liveGroups: GroupsPayload? = nil
        if vpnStatus == .connected {
            if let raw = try? await sendRawProviderMessage(["action": "status"]),
               let decoded = try? JSONDecoder().decode(FerryStatusSnapshot.self, from: raw) {
                liveStatus = decoded
            }
            if let raw = try? await sendRawProviderMessage(["action": "groups"]),
               let decoded = try? JSONDecoder().decode(GroupsPayload.self, from: raw) {
                liveGroups = decoded
            }
        }

        if let liveStatus {
            status = liveStatus
        } else {
            do {
                status = try await Task.detached { try FerryCoreBridge.shared.fetchStatus() }.value
            } catch {
                decodeErrs.append("状态解码失败: \(error.localizedDescription)")
            }
        }

        if let liveGroups {
            groupsPayload = liveGroups
            absorbGroupDelays(liveGroups)
        } else {
            do {
                let g = try await Task.detached { try FerryCoreBridge.shared.fetchGroups() }.value
                groupsPayload = g
                absorbGroupDelays(g)
            } catch {
                decodeErrs.append("节点组解码失败: \(error.localizedDescription)")
            }
        }

        do {
            connectStatus = try await Task.detached { try FerryCoreBridge.shared.fetchConnectStatus() }.value
        } catch {
            decodeErrs.append("互联状态解码失败: \(error.localizedDescription)")
        }

        do {
            quickState = try await Task.detached { try FerryCoreBridge.shared.fetchQuickState() }.value
        } catch {
            decodeErrs.append("收藏板解码失败: \(error.localizedDescription)")
        }

        do {
            cloudSyncStatus = try await Task.detached { try FerryCoreBridge.shared.fetchCloudSyncStatus() }.value
        } catch {
            decodeErrs.append("云同步解码失败: \(error.localizedDescription)")
        }

        mitmStatus = await Task.detached { FerryCoreBridge.shared.fetchLocalMitmStatus() }.value
        await refreshMessages()

        if !decodeErrs.isEmpty {
            let summary = decodeErrs.joined(separator: "；")
            lastErrorMessage = summary
            showToast(summary)
        } else {
            lastErrorMessage = status?.lastError?.isEmpty == false ? status?.lastError : nil
        }
    }

    private func absorbGroupDelays(_ payload: GroupsPayload) {
        for n in payload.allNodes ?? [] {
            if let d = n.delay, d > 0 {
                delays[n.name] = d
            }
        }
        for g in payload.groups ?? [] {
            for n in g.nodes ?? [] {
                if let d = n.delay, d > 0 {
                    delays[n.name] = d
                }
            }
        }
    }

    func refreshConnectAndMessages() async {
        guard initialized else { return }
        if let cs = try? await Task.detached(operation: { try FerryCoreBridge.shared.fetchConnectStatus() }).value {
            connectStatus = cs
        }
        if let qs = try? await Task.detached(operation: { try FerryCoreBridge.shared.fetchQuickState() }).value {
            quickState = qs
        }
        await refreshMessages()
    }

    func refreshMessages() async {
        guard initialized else { return }
        let gid = activeChatGroupId
        if let list = try? await Task.detached(operation: { try FerryCoreBridge.shared.fetchMessages(groupId: gid) }).value {
            messages = list
        }
    }

    // MARK: - VPN / Tunnel Lifecycle & Extension IPC

    private func loadTunnelManager() async {
        if vpnObserver == nil {
            vpnObserver = NotificationCenter.default.addObserver(
                forName: .NEVPNStatusDidChange,
                object: nil,
                queue: .main
            ) { [weak self] note in
                guard let self, let conn = note.object as? NEVPNConnection else { return }
                Task { @MainActor in
                    self.vpnStatus = conn.status
                    if conn.status == .connected || conn.status == .disconnected {
                        await self.refreshAll()
                    }
                }
            }
        }
        let managers = (try? await NETunnelProviderManager.loadAllFromPreferences()) ?? []
        if let existing = managers.first(where: {
            ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == AppGroupStorage.tunnelBundleID
        }) {
            tunnelManager = existing
            vpnStatus = existing.connection.status
        }
    }

    func toggleProxy() async {
        guard initialized, !busy else { return }
        busy = true
        defer { busy = false }

        if localProxyRunning {
            await stopLocalProxyExplicit()
            return
        }

        if vpnStatus == .connected || vpnStatus == .connecting || vpnStatus == .reasserting {
            tunnelManager?.connection.stopVPNTunnel()
            showToast("正在断开 VPN 隧道")
            return
        }

        #if targetEnvironment(simulator)
        await startLocalProxyExplicit(prefix: "iOS 模拟器不支持 NetworkExtension TUN，已启动本地回环代理")
        #else
        // P1-18: On real iOS devices, NEVER silently switch to an unprotected local proxy on VPN failure.
        do {
            let mgr = try await ensureTunnelProfile()
            AppGroupStorage.sharedDefaults.set("standalone", forKey: AppGroupStorage.keyTunnelMode)
            try mgr.connection.startVPNTunnel(options: ["mode": "standalone" as NSString])
            vpnStatus = mgr.connection.status
            lastErrorMessage = nil
            showToast("正在拉起 Ferry VPN 隧道")
        } catch {
            lastErrorMessage = "VPN 启动失败：\(error.localizedDescription)（可在设置页手动启用本地回环代理）"
            showToast(lastErrorMessage ?? error.localizedDescription)
        }
        #endif
    }

    func startLocalProxyExplicit(prefix: String = "已手动启动本机回环代理") async {
        guard initialized else { return }
        do {
            let port = try await Task.detached { try FerryCoreBridge.shared.startLocalProxy() }.value
            localProxyPort = port
            localProxyRunning = true
            lastErrorMessage = nil
            showToast("\(prefix) (127.0.0.1:\(port))")
            await refreshAll()
        } catch {
            lastErrorMessage = "启动本地代理失败：\(error.localizedDescription)"
            showToast(lastErrorMessage ?? error.localizedDescription)
        }
    }

    func stopLocalProxyExplicit() async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.stopVPN() }.value
            localProxyRunning = false
            localProxyPort = 0
            showToast("已停止本地代理")
            await refreshAll()
        } catch {
            showToast(error.localizedDescription)
        }
    }

    private func ensureTunnelProfile() async throws -> NETunnelProviderManager {
        if let mgr = tunnelManager {
            if !mgr.isEnabled {
                mgr.isEnabled = true
                try await mgr.saveToPreferences()
                try await mgr.loadFromPreferences()
            }
            return mgr
        }
        let mgr = NETunnelProviderManager()
        mgr.localizedDescription = "Ferry Proxy"
        let proto = NETunnelProviderProtocol()
        proto.providerBundleIdentifier = AppGroupStorage.tunnelBundleID
        proto.serverAddress = "127.0.0.1"
        mgr.protocolConfiguration = proto
        mgr.isEnabled = true
        try await mgr.saveToPreferences()
        try await mgr.loadFromPreferences()
        tunnelManager = mgr
        return mgr
    }

    private func sendRawProviderMessage(_ payload: [String: Any]) async throws -> Data {
        guard let session = tunnelManager?.connection as? NETunnelProviderSession else {
            throw FerryCoreError.bridge("VPN 会话未就绪")
        }
        let data = try JSONSerialization.data(withJSONObject: payload)
        return try await withCheckedThrowingContinuation { cont in
            do {
                try session.sendProviderMessage(data) { reply in
                    if let reply {
                        cont.resume(returning: reply)
                    } else {
                        cont.resume(throwing: FerryCoreError.bridge("VPN 扩展未返回应答"))
                    }
                }
            } catch {
                cont.resume(throwing: error)
            }
        }
    }

    private func sendExtensionCommand(_ payload: [String: Any]) async throws {
        guard vpnStatus == .connected else { return }
        let raw = try await sendRawProviderMessage(payload)
        if let obj = try? JSONSerialization.jsonObject(with: raw) as? [String: Any],
           let ok = obj["ok"] as? Bool, !ok {
            let msg = (obj["error"] as? String) ?? "VPN 扩展同步配置失败"
            throw FerryCoreError.bridge(msg)
        }
    }

    // MARK: - Proxy Operations (Single-Writer App + Verified Extension IPC)

    func selectNode(group: String, node: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.selectNode(group: group, node: node) }.value
            try await sendExtensionCommand(["action": "select_node", "group": group, "node": node])
            await refreshAll()
            showToast("已切换至 \(node)")
        } catch {
            lastErrorMessage = error.localizedDescription
            showToast(error.localizedDescription)
        }
    }

    func testDelay(group: String) async {
        testingGroup = group
        defer { testingGroup = nil }
        do {
            let result = try await Task.detached { try FerryCoreBridge.shared.testGroupDelay(group: group, timeoutMs: 5000) }.value
            for (k, v) in result { delays[k] = v }
            showToast("测速完成（\(result.count) 个节点）")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func setMode(_ mode: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.setMode(mode) }.value
            try await sendExtensionCommand(["action": "set_mode", "mode": mode])
            await refreshAll()
        } catch {
            lastErrorMessage = error.localizedDescription
            showToast(error.localizedDescription)
        }
    }

    func setRoutingPreset(_ preset: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.setRoutingPreset(preset) }.value
            try await sendExtensionCommand(["action": "set_preset", "preset": preset])
            await refreshAll()
            showToast("分流策略已更新")
        } catch {
            lastErrorMessage = error.localizedDescription
            showToast(error.localizedDescription)
        }
    }

    func setAdBlock(_ enabled: Bool) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.setAdBlock(enabled) }.value
            try await sendExtensionCommand(["action": "set_adblock", "enabled": enabled])
            await refreshAll()
        } catch {
            lastErrorMessage = error.localizedDescription
            showToast(error.localizedDescription)
        }
    }

    func addRemoteSubscription(name: String, url: String) async -> Bool {
        busy = true
        defer { busy = false }
        do {
            try await Task.detached { try FerryCoreBridge.shared.addRemoteSubscription(name: name, url: url) }.value
            try await sendExtensionCommand(["action": "reload"])
            await refreshAll()
            showToast("订阅已导入")
            return true
        } catch {
            showToast(error.localizedDescription)
            return false
        }
    }

    func importProfileYAML(name: String, yaml: String) async -> Bool {
        busy = true
        defer { busy = false }
        do {
            try await Task.detached { try FerryCoreBridge.shared.importProfileYAML(name: name, yaml: yaml) }.value
            try await sendExtensionCommand(["action": "reload"])
            await refreshAll()
            showToast("配置已导入")
            return true
        } catch {
            showToast(error.localizedDescription)
            return false
        }
    }

    func toggleProfile(id: String, enabled: Bool) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.toggleProfile(id: id, enabled: enabled) }.value
            try await sendExtensionCommand(["action": "reload"])
            await refreshAll()
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func updateProfile(id: String) async {
        busy = true
        defer { busy = false }
        do {
            try await Task.detached { try FerryCoreBridge.shared.updateRemoteProfile(id: id) }.value
            try await sendExtensionCommand(["action": "reload"])
            await refreshAll()
            showToast("订阅已刷新")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func deleteProfile(id: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.deleteProfile(id: id) }.value
            try await sendExtensionCommand(["action": "reload"])
            await refreshAll()
            showToast("订阅已删除")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    // MARK: - LAN Connect & Messages

    func toggleLanReceiver(enabled: Bool) async {
        let name = UIDevice.current.name
        do {
            let st = try await Task.detached {
                try FerryCoreBridge.shared.configureConnect(enabled: enabled, deviceName: name)
            }.value
            connectStatus = st
            showToast(enabled ? "已开启局域网互联接收" : "已关闭局域网接收")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func rotatePin() async {
        do {
            connectStatus = try await Task.detached { try FerryCoreBridge.shared.rotatePairPIN() }.value
            showToast("配对码已刷新")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func scanNearbyPeers() async {
        scanningPeers = true
        defer { scanningPeers = false }
        do {
            nearbyPeers = try await Task.detached { try FerryCoreBridge.shared.discoverNearbyPeers() }.value
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func sendMessage(text: String, syncClipboard: Bool) async {
        let clean = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        let gid = activeChatGroupId
        do {
            try await Task.detached {
                try FerryCoreBridge.shared.sendMessage(groupId: gid, text: clean, syncClipboard: syncClipboard)
            }.value
            await refreshConnectAndMessages()
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func createGroup(name: String, note: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.createGroup(name: name, note: note) }.value
            await refreshConnectAndMessages()
            showToast("群组已创建")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    // MARK: - Pinboards

    func createPinboard(name: String, color: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.createPinboard(name: name, color: color) }.value
            await refreshConnectAndMessages()
            showToast("已创建收藏板「\(name)」")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func addSnippet(boardId: String, title: String, text: String, keyword: String) async {
        do {
            try await Task.detached {
                try FerryCoreBridge.shared.addSnippet(boardId: boardId, title: title, text: text, keyword: keyword)
            }.value
            await refreshConnectAndMessages()
            showToast("片段已保存")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func deleteQuickItem(id: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.deleteQuickItem(id: id) }.value
            await refreshConnectAndMessages()
            showToast("已删除片段")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func copyExpandedText(_ raw: String) {
        let dfDate = DateFormatter()
        dfDate.dateFormat = "yyyy-MM-dd"
        let dfTime = DateFormatter()
        dfTime.dateFormat = "HH:mm:ss"
        let now = Date()
        var out = raw
            .replacingOccurrences(of: "{{date}}", with: dfDate.string(from: now))
            .replacingOccurrences(of: "{{time}}", with: dfTime.string(from: now))
        if out.contains("{{clipboard}}") {
            let cur = UIPasteboard.general.string ?? ""
            out = out.replacingOccurrences(of: "{{clipboard}}", with: cur)
        }
        UIPasteboard.general.string = out
        showToast("已复制到系统剪贴板")
    }

    // MARK: - Cloud Sync & Tools

    func saveCloudSync(_ cfg: CloudSyncConfigModel) async -> Bool {
        do {
            cloudSyncStatus = try await Task.detached { try FerryCoreBridge.shared.updateCloudSyncConfig(cfg) }.value
            showToast("云同步配置已保存")
            return true
        } catch {
            showToast(error.localizedDescription)
            return false
        }
    }

    func testCloudSync() async {
        busy = true
        defer { busy = false }
        do {
            try await Task.detached { try FerryCoreBridge.shared.testCloudSync() }.value
            showToast("云同步连接测试成功")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func syncCloudNow() async {
        busy = true
        defer { busy = false }
        do {
            _ = try await Task.detached { try FerryCoreBridge.shared.triggerCloudSyncNow() }.value
            try? await sendExtensionCommand(["action": "reload"])
            await refreshAll()
            showToast("云同步已完成")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func copyMitmCACert() {
        let pem = bridge.localMitmCACertPEM()
        if pem.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            showToast("尚未生成本地 MITM CA 证书")
            return
        }
        UIPasteboard.general.string = pem
        showToast("已复制 CA 证书 PEM")
    }
}
