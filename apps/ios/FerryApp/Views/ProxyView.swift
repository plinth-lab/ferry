import SwiftUI

struct ProxyView: View {
    @EnvironmentObject private var store: FerryStore
    @State private var selectedGroup: String = ""
    @State private var showProfilesSheet = false

    private var groups: [ProxyGroupModel] {
        store.groupsPayload?.groups ?? []
    }

    private var activeGroup: ProxyGroupModel? {
        if let hit = groups.first(where: { $0.name == selectedGroup }) {
            return hit
        }
        if let main = store.groupsPayload?.defaultGroup,
           let hit = groups.first(where: { $0.name == main }) {
            return hit
        }
        return groups.first
    }

    var body: some View {
        NavigationStack {
            List {
                // Hero Status & Toggle Card
                Section {
                    HStack(spacing: 14) {
                        ZStack {
                            Circle()
                                .fill(store.isProxyActive ? Color.green.opacity(0.16) : Color.secondary.opacity(0.12))
                                .frame(width: 46, height: 46)
                            Image(systemName: store.isProxyActive ? "bolt.shield.fill" : "shield.slash")
                                .font(.title3)
                                .foregroundStyle(store.isProxyActive ? .green : .secondary)
                        }
                        VStack(alignment: .leading, spacing: 3) {
                            Text(store.vpnStatusLabel)
                                .font(.headline)
                            Text(store.groupsPayload?.mainResolved ?? store.groupsPayload?.mainNow ?? (store.profiles.isEmpty ? "请先导入订阅配置" : "就绪"))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                        Spacer()
                        Button {
                            Task { await store.toggleProxy() }
                        } label: {
                            if store.busy {
                                ProgressView()
                            } else {
                                Text(store.isProxyActive ? "断开" : "连接")
                                    .fontWeight(.semibold)
                            }
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(store.isProxyActive ? .red : .accentColor)
                        .disabled(store.busy)
                    }
                    .padding(.vertical, 4)
                    if let err = store.lastErrorMessage, !err.isEmpty {
                        Text(err)
                            .font(.caption)
                            .foregroundStyle(.red)
                    }
                }

                // Mode & Routing Controls
                Section("分流与策略") {
                    Picker("代理模式", selection: Binding(
                        get: { store.activeMode },
                        set: { mode in Task { await store.setMode(mode) } }
                    )) {
                        Text("规则").tag("rule")
                        Text("全局").tag("global")
                        Text("直连").tag("direct")
                    }
                    .pickerStyle(.segmented)

                    Picker("分流预设", selection: Binding(
                        get: { store.activePreset },
                        set: { preset in Task { await store.setRoutingPreset(preset) } }
                    )) {
                        Text("大陆白名单 · 兜底代理").tag("cn_bypass")
                        Text("名单代理 · 默认直连").tag("gfw_direct")
                        Text("订阅原规则").tag("profile")
                    }

                    Toggle("内置广告拦截", isOn: Binding(
                        get: { store.adblockEnabled },
                        set: { on in Task { await store.setAdBlock(on) } }
                    ))
                }

                // Subscriptions Summary
                Section {
                    Button {
                        showProfilesSheet = true
                    } label: {
                        HStack {
                            Label("订阅与配置管理", systemImage: "tray.full.fill")
                            Spacer()
                            Text("\(store.profiles.count) 份")
                                .foregroundStyle(.secondary)
                            Image(systemName: "chevron.right")
                                .font(.caption)
                                .foregroundStyle(.tertiary)
                        }
                    }
                    .foregroundStyle(.primary)
                }

                // Proxy Groups & Node List
                if !groups.isEmpty {
                    Section {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 8) {
                                ForEach(groups) { g in
                                    let isSel = g.name == activeGroup?.name
                                    Button {
                                        selectedGroup = g.name
                                    } label: {
                                        Text(g.name)
                                            .font(.subheadline.weight(isSel ? .semibold : .regular))
                                            .padding(.horizontal, 12)
                                            .padding(.vertical, 6)
                                            .background(isSel ? Color.accentColor : Color.secondary.opacity(0.14))
                                            .foregroundStyle(isSel ? .white : .primary)
                                            .clipShape(Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                            .padding(.vertical, 2)
                        }

                        if let grp = activeGroup {
                            let nodes = grp.nodes ?? []
                            ForEach(nodes) { node in
                                let ms = store.delays[node.name] ?? node.delay
                                Button {
                                    Task { await store.selectNode(group: grp.name, node: node.name) }
                                } label: {
                                    HStack {
                                        Image(systemName: grp.now == node.name ? "checkmark.circle.fill" : "circle")
                                            .foregroundStyle(grp.now == node.name ? Color.accentColor : Color.secondary.opacity(0.4))
                                        VStack(alignment: .leading, spacing: 1) {
                                            Text(node.name)
                                                .foregroundStyle(.primary)
                                                .lineLimit(1)
                                            if let nType = node.type, !nType.isEmpty {
                                                Text(nType)
                                                    .font(.caption2)
                                                    .foregroundStyle(.secondary)
                                            }
                                        }
                                        Spacer()
                                        if let ms, ms != 0 {
                                            Text(ms > 0 ? "\(ms) ms" : "超时")
                                                .font(.caption.monospacedDigit())
                                                .foregroundStyle(delayColor(ms))
                                        }
                                    }
                                }
                            }
                        }
                    } header: {
                        HStack {
                            Text("节点选择")
                            Spacer()
                            if let grp = activeGroup {
                                Button {
                                    Task { await store.testDelay(group: grp.name) }
                                } label: {
                                    if store.testingGroup == grp.name {
                                        ProgressView().controlSize(.small)
                                    } else {
                                        Label("测速", systemImage: "gauge.with.dots.needle.67percent")
                                            .font(.caption)
                                    }
                                }
                                .textCase(nil)
                                .disabled(store.testingGroup != nil)
                            }
                        }
                    }
                } else {
                    Section("节点选择") {
                        ContentUnavailableView(
                            "暂无订阅节点",
                            systemImage: "network.slash",
                            description: Text("点击上方「订阅与配置管理」导入 Clash/Mihomo 订阅链接或 YAML。")
                        )
                        .listRowBackground(Color.clear)
                    }
                }
            }
            .navigationTitle("Ferry 代理")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        showProfilesSheet = true
                    } label: {
                        Image(systemName: "plus.circle")
                    }
                }
            }
            .refreshable {
                await store.refreshAll()
            }
            .sheet(isPresented: $showProfilesSheet) {
                ProfilesSheet()
                    .environmentObject(store)
            }
        }
    }

    private func delayColor(_ ms: Int) -> Color {
        if ms <= 0 { return .red }
        if ms < 200 { return .green }
        if ms < 500 { return .orange }
        return .red
    }
}

private struct ProfilesSheet: View {
    @EnvironmentObject private var store: FerryStore
    @Environment(\.dismiss) private var dismiss

