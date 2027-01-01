import Foundation

public struct FerryProfileMeta: Codable, Identifiable, Equatable {
    public let id: String
    public let name: String
    public let type: String
    public let url: String?
    public let file: String?
    public let prefix: String?
    public let updatedAt: Int64?
    public let upload: Int64?
    public let download: Int64?
    public let total: Int64?
    public let expire: Int64?

    enum CodingKeys: String, CodingKey {
        case id, name, type, url, file, prefix
        case updatedAt = "updated_at"
        case upload, download, total, expire
    }
}

/// Matches mobile/ferrycore StatusJSON() top-level schema exactly.
public struct FerryStatusSnapshot: Codable, Equatable {
    public let initialized: Bool?
    public let coreVersion: String?
    public let running: Bool?
    public let runningMode: String?
    public let lastError: String?
    public let mode: String?
    public let routingPreset: String?
    public let adblockEnabled: Bool?
    public let autoRegionGroups: Bool?
    public let mixedPort: Int?
    public let activeProfileID: String?
    public let enabledProfileIDs: [String]?
    public let profiles: [FerryProfileMeta]?
    public let customRoutesCount: Int?

    enum CodingKeys: String, CodingKey {
        case initialized, running, mode, profiles
        case coreVersion = "core_version"
        case runningMode = "running_mode"
        case lastError = "last_error"
        case routingPreset = "routing_preset"
        case adblockEnabled = "adblock_enabled"
        case autoRegionGroups = "auto_region_groups"
        case mixedPort = "mixed_port"
        case activeProfileID = "active_profile_id"
        case enabledProfileIDs = "enabled_profile_ids"
        case customRoutesCount = "custom_routes_count"
    }
}

/// Matches mobile/ferrycore GroupsJSON() & core.OfflineNodeItem exactly.
public struct ProxyNodeModel: Codable, Identifiable, Equatable {
    public var id: String { name }
    public let name: String
    public let type: String?
    public let delay: Int?
    public let profileId: String?
    public let profileName: String?
    public let isPrimarySub: Bool?

    enum CodingKeys: String, CodingKey {
        case name, type, delay
        case profileId = "profile_id"
        case profileName = "profile_name"
        case isPrimarySub = "is_primary_sub"
    }
}

/// Matches mobile/ferrycore GroupsJSON() & core.OfflineGroupItem exactly.
public struct ProxyGroupModel: Codable, Identifiable, Equatable {
    public var id: String { name }
    public let name: String
    public let type: String
    public let now: String?
    public let resolvedNow: String?
    public let selectable: Bool?
    public let isMain: Bool?
    public let nodes: [ProxyNodeModel]?

    enum CodingKeys: String, CodingKey {
        case name, type, now, selectable, nodes
        case resolvedNow = "resolved_now"
        case isMain = "is_main"
    }
}

/// Matches mobile/ferrycore GroupsJSON() & core.OfflinePreviewResult exactly.
public struct GroupsPayload: Codable, Equatable {
    public let defaultGroup: String?
    public let mainNow: String?
    public let mainResolved: String?
    public let groups: [ProxyGroupModel]?
    public let allNodes: [ProxyNodeModel]?

    enum CodingKeys: String, CodingKey {
        case groups
        case defaultGroup = "default_group"
        case mainNow = "main_now"
        case mainResolved = "main_resolved"
        case allNodes = "all_nodes"
    }
}

public struct LocalGroupModel: Codable, Identifiable, Equatable {
    public let id: String
    public let name: String
    public let note: String?
    public let isPersonal: Bool?
    public let clipboardEnabled: Bool?
    public let autoAcceptFiles: Bool?

    enum CodingKeys: String, CodingKey {
        case id, name, note
        case isPersonal = "is_personal"
        case clipboardEnabled = "clipboard_enabled"
        case autoAcceptFiles = "auto_accept_files"
    }
}

public struct ConnectStatusSnapshot: Codable, Equatable {
    public let enabled: Bool?
    public let running: Bool?
    public let deviceName: String?
    public let port: Int?
    public let visibility: String?
    public let receiveMode: String?
    public let pairPin: String?
    public let lanIPs: [String]?
    public let groups: [LocalGroupModel]?

