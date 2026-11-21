import SwiftUI

enum Route: Hashable {
    case home
    case section(Section)
    case history
}

/// Navegação em pilha rasa (início → detalhe) com tamanho FIXO: o popover
/// não pula de altura entre telas. Ida desliza da direita, volta da
/// esquerda; com Reduce Motion, só cruza opacidade.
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

/// Sem o CLI o app não tem o que mostrar: diz o que falta e como resolver.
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
                Text("Falta o comando tatu").font(TypeScale.title)
                Text("Este app mostra e confirma; quem mede e limpa é o tatu do terminal. Instale com:")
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
                .help("Copiar comando")
                .accessibilityLabel(copied ? "Copiado" : "Copiar comando")
            }
            .padding(10)
            .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            Button("Já instalei — verificar de novo", action: recheck)
                .buttonStyle(TatuGlassButtonStyle(tint: Tone.shell))
            Spacer()
        }
        .padding(.horizontal, 24)
    }
}
