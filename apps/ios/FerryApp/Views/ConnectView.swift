import SwiftUI

struct ConnectView: View {
    @EnvironmentObject private var store: FerryStore
    @State private var segment = 0
    @State private var draftMessage = ""
    @State private var syncClip = true
    @State private var showNewGroupSheet = false
    @State private var newGroupName = ""
    @State private var newGroupNote = ""

    private var groups: [LocalGroupModel] {
        let list = store.connectStatus?.groups ?? []
        if !list.isEmpty { return list }
        return [LocalGroupModel(id: "personal", name: "我的设备", note: "个人设备默认互通组", isPersonal: true, clipboardEnabled: true, autoAcceptFiles: true)]
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                Picker("互联模块", selection: $segment) {
                    Text("消息流").tag(0)
                    Text("局域网设备").tag(1)
                }
                .pickerStyle(.segmented)
                .padding(.horizontal, 16)
                .padding(.vertical, 10)

                if segment == 0 {
                    messagesPane
                } else {
                    devicesPane
                }
            }
            .navigationTitle("设备互联")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    if segment == 0 {
                        Button {
                            showNewGroupSheet = true
                        } label: {
                            Image(systemName: "person.2.badge.plus")
                        }
                    } else {
                        Button {
                            Task { await store.scanNearbyPeers() }
                        } label: {
                            if store.scanningPeers {
                                ProgressView().controlSize(.small)
                            } else {
                                Image(systemName: "dot.radiowaves.left.and.right")
                            }
                        }
                    }
                }
            }
            .sheet(isPresented: $showNewGroupSheet) {
                NavigationStack {
                    Form {
                        TextField("群组名称", text: $newGroupName)
                        TextField("备注（可选）", text: $newGroupNote)
                    }
                    .navigationTitle("新建协作群组")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("取消") { showNewGroupSheet = false }
                        }
                        ToolbarItem(placement: .confirmationAction) {
                            Button("创建") {
                                let name = newGroupName.trimmingCharacters(in: .whitespacesAndNewlines)
                                guard !name.isEmpty else { return }
                                Task {
                                    await store.createGroup(name: name, note: newGroupNote)
                                    newGroupName = ""
                                    newGroupNote = ""
                                    showNewGroupSheet = false
                                }
                            }
                            .disabled(newGroupName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        }
                    }
                }
            }
        }
    }

    private var messagesPane: some View {
        VStack(spacing: 0) {
            // Group strip
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(groups) { g in
                        let selected = g.id == store.activeChatGroupId
                        Button {
                            store.activeChatGroupId = g.id
                            Task { await store.refreshMessages() }
                        } label: {
                            Text(g.name)
                                .font(.subheadline.weight(selected ? .semibold : .regular))
                                .padding(.horizontal, 12)
                                .padding(.vertical, 6)
                                .background(selected ? Color.accentColor : Color.secondary.opacity(0.14))
                                .foregroundStyle(selected ? .white : .primary)
                                .clipShape(Capsule())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 8)
            }

            Divider()

            if store.messages.isEmpty {
                Spacer()
                ContentUnavailableView(
                    "暂无消息",
                    systemImage: "bubble.left.and.bubble.right",
                    description: Text("在下方输入文本或剪贴板内容，即可在当前分组与同网段设备互通。")
                )
                Spacer()
            } else {
                List(store.messages) { m in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text(m.senderName ?? "设备")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(.secondary)
                            if m.kind == "clipboard" {
                                Text("剪贴板")
                                    .font(.caption2.weight(.medium))
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 2)
                                    .background(Color.accentColor.opacity(0.15))
                                    .foregroundStyle(Color.accentColor)
                                    .clipShape(Capsule())
                            }
                            Spacer()
                            Button {
                                store.copyExpandedText(m.text ?? "")
                            } label: {
                                Image(systemName: "doc.on.doc")
                                    .font(.caption)
                            }
                            .buttonStyle(.borderless)
                        }
                        Text(m.text ?? "")
                            .font(.body)
                            .textSelection(.enabled)
                    }
                    .padding(.vertical, 3)
                }
                .listStyle(.plain)
                .refreshable {
                    await store.refreshConnectAndMessages()
                }
            }

            Divider()

            // Composer bar
            VStack(spacing: 6) {
                HStack(spacing: 8) {
                    TextField("发送消息或粘贴剪贴板...", text: $draftMessage, axis: .vertical)
                        .lineLimit(1...4)
                        .textFieldStyle(.roundedBorder)
                    Button {
                        let txt = draftMessage
                        draftMessage = ""
                        Task { await store.sendMessage(text: txt, syncClipboard: syncClip) }
                    } label: {
                        Image(systemName: "paperplane.fill")
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(draftMessage.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
                HStack {
                    Toggle(isOn: $syncClip) {
                        Text("同步写入对方剪贴板")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    .toggleStyle(.switch)
                    .controlSize(.mini)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(.ultraThinMaterial)
        }
    }

    private var devicesPane: some View {
        List {
            Section("本机局域网接收服务") {
                Toggle("开启局域网接收与发现", isOn: Binding(
                    get: { store.connectStatus?.running ?? false },
                    set: { on in Task { await store.toggleLanReceiver(enabled: on) } }
                ))

                if let st = store.connectStatus {
                    LabeledContent("设备名", value: st.deviceName ?? UIDevice.current.name)
                    LabeledContent("监听端口", value: ":\(st.port ?? 19095)")
                    if let ips = st.lanIPs, !ips.isEmpty {
                        LabeledContent("局域网 IP", value: ips.joined(separator: ", "))
                    }
                    HStack {
                        Text("6 位配对码")
                        Spacer()
                        Text(st.pairPin ?? "------")
                            .font(.body.monospaced().weight(.semibold))
                        Button {
                            Task { await store.rotatePin() }
                        } label: {
                            Image(systemName: "arrow.triangle.2.circlepath")
                        }
                        .buttonStyle(.borderless)
                    }
                }
            }

            Section {
                if store.nearbyPeers.isEmpty {
                    Text("点击右上角扫描同 Wi-Fi 下的 Ferry 电脑与手机")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                } else {
                    ForEach(store.nearbyPeers) { peer in
                        HStack {
                            Image(systemName: peer.platform == "darwin" ? "laptopcomputer" : "iphone")
                                .foregroundStyle(Color.accentColor)
                            VStack(alignment: .leading, spacing: 2) {
                                Text((peer.name?.isEmpty == false ? peer.name : nil) ?? peer.ip)
                                    .font(.body.weight(.medium))
                                Text("\(peer.ip):\(peer.port)")
                                    .font(.caption.monospaced())
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("复制地址") {
                                store.copyExpandedText("http://\(peer.ip):\(peer.port)")
                            }
                            .font(.caption)
                            .buttonStyle(.bordered)
                        }
                    }
                }
            } header: {
                HStack {
                    Text("附近设备 (\(store.nearbyPeers.count))")
                    Spacer()
                    Button(store.scanningPeers ? "扫描中..." : "立即扫描") {
                        Task { await store.scanNearbyPeers() }
                    }
                    .font(.caption)
                    .textCase(nil)
                    .disabled(store.scanningPeers)
                }
            }
        }
        .refreshable {
            await store.refreshConnectAndMessages()
            await store.scanNearbyPeers()
        }
    }
}