    @State private var importTab = 0
    @State private var name = ""
    @State private var url = ""
    @State private var yamlText = ""

    var body: some View {
        NavigationStack {
            List {
                Section("新增订阅 / YAML") {
                    Picker("导入方式", selection: $importTab) {
                        Text("订阅链接").tag(0)
                        Text("本地 YAML").tag(1)
                    }
                    .pickerStyle(.segmented)

                    TextField("名称（例如：主力机场）", text: $name)

                    if importTab == 0 {
                        TextField("https://...", text: $url)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .keyboardType(.URL)
                        Button("下载并导入订阅") {
                            let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
                            let u = url.trimmingCharacters(in: .whitespacesAndNewlines)
                            guard !u.isEmpty else { return }
                            Task {
                                if await store.addRemoteSubscription(name: n.isEmpty ? "订阅" : n, url: u) {
                                    name = ""
                                    url = ""
                                }
                            }
                        }
                        .disabled(url.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || store.busy)
                    } else {
                        TextEditor(text: $yamlText)
                            .font(.caption.monospaced())
                            .frame(minHeight: 110)
                        Button("保存 YAML 配置") {
                            let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
                            guard !yamlText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
                            Task {
                                if await store.importProfileYAML(name: n.isEmpty ? "本地配置" : n, yaml: yamlText) {
                                    name = ""
                                    yamlText = ""
                                }
                            }
                        }
                        .disabled(yamlText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || store.busy)
                    }
                }

                Section("已导入配置 (\(store.profiles.count))") {
                    if store.profiles.isEmpty {
                        Text("尚未导入任何订阅")
                            .foregroundStyle(.secondary)
                    } else {
                        ForEach(store.profiles) { p in
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(p.name)
                                        .font(.body.weight(.medium))
                                    Text(p.url ?? p.type)
                                        .font(.caption)
                                        .foregroundStyle(.secondary)
                                        .lineLimit(1)
                                }
                                Spacer()
                                if p.type == "remote" {
                                    Button {
                                        Task { await store.updateProfile(id: p.id) }
                                    } label: {
                                        Image(systemName: "arrow.clockwise")
                                    }
                                    .buttonStyle(.borderless)
                                }
                                Toggle("", isOn: Binding(
                                    get: { store.enabledProfileIDs.contains(p.id) },
                                    set: { on in Task { await store.toggleProfile(id: p.id, enabled: on) } }
                                ))
                                .labelsHidden()
                            }
                            .swipeActions {
                                Button(role: .destructive) {
                                    Task { await store.deleteProfile(id: p.id) }
                                } label: {
                                    Label("删除", systemImage: "trash")
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle("订阅管理")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("完成") { dismiss() }
                }
            }
        }
    }
}
