import SwiftUI

struct SettingsToolsView: View {
    @EnvironmentObject private var store: FerryStore
    @State private var showCloudSyncSheet = false

    private var syncBadge: String {
        guard let cfg = store.cloudSyncStatus?.config,
              let ep = cfg.endpoint, !ep.isEmpty else {
            return "未配置"
        }
        let mode = cfg.mode == "unified" ? "统一模式" : "隔离模式"
        return "\(mode) · v\(cfg.lastSyncRev ?? 0)"
    }

    var body: some View {
        NavigationStack {
            List {
                Section("云同步（Argon2id + AES-256-GCM）") {
                    Button {
                        showCloudSyncSheet = true
                    } label: {
                        HStack {
                            Label("WebDAV / S3 加密云同步", systemImage: "icloud.and.arrow.up.fill")
                            Spacer()
                            Text(syncBadge)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .foregroundStyle(.primary)

                    Button {
                        Task { await store.syncCloudNow() }
                    } label: {
                        Label("立即执行云同步", systemImage: "arrow.triangle.2.circlepath")
                    }
                    .disabled(store.busy || (store.cloudSyncStatus?.config?.endpoint ?? "").isEmpty)
                }

                Section("开发工具与抓包证书") {
                    LabeledContent("MITM 抓包模式", value: store.mitmStatus?.decryptMode ?? "smart")
                    if let fp = store.mitmStatus?.caFingerprint, !fp.isEmpty {
                        LabeledContent("CA 指纹", value: String(fp.prefix(16)))
                    }
                    Button {
                        store.copyMitmCACert()
                    } label: {
                        Label("复制本机 MITM Root CA (PEM)", systemImage: "lock.shield")
                    }
                }

                Section("内核与 NetworkExtension") {
                    LabeledContent("内嵌内核", value: store.coreVersion)
                    LabeledContent("运行架构", value: store.runtimePlatform)
                    LabeledContent("隧道状态", value: store.vpnStatusLabel)
                    LabeledContent("App Group", value: AppGroupStorage.appGroupID)
                    LabeledContent("Extension 内存保护", value: "32 MiB 软上限 (iOS NE 安全线)")
                    Button {
                        Task {
                            if store.localProxyRunning {
                                await store.stopLocalProxyExplicit()
                            } else {
                                await store.startLocalProxyExplicit()
                            }
                        }
                    } label: {
                        Label(
                            store.localProxyRunning ? "停止本机回环代理模式" : "手动启用本机回环代理（无 VPN 兜底）",
                            systemImage: store.localProxyRunning ? "stop.circle" : "play.circle"
                        )
                    }
                }
            }
            .navigationTitle("设置与工具")
            .refreshable {
                await store.refreshAll()
            }
            .sheet(isPresented: $showCloudSyncSheet) {
                CloudSyncConfigSheet()
                    .environmentObject(store)
            }
        }
    }
}

private struct CloudSyncConfigSheet: View {
    @EnvironmentObject private var store: FerryStore
    @Environment(\.dismiss) private var dismiss

    @State private var enabled = true
    @State private var provider = "webdav"
    @State private var mode = "unified"
    @State private var endpoint = ""
    @State private var bucket = ""
    @State private var region = "auto"
    @State private var prefix = "ferry"
    @State private var username = ""
    @State private var password = ""
    @State private var passphrase = ""

    var body: some View {
        NavigationStack {
            Form {
                Section("基本设置") {
                    Toggle("启用端到端加密云同步", isOn: $enabled)
                    Picker("存储后端", selection: $provider) {
                        Text("WebDAV").tag("webdav")
                        Text("S3 兼容").tag("s3")
                    }
                    Picker("同步模式", selection: $mode) {
                        Text("统一同步（共享配置与 Pinboards）").tag("unified")
                        Text("隔离同步（按设备独立快照）").tag("isolated")
                    }
                }

                Section("连接凭据") {
                    TextField("Endpoint URL", text: $endpoint)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                    if provider == "s3" {
                        TextField("Bucket", text: $bucket)
                            .textInputAutocapitalization(.never)
                        TextField("Region", text: $region)
                            .textInputAutocapitalization(.never)
                    }
                    TextField("路径前缀", text: $prefix)
                        .textInputAutocapitalization(.never)
                    TextField(provider == "s3" ? "Access Key" : "用户名", text: $username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField(provider == "s3" ? "Secret Key" : "密码（留空保持不变）", text: $password)
                    SecureField("端到端加密口令（Passphrase）", text: $passphrase)
                }

                Section {
                    Button("测试连接") {
                        Task {
                            if await saveCurrent() {
                                await store.testCloudSync()
                            }
                        }
                    }
                    .disabled(store.busy)
                }
            }
            .navigationTitle("云同步配置")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        Task {
                            if await saveCurrent() {
                                dismiss()
                            }
                        }
                    }
                }
            }
            .onAppear {
                if let cfg = store.cloudSyncStatus?.config {
                    enabled = cfg.enabled ?? true
                    provider = cfg.provider ?? "webdav"
                    mode = cfg.mode ?? "unified"
                    endpoint = cfg.endpoint ?? ""
                    bucket = cfg.bucket ?? ""
                    region = cfg.region ?? "auto"
                    prefix = cfg.prefix ?? "ferry"
                    username = (provider == "s3" ? cfg.accessKey : cfg.username) ?? ""
                }
            }
        }
    }

    private func saveCurrent() async -> Bool {
        var cfg = store.cloudSyncStatus?.config ?? CloudSyncConfigModel()
        cfg.enabled = enabled
        cfg.provider = provider
        cfg.mode = mode
        cfg.endpoint = endpoint.trimmingCharacters(in: .whitespacesAndNewlines)
        cfg.bucket = bucket.trimmingCharacters(in: .whitespacesAndNewlines)
        cfg.region = region.trimmingCharacters(in: .whitespacesAndNewlines)
        cfg.prefix = prefix.trimmingCharacters(in: .whitespacesAndNewlines)
        if provider == "s3" {
            cfg.accessKey = username.trimmingCharacters(in: .whitespacesAndNewlines)
            if !password.isEmpty { cfg.secretKey = password }
        } else {
            cfg.username = username.trimmingCharacters(in: .whitespacesAndNewlines)
            if !password.isEmpty { cfg.password = password }
        }
        if !passphrase.isEmpty {
            cfg.passphrase = passphrase
        }
        return await store.saveCloudSync(cfg)
    }
}
