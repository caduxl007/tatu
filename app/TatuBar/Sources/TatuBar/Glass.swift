import SwiftUI

// Liquid Glass (macOS 26) with a material fallback — the ONLY entry point
// for glass in the app. Rule (HIG): glass only on the CONTROL layer that
// floats over content (buttons, action bar); lists and the meter are
// content and never get glass (glass on glass turns to mud).
//
// The glass APIs only exist in the macOS 26 SDK (Xcode 26 / Swift 6.2):
// `#if compiler(>=6.2)` keeps the build working with older SDKs, and
// `#available` keeps the binary running on macOS 13–15 with the fallback.

extension View {
    /// Glass surface in the given `shape`. `tint` colors the glass (primary
    /// action); `interactive` adds pointer/click response.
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

    /// Identity for morphing between shapes inside `TatuGlassContainer`.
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

/// Groups glass shapes so they render together and can merge/morph.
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

/// macOS < 26: material + light hairline + short shadow. With a tint it becomes
/// a solid capsule (contrast guaranteed for the white text).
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
                    // material over a vibrancy panel darkens too much:
                    // a light veil reads as glass without feeling heavy
                    shape.fill(Color.primary.opacity(scheme == .dark ? 0.12 : 0.06))
                }
            }
            .overlay {
                shape.stroke(.white.opacity(scheme == .dark ? 0.16 : 0.55), lineWidth: 0.5)
            }
            .shadow(color: .black.opacity(tint == nil ? 0 : (scheme == .dark ? 0.35 : 0.12)), radius: 4, y: 1)
    }
}

/// Glass button: capsule (text) or circle (icon).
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
