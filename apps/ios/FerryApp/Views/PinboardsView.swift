import SwiftUI

struct PinboardsView: View {
    @EnvironmentObject private var store: FerryStore
    @State private var selectedBoardId: String = "__all__"
    @State private var searchText = ""
    @State private var showAddSnippet = false
    @State private var showAddBoard = false

    @State private var newBoardName = ""
    @State private var newBoardColor = "blue"

    @State private var snipBoardId = ""
    @State private var snipTitle = ""
    @State private var snipKeyword = ""
    @State private var snipText = ""

    private let palette: [(String, Color)] = [
        ("blue", .blue),
        ("green", .green),
        ("orange", .orange),
        ("red", .red),
        ("purple", .purple),
        ("pink", .pink),
        ("teal", .teal),
        ("gray", .gray),
    ]

    private var boards: [PinboardModel] {
        store.quickState?.boards ?? []
    }

    private var filteredItems: [QuickClipModel] {
        let base: [QuickClipModel]
        if selectedBoardId == "__history__" {
            base = store.quickState?.history ?? []
        } else if selectedBoardId == "__all__" {
            base = (store.quickState?.pinned ?? []) + (store.quickState?.history ?? [])
        } else {
            base = (store.quickState?.pinned ?? []).filter { $0.pinboardId == selectedBoardId }
        }
        let q = searchText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return base }
        return base.filter { item in
            (item.title ?? "").lowercased().contains(q)
                || (item.text ?? "").lowercased().contains(q)
                || (item.keyword ?? "").lowercased().contains(q)
        }
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                // Horizontal Pinboard Filter Strip
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        boardPill(id: "__all__", title: "全部", dot: nil)
                        ForEach(boards) { b in
                            boardPill(id: b.id, title: b.name, dot: colorFor(b.color))
                        }
                        boardPill(id: "__history__", title: "最近历史", dot: .secondary)
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
                }

                if filteredItems.isEmpty {
                    Spacer()
                    ContentUnavailableView(
                        "暂无收藏片段",
                        systemImage: "pin.slash",
                        description: Text("支持云同步桌面端 Pinboards，也可点击右上角「+」新建常用短语与动态变量片段。")
                    )
                    Spacer()
                } else {
                    List {
                        ForEach(filteredItems) { item in
                            Button {
                                store.copyExpandedText(item.text ?? item.displayTitle)
                            } label: {
                                VStack(alignment: .leading, spacing: 5) {
                                    HStack(spacing: 6) {
                                        Text(item.displayTitle)
                                            .font(.headline)
                                            .foregroundStyle(.primary)
                                            .lineLimit(1)
                                        if let kw = item.keyword, !kw.isEmpty {
                                            Text(kw)
                                                .font(.caption2.monospaced())
                                                .padding(.horizontal, 6)
                                                .padding(.vertical, 2)
                                                .background(Color.accentColor.opacity(0.15))
                                                .foregroundStyle(Color.accentColor)
                                                .clipShape(RoundedRectangle(cornerRadius: 4))
                                        }
                                        Spacer()
                                        Image(systemName: "doc.on.doc")
                                            .font(.caption)
                                            .foregroundStyle(.secondary)
                                    }
                                    if let body = item.text, !body.isEmpty {
                                        Text(body)
                                            .font(.subheadline)
                                            .foregroundStyle(.secondary)
                                            .lineLimit(3)
                                    }
                                }
                                .padding(.vertical, 3)
                            }
                            .swipeActions {
                                Button(role: .destructive) {
                                    Task { await store.deleteQuickItem(id: item.id) }
                                } label: {
                                    Label("删除", systemImage: "trash")
                                }
                            }
                        }
                    }
                    .listStyle(.insetGrouped)
                    .refreshable {
                        await store.refreshConnectAndMessages()
                    }
                }
            }
            .navigationTitle("收藏板")
            .searchable(text: $searchText, prompt: "搜索标题、内容或触发词")
            .toolbar {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button {
                        showAddBoard = true
                    } label: {
                        Image(systemName: "folder.badge.plus")
                    }
                    Button {
                        snipBoardId = boards.first?.id ?? ""
                        showAddSnippet = true
                    } label: {
                        Image(systemName: "plus")
                    }
                }
            }
            .sheet(isPresented: $showAddBoard) {
                NavigationStack {
                    Form {
                        TextField("收藏板名称", text: $newBoardName)
                        Section("颜色") {
                            HStack(spacing: 12) {
                                ForEach(palette, id: \.0) { name, col in
                                    Circle()
                                        .fill(col)
                                        .frame(width: 24, height: 24)
                                        .overlay {
                                            if newBoardColor == name {
                                                Image(systemName: "checkmark")
                                                    .font(.caption2.bold())
                                                    .foregroundStyle(.white)
                                            }
                                        }
                                        .onTapGesture { newBoardColor = name }
                                }
                            }
                            .padding(.vertical, 4)
                        }
                    }
                    .navigationTitle("新建收藏板")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("取消") { showAddBoard = false }
                        }
                        ToolbarItem(placement: .confirmationAction) {
                            Button("创建") {
                                let n = newBoardName.trimmingCharacters(in: .whitespacesAndNewlines)
                                guard !n.isEmpty else { return }
                                Task {
                                    await store.createPinboard(name: n, color: newBoardColor)
                                    newBoardName = ""
                                    showAddBoard = false
                                }
                            }
                            .disabled(newBoardName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        }
                    }
                }
            }
            .sheet(isPresented: $showAddSnippet) {
                NavigationStack {
                    Form {
                        if !boards.isEmpty {
                            Picker("目标收藏板", selection: $snipBoardId) {
                                ForEach(boards) { b in
                                    Text(b.name).tag(b.id)
                                }
                            }
                        }
                        TextField("标题（可选）", text: $snipTitle)
                        TextField("快捷触发词（如 ;mail，可选）", text: $snipKeyword)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        Section("内容（支持 {{date}} / {{time}} / {{clipboard}}）") {
                            TextEditor(text: $snipText)
                                .frame(minHeight: 110)
                        }
                    }
                    .navigationTitle("新建收藏片段")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("取消") { showAddSnippet = false }
                        }
                        ToolbarItem(placement: .confirmationAction) {
                            Button("保存") {
                                let body = snipText.trimmingCharacters(in: .whitespacesAndNewlines)
                                guard !body.isEmpty else { return }
                                Task {
                                    await store.addSnippet(
                                        boardId: snipBoardId,
                                        title: snipTitle,
                                        text: body,
                                        keyword: snipKeyword
                                    )
                                    snipTitle = ""
                                    snipKeyword = ""
                                    snipText = ""
                                    showAddSnippet = false
                                }
                            }
                            .disabled(snipText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        }
                    }
                }
            }
        }
    }

    private func boardPill(id: String, title: String, dot: Color?) -> some View {
        let selected = selectedBoardId == id
        return Button {
            selectedBoardId = id
        } label: {
            HStack(spacing: 5) {
                if let dot {
                    Circle().fill(dot).frame(width: 7, height: 7)
                }
                Text(title)
                    .font(.subheadline.weight(selected ? .semibold : .regular))
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(selected ? Color.accentColor : Color.secondary.opacity(0.14))
            .foregroundStyle(selected ? .white : .primary)
            .clipShape(Capsule())
        }
        .buttonStyle(.plain)
    }

    private func colorFor(_ name: String?) -> Color {
        palette.first(where: { $0.0 == name })?.1 ?? .blue
    }
}
