import SwiftUI

struct ContentView: View {
    @EnvironmentObject private var store: FerryStore
    @State private var selectedTab = 0

    var body: some View {
        ZStack(alignment: .bottom) {
            TabView(selection: $selectedTab) {
                ProxyView()
                    .tabItem {
                        Label("代理", systemImage: "globe.asia.australia.fill")
                    }
                    .tag(0)

                ConnectView()
                    .tabItem {
                        Label("互联", systemImage: "desktopcomputer.and.iphone")
                    }
                    .tag(1)

                PinboardsView()
                    .tabItem {
                        Label("收藏板", systemImage: "pin.fill")
                    }
                    .tag(2)

                SettingsToolsView()
                    .tabItem {
                        Label("设置", systemImage: "gearshape.fill")
                    }
                    .tag(3)
            }

            if let toast = store.toastMessage {
                Text(toast)
                    .font(.footnote.weight(.medium))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 9)
                    .background(.black.opacity(0.82), in: Capsule())
                    .padding(.bottom, 64)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                    .animation(.easeInOut(duration: 0.2), value: store.toastMessage)
            }
        }
    }
}
