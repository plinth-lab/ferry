import Foundation
import Ferrycore

public enum FerryCoreError: LocalizedError {
    case bridge(String)
    case decode(String)

    public var errorDescription: String? {
        switch self {
        case .bridge(let msg): return msg
        case .decode(let msg): return msg
        }
    }
}

private final class ConnectEventDelegate: NSObject, FerrycoreConnectEventListenerProtocol {
    let handler: (String) -> Void
    init(handler: @escaping (String) -> Void) {
        self.handler = handler
    }
    func onConnectEvent(_ eventJSON: String?) {
        guard let raw = eventJSON, !raw.isEmpty else { return }
        handler(raw)
    }
}

/// Thread-safe Swift facade wrapping the gomobile-generated Ferrycore.xcframework C/ObjC bridge.
public final class FerryCoreBridge {
    public static let shared = FerryCoreBridge()

    private let lock = NSLock()
    private var initialized = false
    private var eventDelegate: ConnectEventDelegate?
    private let decoder = JSONDecoder()

    private init() {}

    public var coreVersion: String {
        FerrycoreCoreVersion()
    }

    public var runtimePlatform: String {
        FerrycoreRuntimePlatform()
    }

    public func ensureInitialized(memoryLimitMB: Int32 = 64) throws {
        lock.lock()
        defer { lock.unlock() }
        if initialized {
            FerrycoreSetMemoryLimitMB(memoryLimitMB)
            return
        }
        let dir = AppGroupStorage.coreDataDirectory().path
        var err: NSError?
        guard FerrycoreInit(dir, nil, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "FerrycoreInit 失败")
        }
        // Apply caller memory ceiling AFTER Init so Init's default never overrides Extension's 32 MiB cap (P1-19).
        FerrycoreSetMemoryLimitMB(memoryLimitMB)
        initialized = true
    }

    public func reloadSettings() throws {
        var err: NSError?
        guard FerrycoreReloadSettings(&err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "ReloadSettings 失败")
        }
    }

    public func setConnectEventListener(_ handler: ((String) -> Void)?) {
        lock.lock()
        defer { lock.unlock() }
        if let handler {
            let del = ConnectEventDelegate(handler: handler)
            eventDelegate = del
            FerrycoreSetConnectEventListener(del)
        } else {
            eventDelegate = nil
            FerrycoreSetConnectEventListener(nil)
        }
    }

    // MARK: - VPN / Local Proxy Lifecycle

    public func startStandaloneVPN(tunFD: Int32) throws {
        var err: NSError?
        guard FerrycoreStartStandaloneVPN(tunFD, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "启动 Standalone VPN 失败")
        }
    }

    public func startUpstreamRelayVPN(tunFD: Int32, host: String, port: Int32, modeTag: String) throws {
        var err: NSError?
        guard FerrycoreStartUpstreamRelayVPN(tunFD, host, port, modeTag, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "启动中继 VPN 失败")
        }
    }

    public func startLocalProxy() throws -> Int32 {
        var port: Int32 = 0
        var err: NSError?
        guard FerrycoreStartLocalProxy(&port, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "启动本地回环代理失败")
        }
        return port
    }

    public func stopVPN() throws {
        var err: NSError?
        guard FerrycoreStopVPN(&err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "停止代理核心失败")
        }
    }

    // MARK: - Status / Proxy / Subscriptions

    public func fetchStatus() throws -> FerryStatusSnapshot {
        try decodeJSON(FerrycoreStatusJSON(), as: FerryStatusSnapshot.self)
    }

    public func fetchGroups() throws -> GroupsPayload {
        try decodeJSON(FerrycoreGroupsJSON(), as: GroupsPayload.self)
    }

    public func selectNode(group: String, node: String) throws {
        var err: NSError?
        guard FerrycoreSelectNode(group, node, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "切换节点失败")
        }
    }

    public func testGroupDelay(group: String, timeoutMs: Int32 = 5000) throws -> [String: Int] {
        var err: NSError?
        let raw = FerrycoreTestGroupDelay(group, timeoutMs, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
        return try decodeJSON(raw, as: [String: Int].self)
    }

    public func setMode(_ mode: String) throws {
        var err: NSError?
        guard FerrycoreSetMode(mode, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "切换代理模式失败")
        }
    }

    public func setRoutingPreset(_ preset: String) throws {
        var err: NSError?
        guard FerrycoreSetRoutingPreset(preset, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "切换分流预设失败")
        }
    }

    public func setAdBlock(_ enabled: Bool) throws {
        var err: NSError?
        guard FerrycoreSetAdBlock(enabled, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "切换广告拦截失败")
        }
    }

    public func addRemoteSubscription(name: String, url: String) throws {
        var err: NSError?
        _ = FerrycoreAddRemoteSubscription(name, url, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    public func importProfileYAML(name: String, yaml: String) throws {
        var err: NSError?
        _ = FerrycoreImportProfileYAML(name, yaml, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    public func toggleProfile(id: String, enabled: Bool) throws {
        var err: NSError?
        guard FerrycoreToggleProfileEnabled(id, enabled, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "更新订阅状态失败")
        }
    }

    public func updateRemoteProfile(id: String) throws {
        var err: NSError?
        _ = FerrycoreUpdateRemoteProfile(id, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    public func deleteProfile(id: String) throws {
        var err: NSError?
        guard FerrycoreDeleteProfile(id, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "删除订阅失败")
        }
    }

    // MARK: - LAN Connect / Messaging

    public func configureConnect(
        enabled: Bool,
        deviceName: String,
        visibility: String = "nearby",
        receiveMode: String = "confirm",
        port: Int32 = 19095
    ) throws -> ConnectStatusSnapshot {
        var err: NSError?
        let saveDir = AppGroupStorage.receivedFilesDirectory().path
        let raw = FerrycoreConfigureConnect(enabled, deviceName, visibility, receiveMode, saveDir, port, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
        return try decodeJSON(raw, as: ConnectStatusSnapshot.self)
    }

    public func fetchConnectStatus() throws -> ConnectStatusSnapshot {
        try decodeJSON(FerrycoreConnectStatusJSON(), as: ConnectStatusSnapshot.self)
    }

    public func discoverNearbyPeers() throws -> [NearbyPeerModel] {
        var err: NSError?
        let raw = FerrycoreConnectDiscoverJSON(&err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
        return (try? decodeJSON(raw, as: [NearbyPeerModel].self)) ?? []
    }

    public func rotatePairPIN() throws -> ConnectStatusSnapshot {
        var err: NSError?
        let raw = FerrycoreConnectRotatePIN(&err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
        return try decodeJSON(raw, as: ConnectStatusSnapshot.self)
    }

    public func fetchMessages(groupId: String) throws -> [ChatMessageModel] {
        let payload = try decodeJSON(FerrycoreConnectMessagesJSON(groupId), as: ChatMessagesPayload.self)
        return payload.messages ?? []
    }

    public func sendMessage(groupId: String, text: String, syncClipboard: Bool) throws {
        var err: NSError?
        _ = FerrycoreConnectSendMessage(groupId, text, syncClipboard, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    public func createGroup(name: String, note: String) throws {
        var err: NSError?
        _ = FerrycoreConnectCreateGroup(name, note, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    // MARK: - Pinboards

    public func fetchQuickState() throws -> QuickStatePayload {
        try decodeJSON(FerrycoreConnectQuickStateJSON(), as: QuickStatePayload.self)
    }

    public func createPinboard(name: String, color: String) throws {
        var err: NSError?
        _ = FerrycoreConnectQuickCreateBoard(name, color, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    public func addSnippet(boardId: String, title: String, text: String, keyword: String) throws {
        var err: NSError?
        _ = FerrycoreConnectQuickAddSnippet(boardId, title, text, keyword, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
    }

    public func deleteQuickItem(id: String) throws {
        var err: NSError?
        guard FerrycoreConnectQuickDeleteItem(id, &err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "删除片段失败")
        }
    }

    // MARK: - Cloud Sync & Local MITM

    public func fetchCloudSyncStatus() throws -> CloudSyncStatusPayload {
        try decodeJSON(FerrycoreCloudSyncStatusJSON(), as: CloudSyncStatusPayload.self)
    }

    public func updateCloudSyncConfig(_ cfg: CloudSyncConfigModel) throws -> CloudSyncStatusPayload {
        let data = try JSONEncoder().encode(cfg)
        let jsonStr = String(data: data, encoding: .utf8) ?? "{}"
        var err: NSError?
        let raw = FerrycoreCloudSyncUpdateConfig(jsonStr, &err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
        return try decodeJSON(raw, as: CloudSyncStatusPayload.self)
    }

    public func testCloudSync() throws {
        var err: NSError?
        guard FerrycoreCloudSyncTest(&err) else {
            throw FerryCoreError.bridge(err?.localizedDescription ?? "云同步连接测试失败")
        }
    }

    public func triggerCloudSyncNow() throws -> String {
        var err: NSError?
        let raw = FerrycoreCloudSyncNow(&err)
        if let err { throw FerryCoreError.bridge(err.localizedDescription) }
        return raw
    }

    public func fetchLocalMitmStatus() -> LocalMitmStatusModel? {
        try? decodeJSON(FerrycoreLocalMitmStatusJSON(), as: LocalMitmStatusModel.self)
    }

    public func localMitmCACertPEM() -> String {
        FerrycoreLocalMitmCACertPEM()
    }

    private func decodeJSON<T: Decodable>(_ raw: String, as type: T.Type) throws -> T {
        guard let data = raw.data(using: .utf8) else {
            throw FerryCoreError.decode("无效 UTF-8 响应")
        }
        do {
            return try decoder.decode(type, from: data)
        } catch {
            throw FerryCoreError.decode("解析 \(type) 失败: \(error.localizedDescription)")
        }
    }
}
