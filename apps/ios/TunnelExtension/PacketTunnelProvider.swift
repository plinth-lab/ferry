import Darwin
import Foundation
import NetworkExtension
import Ferrycore

/// iOS NetworkExtension PacketTunnelProvider hosting the embedded Ferrycore (Mihomo) kernel.
/// Enforces a 32 MiB Go memory limit AFTER Init to remain safely inside Apple's 50 MiB extension ceiling.
final class PacketTunnelProvider: NEPacketTunnelProvider {
    private let bridge = FerryCoreBridge.shared

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        let defaults = AppGroupStorage.sharedDefaults
        let mode = (options?["mode"] as? String)
            ?? defaults.string(forKey: AppGroupStorage.keyTunnelMode)
            ?? "standalone"
        let upstreamHost = (options?["upstream_host"] as? String)
            ?? defaults.string(forKey: AppGroupStorage.keyUpstreamHost)
            ?? ""
        let upstreamPort = (options?["upstream_port"] as? NSNumber)?.int32Value
            ?? Int32(defaults.integer(forKey: AppGroupStorage.keyUpstreamPort))

        do {
            try bridge.ensureInitialized(memoryLimitMB: 32)
            try bridge.reloadSettings()
        } catch {
            defaults.set(error.localizedDescription, forKey: AppGroupStorage.keyLastTunnelError)
            completionHandler(error)
            return
        }

