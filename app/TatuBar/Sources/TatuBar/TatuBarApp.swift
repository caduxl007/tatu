import SwiftUI

@main
struct TatuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate
    /// Owner of the preview cache: lives as long as the app does, so reopening
    /// the popover is instant and only re-measures what went stale.
    @StateObject private var store = TatuStore(cache: .standard)

    var body: some Scene {
        MenuBarExtra {
            RootView()
                .environmentObject(store)
        } label: {
            Image(nsImage: TatuIcon.menuBar) // tatu as a template image: adapts to the theme
                .resizable()
                .interpolation(.none)
                .scaledToFit()
                .frame(height: 16) // the menu bar is ~22pt tall
        }
        .menuBarExtraStyle(.window)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    // LSUIElement in Info.plist hides the Dock icon; nothing to do here.
    func applicationDidFinishLaunching(_ notification: Notification) {
        #if DEBUG
        PreviewWindow.openIfRequested()
        #endif
    }
}

#if DEBUG
/// Debug builds only: `TATU_BAR_PREVIEW=<screen> TATU_BAR_SHOT=<png>`
/// opens the UI in a window with the popover material and saves a screenshot
/// of itself once the data arrives. Screens: home, caches, projects,
/// orphans, history, confirm, missing.
@MainActor
enum PreviewWindow {
    static var window: NSWindow?

    static func openIfRequested() {
        let env = ProcessInfo.processInfo.environment
        guard let name = env["TATU_BAR_PREVIEW"] else { return }
        let store = TatuStore(cache: .standard)
        let route: Route
        switch name {
        case "caches", "confirm": route = .section(.caches)
        case "projects": route = .section(.projects)
        case "orphans": route = .section(.orphans)
        case "history": route = .history
        default: route = .home
        }
        var root = AnyView(RootView(route: route)
            .environmentObject(store)
            .environment(\.previewConfirming, name == "confirm"))
        if name == "missing" {
            root = AnyView(NotInstalledView {}.frame(width: Metrics.width, height: Metrics.height))
        }

        let effect = NSVisualEffectView()
        effect.material = .popover
        effect.blendingMode = .behindWindow
        effect.state = .active
        let host = NSHostingView(rootView: root)
        host.translatesAutoresizingMaskIntoConstraints = false
        effect.addSubview(host)
        NSLayoutConstraint.activate([
            host.leadingAnchor.constraint(equalTo: effect.leadingAnchor),
            host.trailingAnchor.constraint(equalTo: effect.trailingAnchor),
            host.topAnchor.constraint(equalTo: effect.topAnchor),
            host.bottomAnchor.constraint(equalTo: effect.bottomAnchor),
        ])
        // Off-screen, ignoring the mouse and not stealing focus: the capture
        // must neither depend on nor suffer from clicks by whoever is using the machine.
        let w = NSWindow(contentRect: NSRect(x: -4000, y: -4000, width: Metrics.width, height: Metrics.height),
                         styleMask: [.borderless], backing: .buffered, defer: false)
        w.contentView = effect
        if let scheme = env["TATU_BAR_SCHEME"] { // the material follows the WINDOW's appearance
            w.appearance = NSAppearance(named: scheme == "dark" ? .darkAqua : .aqua)
        }
        w.isOpaque = false
        w.backgroundColor = .clear
        w.hasShadow = false
        w.ignoresMouseEvents = true
        w.contentView?.wantsLayer = true
        w.contentView?.layer?.cornerRadius = 14
        w.contentView?.layer?.masksToBounds = true
        w.setFrameOrigin(NSPoint(x: -4000, y: -4000))
        w.orderFrontRegardless()
        window = w

        guard let shot = env["TATU_BAR_SHOT"] else { return }
        Task { @MainActor in
            // wait for the data (real scans) and the animations to settle
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            for _ in 0..<480 where store.isBusy || store.history.isLoading {
                try? await Task.sleep(nanoseconds: 250_000_000)
            }
            try? await Task.sleep(nanoseconds: UInt64((Double(env["TATU_BAR_SETTLE"] ?? "1.2") ?? 1.2) * 1e9))
            capture(w, to: shot)
            NSApp.terminate(nil)
        }
    }

    static func capture(_ w: NSWindow, to path: String) {
        guard let cg = CGWindowListCreateImage(.null, .optionIncludingWindow, CGWindowID(w.windowNumber),
                                               [.boundsIgnoreFraming, .bestResolution]) else {
            FileHandle.standardError.write(Data("capture failed\n".utf8))
            return
        }
        let rep = NSBitmapImageRep(cgImage: cg)
        try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: path))
    }
}
#endif
