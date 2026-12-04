import SwiftUI

// MARK: - Carapace: the disk meter
//
// Nine bands, like the nine-banded armadillo (Dasypus novemcinctus). Shell =
// used, light plates = the part of the used space that can safely come back
// (sits next to the free part: it is what becomes free), track = free.

struct ShellMeter: View {
    let total: Int64
    let used: Int64
    let reclaimable: Int64
    static let bands = 9

    var body: some View {
        let usedF = fraction(used)
        let recF = min(fraction(reclaimable), usedF)
        GeometryReader { geo in
            let w = geo.size.width
            ZStack(alignment: .leading) {
                Rectangle().fill(Color.primary.opacity(0.09))
                Rectangle().fill(Tone.shell).frame(width: w * usedF)
                Rectangle().fill(Tone.plate)
                    .frame(width: w * recF)
                    .offset(x: w * (usedF - recF))
                // plates lit from above: relief without a shadow
                LinearGradient(colors: [.white.opacity(0.22), .clear], startPoint: .top, endPoint: .bottom)
            }
            .mask(BandsShape(count: Self.bands, gap: 2.5))
            .animation(Motion.meter, value: usedF)
            .animation(Motion.meter, value: recF)
        }
        .frame(height: 16)
        .accessibilityElement()
        .accessibilityLabel("Disk")
        .accessibilityValue("\(Int(usedF * 100))% used, \(Fmt.bytes(reclaimable)) reclaimable")
    }

    private func fraction(_ v: Int64) -> CGFloat {
        guard total > 0 else { return 0 }
        return CGFloat(min(max(Double(v) / Double(total), 0), 1))
    }
}

/// Bands with rounded ends like the shell.
struct BandsShape: Shape {
    let count: Int
    let gap: CGFloat

    func path(in rect: CGRect) -> Path {
        var path = Path()
        let w = (rect.width - gap * CGFloat(count - 1)) / CGFloat(count)
        for i in 0..<count {
            let r = CGRect(x: rect.minX + CGFloat(i) * (w + gap), y: rect.minY, width: w, height: rect.height)
            let outer = rect.height / 2, inner: CGFloat = 3
            let radii = RectangleCornerRadii(
                topLeading: i == 0 ? outer : inner,
                bottomLeading: i == 0 ? outer : inner,
                bottomTrailing: i == count - 1 ? outer : inner,
                topTrailing: i == count - 1 ? outer : inner)
            path.addPath(UnevenRoundedRectangle(cornerRadii: radii, style: .continuous).path(in: r))
        }
        return path
    }
}

// MARK: - Navigable rows

/// Clickable row with hover/pressed states; keyboard focus comes from Button.
struct RowButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        RowBody(configuration: configuration)
    }

    private struct RowBody: View {
        let configuration: ButtonStyleConfiguration
        @State private var hovering = false
        var body: some View {
            configuration.label
                .background(
                    RoundedRectangle(cornerRadius: Metrics.rowRadius, style: .continuous)
                        .fill(Color.primary.opacity(configuration.isPressed ? 0.12 : hovering ? 0.06 : 0))
                )
                .onHover { hovering = $0 }
                .animation(.easeOut(duration: 0.12), value: hovering)
        }
    }
}

struct SectionIcon: View {
    let symbol: String
    let tint: Color
    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 12, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: 26, height: 26)
            .background(tint.gradient, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
            .accessibilityHidden(true)
    }
}

struct NavRow: View {
    let symbol: String
    let tint: Color
    let title: String
    let subtitle: String
    var amount: String? = nil
    var loading = false
    var attention = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                SectionIcon(symbol: symbol, tint: tint)
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(TypeScale.row)
                    Text(subtitle)
                        .font(TypeScale.caption)
                        .foregroundStyle(attention ? AnyShapeStyle(Tone.shell) : AnyShapeStyle(.secondary))
                        .lineLimit(1)
                }
                Spacer(minLength: 8)
                if let amount {
                    Text(amount)
                        .font(TypeScale.amount)
                        .monospacedDigit()
                        .opacity(loading ? 0.45 : 1)
                } else if loading {
                    ProgressView().controlSize(.mini)
                }
                Image(systemName: "chevron.right")
                    .font(.system(size: 10, weight: .bold))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 7)
            .contentShape(Rectangle())
        }
        .buttonStyle(RowButtonStyle())
        .accessibilityElement(children: .combine)
        .accessibilityHint("Opens \(title)")
    }
}

