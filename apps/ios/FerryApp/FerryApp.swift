import SwiftUI

@main
struct FerryApp: App {
    @StateObject private var store = FerryStore()

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environmentObject(store)
                .task {
                    await store.bootstrap()
                }
        }
    }
}