    enum CodingKeys: String, CodingKey {
        case enabled, running, port, visibility, groups
        case deviceName = "device_name"
        case receiveMode = "receive_mode"
        case pairPin = "pair_pin"
        case lanIPs = "lan_ips"
    }
}

/// Matches internal/connect NearbyPeer JSON exactly (`id`, `name`, `platform`, `ip`, `port`).
public struct NearbyPeerModel: Codable, Identifiable, Equatable {
    public var id: String { peerId ?? "\(ip):\(port)" }
    public let peerId: String?
    public let name: String?
    public let platform: String?
    public let ip: String
    public let port: Int
    public let visibility: String?
    public let lastSeen: Int64?

    enum CodingKeys: String, CodingKey {
        case name, platform, ip, port, visibility
        case peerId = "id"
        case lastSeen = "last_seen"
    }
}

public struct ChatMessageModel: Codable, Identifiable, Equatable {
    public let id: String
    public let groupId: String?
    public let kind: String?
    public let senderId: String?
    public let senderName: String?
    public let text: String?
    public let createdAt: Int64?

    enum CodingKeys: String, CodingKey {
        case id, kind, text
        case groupId = "group_id"
        case senderId = "sender_id"
        case senderName = "sender_name"
        case createdAt = "created_at"
    }
}

public struct ChatMessagesPayload: Codable {
    public let messages: [ChatMessageModel]?
}

public struct PinboardModel: Codable, Identifiable, Equatable {
    public let id: String
    public let name: String
    public let color: String?
    public let order: Int?
    public let createdAt: Int64?

    enum CodingKeys: String, CodingKey {
        case id, name, color, order
        case createdAt = "created_at"
    }
}

public struct QuickClipModel: Codable, Identifiable, Equatable {
    public let id: String
    public let kind: String?
    public let title: String?
    public let text: String?
    public let keyword: String?
    public let pinboardId: String?
    public let sourceDevice: String?
    public let createdAt: Int64?

    enum CodingKeys: String, CodingKey {
        case id, kind, title, text, keyword
        case pinboardId = "pinboard_id"
        case sourceDevice = "source_device"
        case createdAt = "created_at"
    }

    public var displayTitle: String {
        if let t = title, !t.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return t
        }
        let body = (text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if body.isEmpty { return kind == "image" ? "图片片段" : "文本片段" }
        return String(body.prefix(36)).replacingOccurrences(of: "\n", with: " ")
    }
}

public struct QuickStatePayload: Codable, Equatable {
    public let boards: [PinboardModel]?
    public let pinned: [QuickClipModel]?
    public let history: [QuickClipModel]?
}

public struct CloudSyncConfigModel: Codable, Equatable {
    public var enabled: Bool?
    public var mode: String?
    public var provider: String?
    public var deviceName: String?
    public var endpoint: String?
    public var bucket: String?
    public var region: String?
    public var prefix: String?
    public var username: String?
    public var password: String?
    public var accessKey: String?
    public var secretKey: String?
    public var passphrase: String?
    public var lastSyncRev: Int64?
    public var lastSyncAt: Int64?
    public var lastSyncError: String?

    enum CodingKeys: String, CodingKey {
        case enabled, mode, provider, endpoint, bucket, region, prefix, username, password, passphrase
        case deviceName = "device_name"
        case accessKey = "access_key"
        case secretKey = "secret_key"
        case lastSyncRev = "last_sync_rev"
        case lastSyncAt = "last_sync_at"
        case lastSyncError = "last_sync_error"
    }
}

public struct CloudSyncStatusPayload: Codable, Equatable {
    public let config: CloudSyncConfigModel?
    public let syncing: Bool?
    public let lastError: String?

    enum CodingKeys: String, CodingKey {
        case config, syncing
        case lastError = "last_error"
    }
}

public struct LocalMitmStatusModel: Codable, Equatable {
    public let running: Bool?
    public let flowCount: Int?
    public let decryptMode: String?
    public let caFingerprint: String?

    enum CodingKeys: String, CodingKey {
        case running
        case flowCount = "flow_count"
        case decryptMode = "decrypt_mode"
        case caFingerprint = "ca_fingerprint"
    }
}