/// Content grouping (NOT glass: it is content over the panel).
struct ContentGroup<Content: View>: View {
    @ViewBuilder var content: () -> Content
    var body: some View {
        VStack(spacing: 0, content: content)
            .padding(4)
            .background(
                RoundedRectangle(cornerRadius: Metrics.groupRadius, style: .continuous)
                    .fill(Color.primary.opacity(0.045))
            )
    }
}

struct InsetDivider: View {
    var leading: CGFloat = 44
    var body: some View {
        Rectangle().fill(Color.primary.opacity(0.07)).frame(height: 0.5).padding(.leading, leading)
    }
}

/// Thin bar proportional to the largest item in the list.
struct ProportionBar: View {
    let fraction: Double
    var tint: Color = Tone.plate
    var body: some View {
        GeometryReader { geo in
            Capsule().fill(Color.primary.opacity(0.06))
                .overlay(alignment: .leading) {
                    Capsule().fill(tint.opacity(0.85))
                        .frame(width: max(3, geo.size.width * min(max(fraction, 0), 1)))
                }
        }
        .frame(height: 3)
        .accessibilityHidden(true)
    }
}

struct Chip: View {
    let text: String
    var body: some View {
        Text(text)
            .font(TypeScale.path)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(Color.primary.opacity(0.07), in: RoundedRectangle(cornerRadius: 4, style: .continuous))
    }
}

struct GroupHeader: View {
    let title: String
    var trailing: String? = nil
    var body: some View {
        HStack {
            Text(title).font(TypeScale.captionStrong).foregroundStyle(.secondary)
            Spacer()
            if let trailing {
                Text(trailing).font(TypeScale.caption).foregroundStyle(.tertiary).monospacedDigit()
            }
        }
        .padding(.horizontal, 4)
        .padding(.top, 14)
        .padding(.bottom, 5)
    }
}

/// Empty = an invitation (or good news), not silence.
struct EmptyNote: View {
    let symbol: String
    let title: String
    let detail: String
    var body: some View {
        VStack(spacing: 6) {
            Image(systemName: symbol)
                .font(.system(size: 22, weight: .medium))
                .foregroundStyle(Tone.clay)
            Text(title).font(TypeScale.row)
            Text(detail)
                .font(TypeScale.caption)
                .foregroundStyle(Color.primary.opacity(0.62))
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 28)
        .padding(.horizontal, 20)
    }
}

/// Error: what happened (the CLI's refusal) and what to do.
struct ErrorNote: View {
    let message: String
    let retry: () -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label {
                Text(message).font(TypeScale.body).fixedSize(horizontal: false, vertical: true)
            } icon: {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Tone.shell)
            }
            Button("Try again", action: retry)
                .buttonStyle(TatuGlassButtonStyle())
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Tone.shell.opacity(0.08), in: RoundedRectangle(cornerRadius: Metrics.groupRadius, style: .continuous))
    }
}

// MARK: - Screen header

struct IconButton: View {
    let symbol: String
    let label: String
    var spinning = false
    let action: () -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .rotationEffect(.degrees(spinning && !reduceMotion ? 360 : 0))
                .animation(spinning && !reduceMotion
                           ? .linear(duration: 1).repeatForever(autoreverses: false) : .default,
                           value: spinning)
        }
        .buttonStyle(TatuGlassButtonStyle(form: .circle))
        .help(label)
        .accessibilityLabel(label)
    }
}

struct ScreenHeader<Trailing: View>: View {
    let title: String
    let subtitle: String
    let onBack: () -> Void
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        HStack(spacing: 10) {
            IconButton(symbol: "chevron.left", label: "Back (⌘[)", action: onBack)
                .keyboardShortcut("[", modifiers: .command)
            VStack(alignment: .leading, spacing: 0) {
                Text(title).font(TypeScale.title)
                Text(subtitle)
                    .font(TypeScale.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .monospacedDigit()
            }
            Spacer(minLength: 6)
            trailing()
        }
        .padding(.horizontal, Metrics.gutter)
        .padding(.top, 12)
        .padding(.bottom, 8)
    }
}

/// Detail screen: fixed header, content that scrolls UNDER the floating
/// action bar (the content fades out; the glass stays on top).
struct DetailScreen<Content: View, Bar: View>: View {
    let title: String
    let subtitle: String
    let onBack: () -> Void
    let onRefresh: (() -> Void)?
    var refreshing = false
    @ViewBuilder var content: () -> Content
    @ViewBuilder var bar: () -> Bar

