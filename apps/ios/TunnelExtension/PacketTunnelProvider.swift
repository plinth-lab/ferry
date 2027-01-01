import Darwin
import Foundation
import NetworkExtension
import Ferrycore

/// iOS NetworkExtension PacketTunnelProvider hosting the embedded Ferrycore (Mihomo) kernel.
/// Enforces a 32 MiB Go memory limit to remain safely inside Apple's 50 MiB extension ceiling.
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

            // Fallback (e.g. Simulator or restricted utun FD): start loopback Mihomo + NEProxySettings
            do {
                let port = try self.bridge.startLocalProxy()
                let proxySettings = self.buildTunnelNetworkSettings(enableProxyFallback: true, proxyPort: Int(port))
                self.setTunnelNetworkSettings(proxySettings) { proxyErr in
                    if let proxyErr {
                        defaults.set(proxyErr.localizedDescription, forKey: AppGroupStorage.keyLastTunnelError)
                        completionHandler(proxyErr)
                    } else {
                        defaults.set("", forKey: AppGroupStorage.keyLastTunnelError)
                        defaults.set("local_proxy", forKey: AppGroupStorage.keyLastTunnelMode)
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
            completionHandler?(nil)
            return
        }

        switch action {
        case "status":
            let raw = FerrycoreStatusJSON()
            completionHandler?(raw.data(using: .utf8))
        case "select_node":
            let group = req["group"] as? String ?? "__ALL__"
            let node = req["node"] as? String ?? ""
            var resp: [String: Any] = ["ok": true]
            do {
                try bridge.selectNode(group: group, node: node)
            } catch {
                resp = ["ok": false, "error": error.localizedDescription]
            }
            completionHandler?(try? JSONSerialization.data(withJSONObject: resp))
        case "set_mode":
            let mode = req["mode"] as? String ?? "rule"
            var resp: [String: Any] = ["ok": true]
            do {
                try bridge.setMode(mode)
            } catch {
                resp = ["ok": false, "error": error.localizedDescription]
            }
            completionHandler?(try? JSONSerialization.data(withJSONObject: resp))
        default:
            completionHandler?(nil)
        }
    }

    private func buildTunnelNetworkSettings(enableProxyFallback: Bool, proxyPort: Int) -> NEPacketTunnelNetworkSettings {
        let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "172.19.0.2")
        settings.mtu = 9000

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

        if enableProxyFallback && proxyPort > 0 {
            let proxy = NEProxySettings()
            proxy.httpEnabled = true
            proxy.httpServer = NEProxyServer(address: "127.0.0.1", port: proxyPort)
            proxy.httpsEnabled = true
            proxy.httpsServer = NEProxyServer(address: "127.0.0.1", port: proxyPort)
            proxy.excludeSimpleHostnames = true
            proxy.matchDomains = [""]
            settings.proxySettings = proxy
        }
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