        let settings = buildTunnelNetworkSettings(enableProxyFallback: false, proxyPort: 0)
        setTunnelNetworkSettings(settings) { [weak self] setErr in
            guard let self else { return }
            if let setErr {
                defaults.set(setErr.localizedDescription, forKey: AppGroupStorage.keyLastTunnelError)
                completionHandler(setErr)
                return
            }

            if let tunFD = self.resolveUtunFileDescriptor(), tunFD > 0 {
                do {
                    if (mode == "desktop_mitm" || mode == "desktop_proxy"),
                       !upstreamHost.isEmpty, upstreamPort > 0 {
                        try self.bridge.startUpstreamRelayVPN(
                            tunFD: tunFD,
                            host: upstreamHost,
                            port: upstreamPort,
                            modeTag: mode
                        )
                    } else {
                        try self.bridge.startStandaloneVPN(tunFD: tunFD)
                    }
                    defaults.set("", forKey: AppGroupStorage.keyLastTunnelError)
                    defaults.set(mode, forKey: AppGroupStorage.keyLastTunnelMode)
                    completionHandler(nil)
                    return
                } catch {
                    defaults.set(error.localizedDescription, forKey: AppGroupStorage.keyLastTunnelError)
                    completionHandler(error)
                    return
                }
            }

            // Fallback (P1-18): if utun FD cannot be resolved, start loopback Mihomo and configure
            // ONLY NEProxySettings WITHOUT default IPv4 route or fake DNS so non-HTTP IP traffic is never blackholed.
            do {
                let port = try self.bridge.startLocalProxy()
                let proxySettings = self.buildTunnelNetworkSettings(enableProxyFallback: true, proxyPort: Int(port))
                self.setTunnelNetworkSettings(proxySettings) { proxyErr in
                    if let proxyErr {
                        defaults.set(proxyErr.localizedDescription, forKey: AppGroupStorage.keyLastTunnelError)
                        completionHandler(proxyErr)
                    } else {
                        defaults.set("", forKey: AppGroupStorage.keyLastTunnelError)
                        defaults.set("proxy_fallback", forKey: AppGroupStorage.keyLastTunnelMode)
                        completionHandler(nil)
                    }
                }
            } catch {
                defaults.set(error.localizedDescription, forKey: AppGroupStorage.keyLastTunnelError)
                completionHandler(error)
            }
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        try? bridge.stopVPN()
        AppGroupStorage.sharedDefaults.set("", forKey: AppGroupStorage.keyLastTunnelMode)
        completionHandler()
    }

    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)?) {
        guard let req = try? JSONSerialization.jsonObject(with: messageData) as? [String: Any],
              let action = req["action"] as? String else {
            completionHandler?(encodeReply(ok: false, error: "无效的 IPC 请求"))
            return
        }

        switch action {
        case "status":
            let raw = FerrycoreStatusJSON()
            completionHandler?(raw.data(using: .utf8))
        case "groups":
            let raw = FerrycoreGroupsJSON()
            completionHandler?(raw.data(using: .utf8))
        case "reload":
            do {
                try bridge.reloadSettings()
                completionHandler?(encodeReply(ok: true, error: nil))
            } catch {
                completionHandler?(encodeReply(ok: false, error: error.localizedDescription))
            }
        case "select_node":
            let group = req["group"] as? String ?? "__ALL__"
            let node = req["node"] as? String ?? ""
            do {
                try bridge.reloadSettings()
                try bridge.selectNode(group: group, node: node)
                completionHandler?(encodeReply(ok: true, error: nil))
            } catch {
                completionHandler?(encodeReply(ok: false, error: error.localizedDescription))
            }
        case "set_mode":
            let mode = req["mode"] as? String ?? "rule"
            do {
                try bridge.setMode(mode)
                completionHandler?(encodeReply(ok: true, error: nil))
            } catch {
                completionHandler?(encodeReply(ok: false, error: error.localizedDescription))
            }
        case "set_preset":
            let preset = req["preset"] as? String ?? "cn_bypass"
            do {
                try bridge.setRoutingPreset(preset)
                completionHandler?(encodeReply(ok: true, error: nil))
            } catch {
                completionHandler?(encodeReply(ok: false, error: error.localizedDescription))
            }
        case "set_adblock":
            let enabled = req["enabled"] as? Bool ?? false
            do {
                try bridge.setAdBlock(enabled)
                completionHandler?(encodeReply(ok: true, error: nil))
            } catch {
                completionHandler?(encodeReply(ok: false, error: error.localizedDescription))
            }
        default:
            completionHandler?(encodeReply(ok: false, error: "未知 IPC 指令: \(action)"))
        }
    }

    private func encodeReply(ok: Bool, error: String?) -> Data? {
        var obj: [String: Any] = ["ok": ok]
        if let error, !error.isEmpty {
            obj["error"] = error
        }
        return try? JSONSerialization.data(withJSONObject: obj)
    }

    private func buildTunnelNetworkSettings(enableProxyFallback: Bool, proxyPort: Int) -> NEPacketTunnelNetworkSettings {
        let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "172.19.0.2")
        settings.mtu = 9000

        if enableProxyFallback && proxyPort > 0 {
            // Proxy-only mode: do NOT capture default IPv4 route or hijack DNS to a dead utun interface (P1-18).
            let ipv4 = NEIPv4Settings(addresses: ["172.19.0.1"], subnetMasks: ["255.255.255.252"])
            ipv4.includedRoutes = []
            settings.ipv4Settings = ipv4

            let proxy = NEProxySettings()
            proxy.httpEnabled = true
            proxy.httpServer = NEProxyServer(address: "127.0.0.1", port: proxyPort)
            proxy.httpsEnabled = true
            proxy.httpsServer = NEProxyServer(address: "127.0.0.1", port: proxyPort)
            proxy.excludeSimpleHostnames = true
            proxy.matchDomains = [""]
            settings.proxySettings = proxy
            return settings
        }

        let ipv4 = NEIPv4Settings(addresses: ["172.19.0.1"], subnetMasks: ["255.255.255.252"])
        ipv4.includedRoutes = [NEIPv4Route.default()]
        ipv4.excludedRoutes = [
            NEIPv4Route(destinationAddress: "10.0.0.0", subnetMask: "255.0.0.0"),
            NEIPv4Route(destinationAddress: "127.0.0.0", subnetMask: "255.0.0.0"),
            NEIPv4Route(destinationAddress: "172.16.0.0", subnetMask: "255.240.0.0"),
            NEIPv4Route(destinationAddress: "192.168.0.0", subnetMask: "255.255.0.0"),
        ]
        settings.ipv4Settings = ipv4

        let dns = NEDNSSettings(servers: ["198.18.0.2", "223.5.5.5", "8.8.8.8"])
        dns.matchDomains = [""]
        settings.dnsSettings = dns
        return settings
    }

    /// Resolves the active utun file descriptor owned by NEPacketTunnelFlow.
    /// Attempts KVC first, then probes open descriptors with SYSPROTO_CONTROL / UTUN_OPT_IFNAME.
    private func resolveUtunFileDescriptor() -> Int32? {
        if let fdNum = packetFlow.value(forKeyPath: "socket.fileDescriptor") as? Int32, fdNum > 0 {
            return fdNum
        }
        let sysprotoControl: Int32 = 2 // SYSPROTO_CONTROL
        let utunOptIfname: Int32 = 2   // UTUN_OPT_IFNAME
        var nameBuf = [CChar](repeating: 0, count: Int(IFNAMSIZ) + 1)
        for fd: Int32 in 3..<1024 {
            var len = socklen_t(nameBuf.count)
            let ok = nameBuf.withUnsafeMutableBufferPointer { buf -> Bool in
                guard let base = buf.baseAddress else { return false }
                return getsockopt(fd, sysprotoControl, utunOptIfname, base, &len) == 0
            }
            if ok && len > 0 {
                let ifName = String(cString: nameBuf)
                if ifName.hasPrefix("utun") {
                    return fd
                }
            }
        }
        return nil
    }
}