    var body: some View {
        VStack(spacing: 0) {
            ScreenHeader(title: title, subtitle: subtitle, onBack: onBack) {
                if let onRefresh {
                    IconButton(symbol: "arrow.clockwise", label: "Refresh (⌘R)",
                               spinning: refreshing, action: onRefresh)
                        .keyboardShortcut("r", modifiers: .command)
                        .disabled(refreshing)
                }
            }
            ScrollView {
                content()
                    .padding(.horizontal, Metrics.gutter)
                    .padding(.top, 8)
                    .padding(.bottom, 100) // the last item scrolls up above the bar
            }
            .scrollIndicators(.never)
            // Short fade at the top; at the bottom the content disappears BEFORE the bar:
            // the action caption never competes for reading with what scrolls.
            .mask(
                VStack(spacing: 0) {
                    LinearGradient(colors: [.black.opacity(0), .black], startPoint: .top, endPoint: .bottom)
                        .frame(height: 10)
                    Color.black
                    LinearGradient(colors: [.black, .black.opacity(0)], startPoint: .top, endPoint: .bottom)
                        .frame(height: 36)
                    Color.clear.frame(height: 56)
                }
            )
        }
        .overlay(alignment: .bottom) { bar() }
    }
}

// MARK: - Action bar with inline confirmation
//
// A single click NEVER deletes: the primary button turns into
// [Cancel | Confirm] (glass morph). Confirm only arms after 0.6 s
// (a double click doesn't get through) and the confirmation expires in 10 s.

struct ActionBarModel {
    var caption: String
    var detail: String
    var primary: String
    var primaryTint: Color?
    var primaryEnabled: Bool
    var busy: Bool
    var confirmTitle: String
    var confirmDetail: String
    var confirmVerb: String
    var confirmTint: Color
    var success: Bool
}

struct ActionBar: View {
    let model: ActionBarModel
    let onPrimary: () -> Void        // when it does NOT ask for confirmation (e.g. refresh)
    let needsConfirmation: Bool
    let onConfirm: () -> Void
    var startConfirming = false      // DEBUG: screenshots of the confirmation state

    @State private var confirming = false
    @State private var armed = false
    @State private var expiry: Task<Void, Never>?
    @Namespace private var glass
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 4) {
                    if model.success && !confirming {
                        Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
                    }
                    Text(confirming ? model.confirmTitle : model.caption)
                        .font(TypeScale.captionStrong)
                        .lineLimit(1)
                }
                Text(confirming ? model.confirmDetail : model.detail)
                    .font(TypeScale.caption)
                    .foregroundStyle(confirming ? AnyShapeStyle(model.confirmTint) : AnyShapeStyle(.secondary))
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .transition(.opacity)

            TatuGlassContainer(spacing: 6) {
                HStack(spacing: 6) {
                    if confirming {
                        Button("Cancel") { setConfirming(false) }
                            .buttonStyle(TatuGlassButtonStyle())
                            .keyboardShortcut(.cancelAction)
                            .tatuGlassID("cancel", in: glass)
                        Button(model.confirmVerb) {
                            setConfirming(false)
                            onConfirm()
                        }
                        .buttonStyle(TatuGlassButtonStyle(tint: model.confirmTint))
                        .disabled(!armed)
                        .tatuGlassID("primary", in: glass)
                        .accessibilityHint("Performs the real action")
                    } else {
                        Button {
                            if needsConfirmation { setConfirming(true) } else { onPrimary() }
                        } label: {
                            HStack(spacing: 6) {
                                if model.busy { ProgressView().controlSize(.mini).tint(.white) }
                                Text(model.primary).monospacedDigit()
                            }
                        }
                        .buttonStyle(TatuGlassButtonStyle(tint: model.primaryTint))
                        .disabled(!model.primaryEnabled)
                        .tatuGlassID("primary", in: glass)
                    }
                }
            }
        }
        .padding(.horizontal, Metrics.gutter)
        .padding(.bottom, 12)
        .animation(reduceMotion ? nil : Motion.morph, value: confirming)
        .onChange(of: model.primaryEnabled) { _, enabled in
            if !enabled { setConfirming(false) } // the preview changed: a stale confirmation is void
        }
        .onAppear { if startConfirming { setConfirming(true) } }
        .onDisappear { expiry?.cancel() }
    }

    private func setConfirming(_ on: Bool) {
        expiry?.cancel()
        armed = false
        confirming = on
        guard on else { return }
        expiry = Task { @MainActor in
            try? await Task.sleep(nanoseconds: 600_000_000)
            guard !Task.isCancelled else { return }
            armed = true
            try? await Task.sleep(nanoseconds: 9_400_000_000)
            guard !Task.isCancelled else { return }
            confirming = false
        }
    }
}
