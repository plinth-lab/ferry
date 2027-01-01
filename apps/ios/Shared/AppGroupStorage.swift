import Foundation

/// Shared container paths and IPC keys between the Ferry iOS app and FerryTunnel PacketTunnelProvider.
public enum AppGroupStorage {
    public static let appGroupID = "group.com.plinthlab.ferry"
    public static let tunnelBundleID = "com.plinthlab.ferry.tunnel"

    public static let keyTunnelMode = "ferry.tunnel.mode"            // "standalone" | "desktop_mitm" | "desktop_proxy"
    public static let keyUpstreamHost = "ferry.tunnel.upstream_host"
    public static let keyUpstreamPort = "ferry.tunnel.upstream_port"
    public static let keyLastTunnelError = "ferry.tunnel.last_error"
    public static let keyLastTunnelMode = "ferry.tunnel.active_mode"

    public static var sharedDefaults: UserDefaults {
        UserDefaults(suiteName: appGroupID) ?? .standard
    }

    /// Resolves the shared data directory for Mihomo/Ferry config, subscriptions, Pinboards and Cloud Sync.
    /// Uses the App Group container on signed devices and falls back cleanly to Application Support on Simulator.
    public static func coreDataDirectory() -> URL {
        let base: URL
        if let container = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: appGroupID) {
            base = container
        } else {
            base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
                ?? FileManager.default.temporaryDirectory
        }
        let dir = base.appendingPathComponent("ferry_core", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    public static func receivedFilesDirectory() -> URL {
        let dir = coreDataDirectory().appendingPathComponent("received", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }
}
