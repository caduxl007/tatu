import SwiftUI

enum Route: Hashable {
    case home
    case section(Section)
    case history
}

/// Shallow stack navigation (home → detail) with a FIXED size: the popover
/// doesn't jump in height between screens. Forward slides in from the right,
/// back from the left; with Reduce Motion it only cross-fades.
struct RootView: View {
    @EnvironmentObject private var store: TatuStore
    @State var route: Route = .home
    @State private var forward = true
    @State private var installed = Tatu.isInstalled
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        ZStack {
            if !installed {
                NotInstalledView { installed = Tatu.isInstalled }
            } else {
                screen
                    .id(route)
                    .transition(transition)
            }
        }
        .frame(width: Metrics.width, height: Metrics.height, alignment: .top)
        .clipped()
        .task(id: installed) {
            guard installed else { return }
            await store.refreshStale()
        }
        .onAppear { installed = Tatu.isInstalled }
    }

    @ViewBuilder
    private var screen: some View {
        switch route {
        case .home: HomeView(open: go)
        case .section(.caches): CachesView(back: home)
        case .section(.projects): ProjectsView(back: home)
        case .section(.orphans): OrphansView(back: home)
        case .history: HistoryView(back: home)
        }
    }

    private var transition: AnyTransition {
        if reduceMotion { return .opacity }
        return .asymmetric(
            insertion: .move(edge: forward ? .trailing : .leading).combined(with: .opacity),
            removal: .move(edge: forward ? .leading : .trailing).combined(with: .opacity))
    }

    private func go(_ r: Route) {
        forward = true
        withAnimation(reduceMotion ? .easeInOut(duration: 0.15) : Motion.nav) { route = r }
    }

    private func home() {
        forward = false
        withAnimation(reduceMotion ? .easeInOut(duration: 0.15) : Motion.nav) { route = .home }
    }
}

/// Without the CLI the app has nothing to show: it says what is missing and how to fix it.
struct NotInstalledView: View {
    let recheck: () -> Void
    @State private var copied = false

    var body: some View {
        VStack(spacing: 14) {
            Spacer()
            Image(nsImage: TatuIcon.colorful)
                .interpolation(.none)
                .resizable()
                .frame(width: 72, height: 54)
                .accessibilityHidden(true)
            VStack(spacing: 4) {
                Text("The tatu command is missing").font(TypeScale.title)
                Text("This app shows and confirms; the tatu command in the terminal does the measuring and cleaning. Install it with:")
                    .font(TypeScale.body)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 8) {
                Text(Tatu.installCommand)
                    .font(TypeScale.path)
                    .lineLimit(4)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                Button {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(Tatu.installCommand, forType: .string)
                    copied = true
                } label: {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc")
                }
                .buttonStyle(TatuGlassButtonStyle(form: .circle))
                .help("Copy command")
                .accessibilityLabel(copied ? "Copied" : "Copy command")
            }
            .padding(10)
            .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            Button("I installed it — check again", action: recheck)
                .buttonStyle(TatuGlassButtonStyle(tint: Tone.shell))
            Spacer()
        }
        .padding(.horizontal, 24)
    }
}
