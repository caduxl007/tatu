import SwiftUI

@main
struct TatuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate

    var body: some Scene {
        MenuBarExtra {
            MenuContentView()
                .frame(width: 360)
        } label: {
            Image(nsImage: TatuIcon.menuBar) // tatu em template: adapta ao tema
                .resizable()
                .interpolation(.none)
                .scaledToFit()
                .frame(height: 16) // barra de menus tem ~22pt de altura
        }
        .menuBarExtraStyle(.window)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    // LSUIElement no Info.plist esconde o Dock; nada a fazer aqui.
    func applicationDidFinishLaunching(_ notification: Notification) {}
}
