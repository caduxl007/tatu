import SwiftUI

// Liquid Glass (macOS 26) com fallback de material — a ÚNICA porta de
// entrada para vidro no app. Regra (HIG): vidro só na camada de CONTROLE
// que flutua sobre o conteúdo (botões, barra de ação); listas e o medidor
// são conteúdo e nunca levam vidro (vidro sobre vidro vira lama).
//
// As APIs de vidro só existem no SDK do macOS 26 (Xcode 26 / Swift 6.2):
// `#if compiler(>=6.2)` mantém o build com SDKs antigos, e `#available`
// mantém o binário rodando em macOS 13–15 com o fallback.

extension View {
    /// Superfície de vidro no formato `shape`. `tint` colore o vidro (ação
    /// principal); `interactive` dá a resposta ao ponteiro/clique.
    @ViewBuilder
    func tatuGlass<S: Shape>(_ shape: S, tint: Color? = nil, interactive: Bool = false) -> some View {
        #if compiler(>=6.2)
        if #available(macOS 26.0, *) {
            self.glassEffect(GlassFactory.make(tint: tint, interactive: interactive), in: shape)
        } else {
            self.modifier(FallbackGlass(shape: shape, tint: tint))
        }
        #else
        self.modifier(FallbackGlass(shape: shape, tint: tint))
        #endif
    }

    /// Identidade para o morph entre formas dentro de `TatuGlassContainer`.
    @ViewBuilder
    func tatuGlassID(_ id: String, in namespace: Namespace.ID) -> some View {
        #if compiler(>=6.2)
        if #available(macOS 26.0, *) {
            self.glassEffectID(id, in: namespace)
        } else {
            self
        }
        #else
        self
        #endif
    }
}

#if compiler(>=6.2)
@available(macOS 26.0, *)
private enum GlassFactory {
    static func make(tint: Color?, interactive: Bool) -> Glass {
        var glass = Glass.regular
        if let tint { glass = glass.tint(tint) }
        if interactive { glass = glass.interactive() }
        return glass
    }
}
#endif

/// Agrupa formas de vidro para renderizarem juntas e se fundirem/morfarem.
struct TatuGlassContainer<Content: View>: View {
    var spacing: CGFloat
    @ViewBuilder var content: () -> Content

    var body: some View {
        #if compiler(>=6.2)
        if #available(macOS 26.0, *) {
            GlassEffectContainer(spacing: spacing) { content() }
        } else {
            content()
        }
        #else
        content()
        #endif
    }
}

/// macOS < 26: material + filete de luz + sombra curta. Com tint vira
/// cápsula sólida (contraste garantido para o texto branco).
private struct FallbackGlass<S: Shape>: ViewModifier {
    let shape: S
    let tint: Color?
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content
            .background {
                if let tint {
                    shape.fill(tint.gradient)
                } else {
                    // material sobre o painel com vibrancy escurece demais:
                    // um véu claro lê como vidro sem pesar
                    shape.fill(Color.primary.opacity(scheme == .dark ? 0.12 : 0.06))
                }
            }
            .overlay {
                shape.stroke(.white.opacity(scheme == .dark ? 0.16 : 0.55), lineWidth: 0.5)
            }
            .shadow(color: .black.opacity(tint == nil ? 0 : (scheme == .dark ? 0.35 : 0.12)), radius: 4, y: 1)
    }
}

/// Botão de vidro: cápsula (texto) ou círculo (ícone).
struct TatuGlassButtonStyle: ButtonStyle {
    enum Form { case capsule, circle }
    var tint: Color? = nil
    var form: Form = .capsule

    func makeBody(configuration: Configuration) -> some View {
        GlassButtonBody(configuration: configuration, tint: tint, form: form)
    }
}

private struct GlassButtonBody: View {
    let configuration: ButtonStyleConfiguration
    let tint: Color?
    let form: TatuGlassButtonStyle.Form
    @Environment(\.isEnabled) private var isEnabled
    @State private var hovering = false

    var body: some View {
        let shape = form == .circle ? AnyShape(Circle()) : AnyShape(Capsule())
        configuration.label
            .font(form == .circle ? .system(size: 12, weight: .semibold) : TypeScale.captionStrong)
            .foregroundStyle(tint == nil ? AnyShapeStyle(.primary) : AnyShapeStyle(.white))
            .padding(.horizontal, form == .circle ? 0 : 14)
            .frame(width: form == .circle ? 28 : nil, height: 28)
            .contentShape(shape)
            .tatuGlass(shape, tint: isEnabled ? tint : nil, interactive: true)
            .brightness(hovering && isEnabled ? 0.04 : 0)
            .opacity(isEnabled ? 1 : 0.5)
            .scaleEffect(configuration.isPressed ? 0.95 : 1)
            .animation(.spring(response: 0.2, dampingFraction: 0.7), value: configuration.isPressed)
            .onHover { hovering = $0 }
    }
}
