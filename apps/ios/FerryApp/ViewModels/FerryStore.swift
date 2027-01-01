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
        status?.settings?.mode ?? "rule"
    }

    var activePreset: String {
        status?.settings?.routingPreset ?? "cn_bypass"
    }

    var adblockEnabled: Bool {
        status?.settings?.adblockEnabled ?? false
    }

    var profiles: [FerryProfileMeta] {
        status?.settings?.profiles ?? []
    }

    var enabledProfileIDs: Set<String> {
        Set(status?.settings?.enabledProfileIDs ?? [])
    }

    var vpnStatusLabel: String {
        if localProxyRunning {
            return "本地回环运行中 (:\(localProxyPort))"
        }
        switch vpnStatus {
        case .connected: return "VPN 隧道已连接"
        case .connecting: return "正在建立隧道..."
        case .reasserting: return "正在重连隧道..."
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
            showToast("内核初始化失败：\(error.localizedDescription)")
        }
    }

    func showToast(_ text: String) {
        toastMessage = text
        toastClearTask?.cancel()
        toastClearTask = Task {
            try? await Task.sleep(nanoseconds: 2_600_000_000)
            if !Task.isCancelled {
                toastMessage = nil
            }
        }
    }

    func refreshAll() async {
        guard initialized else { return }
        async let st = Task.detached { try? FerryCoreBridge.shared.fetchStatus() }.value
        async let gr = Task.detached { try? FerryCoreBridge.shared.fetchGroups() }.value
        async let cs = Task.detached { try? FerryCoreBridge.shared.fetchConnectStatus() }.value
        async let qs = Task.detached { try? FerryCoreBridge.shared.fetchQuickState() }.value
        async let sync = Task.detached { try? FerryCoreBridge.shared.fetchCloudSyncStatus() }.value
        async let mitm = Task.detached { FerryCoreBridge.shared.fetchLocalMitmStatus() }.value

        status = await st
        if let g = await gr {
            groupsPayload = g
            if let d = g.delays {
                for (k, v) in d { delays[k] = v }
            }
        }
        connectStatus = await cs
        quickState = await qs
        cloudSyncStatus = await sync
        mitmStatus = await mitm
        await refreshMessages()
    }

    func refreshConnectAndMessages() async {
        guard initialized else { return }
        connectStatus = await Task.detached { try? FerryCoreBridge.shared.fetchConnectStatus() }.value
        quickState = await Task.detached { try? FerryCoreBridge.shared.fetchQuickState() }.value
        await refreshMessages()
    }

    func refreshMessages() async {
        guard initialized else { return }
        let gid = activeChatGroupId
        let list = await Task.detached { (try? FerryCoreBridge.shared.fetchMessages(groupId: gid)) ?? [] }.value
        messages = list
    }

    // MARK: - VPN / Tunnel Lifecycle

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
            do {
                try await Task.detached { try FerryCoreBridge.shared.stopVPN() }.value
                localProxyRunning = false
                localProxyPort = 0
                showToast("已停止本地代理")
                await refreshAll()
            } catch {
                showToast(error.localizedDescription)
            }
            return
        }

        if vpnStatus == .connected || vpnStatus == .connecting || vpnStatus == .reasserting {
            tunnelManager?.connection.stopVPNTunnel()
            showToast("正在断开 VPN 隧道")
            return
        }

        #if targetEnvironment(simulator)
        await startLocalProxyFallback(reason: "iOS 模拟器不支持 NetworkExtension TUN，已自动启用本地回环代理")
        #else
        do {
            let mgr = try await ensureTunnelProfile()
            AppGroupStorage.sharedDefaults.set("standalone", forKey: AppGroupStorage.keyTunnelMode)
            try mgr.connection.startVPNTunnel(options: ["mode": "standalone" as NSString])
            vpnStatus = mgr.connection.status
            showToast("正在拉起 Ferry VPN 隧道")
        } catch {
            await startLocalProxyFallback(reason: "VPN 隧道启动受限（\(error.localizedDescription)），已降级为本地回环代理")
        }
        #endif
    }

    private func startLocalProxyFallback(reason: String) async {
        do {
            let port = try await Task.detached { try FerryCoreBridge.shared.startLocalProxy() }.value
            localProxyPort = port
            localProxyRunning = true
            showToast("\(reason) (:\(port))")
            await refreshAll()
        } catch {
            showToast("启动失败：\(error.localizedDescription)")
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

    // MARK: - Proxy Operations

    func selectNode(group: String, node: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.selectNode(group: group, node: node) }.value
            if vpnStatus == .connected, let session = tunnelManager?.connection as? NETunnelProviderSession {
                let msg = try? JSONSerialization.data(withJSONObject: ["action": "select_node", "group": group, "node": node])
                if let msg { try? session.sendProviderMessage(msg) { _ in } }
            }
            await refreshAll()
            showToast("已切换至 \(node)")
        } catch {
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
            if vpnStatus == .connected, let session = tunnelManager?.connection as? NETunnelProviderSession {
                let msg = try? JSONSerialization.data(withJSONObject: ["action": "set_mode", "mode": mode])
                if let msg { try? session.sendProviderMessage(msg) { _ in } }
            }
            await refreshAll()
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func setRoutingPreset(_ preset: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.setRoutingPreset(preset) }.value
            await refreshAll()
            showToast("分流策略已更新")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func setAdBlock(_ enabled: Bool) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.setAdBlock(enabled) }.value
            await refreshAll()
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func addRemoteSubscription(name: String, url: String) async -> Bool {
        busy = true
        defer { busy = false }
        do {
            try await Task.detached { try FerryCoreBridge.shared.addRemoteSubscription(name: name, url: url) }.value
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
            await refreshAll()
            showToast("订阅已刷新")
        } catch {
            showToast(error.localizedDescription)
        }
    }

    func deleteProfile(id: String) async {
        do {
            try await Task.detached { try FerryCoreBridge.shared.deleteProfile(id: id) }.value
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
