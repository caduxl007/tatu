import SwiftUI

@main
struct TatuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate

    var body: some Scene {
        MenuBarExtra("TatuBar", systemImage: "sparkles") {
            MenuContentView()
                .frame(width: 340)
        }
        .menuBarExtraStyle(.window)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    // LSUIElement no Info.plist esconde o Dock; nada a fazer aqui.
    func applicationDidFinishLaunching(_ notification: Notification) {}
}
