import SwiftUI

// MARK: - Texto e cor por seção (o vocabulário não muda no fluxo:
// "Limpar 30 GB" → confirmar "Limpar" → "30 GB liberados")

struct SectionCopy {
    let title: String
    let verb: String
    let running: String
    let consequence: String
    let detail: String
    let tint: Color

    static func of(_ s: Section) -> SectionCopy {
        switch s {
        case .caches:
            return SectionCopy(title: "Caches", verb: "Limpar", running: "Limpando…",
                               consequence: "Apaga para sempre",
                               detail: "Os apps recriam esses caches", tint: Tone.shell)
        case .projects:
            return SectionCopy(title: "Projetos", verb: "Apagar", running: "Apagando…",
                               consequence: "Apaga para sempre",
                               detail: "Recrie com install ou build", tint: Tone.shell)
        case .orphans:
            return SectionCopy(title: "Apps removidos", verb: "Mover", running: "Movendo…",
                               consequence: "Vai para a Lixeira",
                               detail: "Dá para recuperar de lá", tint: Tone.slate)
        }
    }
}

extension TatuStore {
    /// Máquina de estados da barra de ação (ADR-018: só confirma prévia fresca).
    func actionBar(_ s: Section, itemCount: Int) -> (model: ActionBarModel, confirms: Bool) {
        let copy = SectionCopy.of(s)
        let confirmTitle: String
        let confirmDetail: String
        switch s {
        case .caches: (confirmTitle, confirmDetail) = ("Confirma a limpeza?", "Não passa pela Lixeira")
        case .projects: (confirmTitle, confirmDetail) = ("Confirma apagar?", "Não passa pela Lixeira")
        case .orphans: (confirmTitle, confirmDetail) = ("Mover \(Fmt.count(itemCount, "item", "itens"))?", "Vão para a Lixeira")
        }
        var m = ActionBarModel(caption: copy.consequence, detail: copy.detail, primary: "",
                               primaryTint: nil, primaryEnabled: false, busy: false,
                               confirmTitle: confirmTitle, confirmDetail: confirmDetail, confirmVerb: copy.verb,
                               confirmTint: copy.tint, success: false)

        if case .done(s, let msg) = outcome {
            m.caption = msg
            m.detail = "Registrado no histórico"
            m.success = true
        } else if case .failed(s, let msg) = outcome {
            m.caption = "Não concluiu: \(msg)"
            m.detail = "Veja o histórico para o que foi feito"
        }

        if case .running(s) = outcome {
            m.primary = copy.running
            m.busy = true
            m.primaryTint = copy.tint
            return (m, false)
        }
        if isLoading(s) && amount(s) == nil {
            m.primary = "Medindo…"
            m.busy = true
            return (m, false)
        }
        if error(s) != nil {
            m.primary = "Tentar de novo"
            m.primaryEnabled = true
            return (m, false)
        }
        guard let amount = amount(s) else { return (m, false) }
        if amount == 0 {
            m.primary = "Nada a \(copy.verb.lowercased())"
            return (m, false)
        }
        if !previewIsFresh(s) {
            m.primary = "Atualizar prévia"
            m.primaryEnabled = !isLoading(s)
            m.busy = isLoading(s)
            if !m.success {
                m.caption = "Prévia " + (updatedAt(s).map { Fmt.relative($0, now: clock()) } ?? "antiga")
                m.detail = "Atualize para ver o estado de agora"
            }
            return (m, false)
        }
        m.primary = "\(copy.verb) \(Fmt.bytes(amount))"
        m.primaryTint = copy.tint
        m.primaryEnabled = canAct(s)
        return (m, true)
    }
}

/// Estrutura comum: cabeçalho, conteúdo (ou erro), barra de ação.
struct SectionScreen<Content: View>: View {
    let section: Section
    let subtitle: String
    let itemCount: Int
    let back: () -> Void
    @ViewBuilder var content: () -> Content
    @EnvironmentObject private var store: TatuStore
    @Environment(\.previewConfirming) private var previewConfirming

    var body: some View {
        DetailScreen(title: SectionCopy.of(section).title, subtitle: subtitle, onBack: back,
                     onRefresh: { Task { await store.refresh(section) } },
                     refreshing: store.isLoading(section) || store.outcome == .running(section)) {
            if let error = store.error(section), store.amount(section) == nil {
                ErrorNote(message: error) { Task { await store.refresh(section) } }
            } else {
                content()
            }
        } bar: {
            // reavalia periodicamente: a prévia vence aos 5 min sem interação
            // e o botão precisa virar "Atualizar prévia" sozinho
            TimelineView(.periodic(from: .now, by: 15)) { _ in
                let bar = store.actionBar(section, itemCount: itemCount)
                ActionBar(model: bar.model,
                      onPrimary: { Task { await store.refresh(section) } },
                      needsConfirmation: bar.confirms,
                      onConfirm: { Task { await store.perform(section) } },
                      startConfirming: previewConfirming && bar.confirms)
            }
        }
        .onDisappear { if case .running = store.outcome {} else { store.clearOutcome() } }
    }
}

// MARK: - Caches

struct CachesView: View {
    @EnvironmentObject private var store: TatuStore
    let back: () -> Void

    var body: some View {
        let plan = store.caches.value
        SectionScreen(section: .caches, subtitle: subtitle(plan), itemCount: plan?.active.count ?? 0, back: back) {
            if let plan {
                if plan.active.isEmpty {
                    EmptyNote(symbol: "checkmark.seal", title: "Caches em dia",
                              detail: "Nenhum cache conhecido com conteúdo agora.")
                } else {
                    list(plan)
                }
            } else {
                LoadingRows()
            }
        }
    }

    private func subtitle(_ plan: CleanPlanDTO?) -> String {
        guard let plan else { return "Medindo…" }
        return "\(Fmt.bytes(plan.totalFreed)) em \(Fmt.count(plan.active.count, "local", "locais"))"
    }

    @ViewBuilder
    private func list(_ plan: CleanPlanDTO) -> some View {
        let biggest = Double(plan.active.first?.size ?? 1)
        ContentGroup {
            ForEach(Array(plan.active.enumerated()), id: \.element.id) { i, item in
                if i > 0 { InsetDivider(leading: 36) }
                HStack(alignment: .top, spacing: 10) {
                    Image(systemName: Self.symbol(item.target.kind))
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(.secondary)
                        .frame(width: 18, height: 18)
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(alignment: .firstTextBaseline) {
                            Text(item.target.label).font(TypeScale.row).lineLimit(1)
                            Spacer(minLength: 8)
                            Text(Fmt.bytes(item.size)).font(TypeScale.amount).monospacedDigit()
                        }
                        Text(item.target.path)
                            .font(TypeScale.path)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        ProportionBar(fraction: Double(item.size) / biggest)
                            .padding(.top, 2)
                    }
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 8)
                .accessibilityElement(children: .combine)
            }
        }
        if !plan.protected.isEmpty {
            GroupHeader(title: "Ficam de fora")
            ContentGroup {
                ForEach(Array(plan.protected.enumerated()), id: \.element.id) { i, item in
                    if i > 0 { InsetDivider(leading: 36) }
                    ProtectedRow(title: item.target.label, reason: item.protectionReason ?? "")
                }
            }
        }
        if !plan.empty.isEmpty {
            Text("Vazios: " + plan.empty.map(\.target.label).joined(separator: ", "))
                .font(TypeScale.caption)
                .foregroundStyle(.tertiary)
                .padding(.horizontal, 4)
                .padding(.top, 10)
        }
    }

    static func symbol(_ kind: String) -> String {
        switch kind {
        case "dev-cache": return "hammer"
        case "browser": return "globe"
        case "logs": return "doc.text"
        case "trash": return "trash"
        default: return "square.stack.3d.up"
        }
    }
}

struct ProtectedRow: View {
    let title: String
    let reason: String
    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "lock.shield")
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(Tone.slate)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(TypeScale.body).lineLimit(1).truncationMode(.middle)
                Text(reason).font(TypeScale.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .accessibilityElement(children: .combine)
    }
}

struct LoadingRows: View {
    var body: some View {
        ContentGroup {
            ForEach(0..<4, id: \.self) { i in
                if i > 0 { InsetDivider(leading: 8) }
                VStack(alignment: .leading, spacing: 6) {
                    RoundedRectangle(cornerRadius: 3).fill(Color.primary.opacity(0.08)).frame(width: 140, height: 10)
                    RoundedRectangle(cornerRadius: 3).fill(Color.primary.opacity(0.05)).frame(width: 220, height: 8)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(10)
            }
        }
        .accessibilityLabel("Medindo")
    }
}

// MARK: - Projetos

struct ProjectsView: View {
    @EnvironmentObject private var store: TatuStore
    let back: () -> Void
    @State private var showExcluded = false

    var body: some View {
        let p = store.projects.value
        SectionScreen(section: .projects, subtitle: subtitle(p), itemCount: p?.eligible.count ?? 0, back: back) {
            ageControl
            if let p {
                if p.eligible.isEmpty {
                    EmptyNote(symbol: "leaf", title: "Nada parado há mais de \(store.purgeAge.label)",
                              detail: "Projetos ativos ficam de fora. Escolha um prazo menor para ver mais.")
                } else {
                    list(p)
                }
                excluded(p)
            } else {
                LoadingRows()
            }
        }
    }

    private func subtitle(_ p: PurgeDTO?) -> String {
        guard let p else { return "Medindo…" }
        return "\(Fmt.bytes(p.eligibleTotal)) em \(Fmt.count(p.eligible.count, "artifact", "artifacts")) · \(Fmt.count(p.projectCount, "projeto", "projetos"))"
    }

    private var ageControl: some View {
        HStack(spacing: 8) {
            Text("Parados há mais de").font(TypeScale.body).foregroundStyle(.secondary)
            Picker("Idade mínima", selection: Binding(
                get: { store.purgeAge },
                set: { age in Task { await store.setPurgeAge(age) } })) {
                ForEach(PurgeAge.allCases) { Text($0.label).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .controlSize(.small)
            .disabled(store.projects.isLoading)
        }
        .padding(.horizontal, 4)
        .padding(.bottom, 10)
    }

    @ViewBuilder
    private func list(_ p: PurgeDTO) -> some View {
        let biggest = Double(p.eligible.first?.size ?? 1)
        ContentGroup {
            LazyVStack(spacing: 0) {
                ForEach(Array(p.eligible.enumerated()), id: \.element.id) { i, a in
                    if i > 0 { InsetDivider(leading: 8) }
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(a.projectName).font(TypeScale.row).lineLimit(1)
                            Chip(text: a.name)
                            Spacer(minLength: 8)
                            Text(Fmt.bytes(a.size)).font(TypeScale.amount).monospacedDigit()
                        }
                        HStack(spacing: 4) {
                            Text(a.projectParent).font(TypeScale.path).lineLimit(1).truncationMode(.head)
                            Text("·")
                            Text(Fmt.idle(days: a.idleDays)).font(TypeScale.caption).fixedSize()
                        }
                        .foregroundStyle(.secondary)
                        ProportionBar(fraction: Double(a.size) / biggest).padding(.top, 2)
                    }
                    .padding(.horizontal, 8)
                    .padding(.vertical, 8)
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    @ViewBuilder
    private func excluded(_ p: PurgeDTO) -> some View {
        if !p.excluded.isEmpty {
            DisclosureGroup(isExpanded: $showExcluded) {
                ContentGroup {
                    ForEach(Array(p.excluded.enumerated()), id: \.element.id) { i, a in
                        if i > 0 { InsetDivider(leading: 36) }
                        ProtectedRow(title: "\(a.projectName)/\(a.name)", reason: a.friendlyReason)
                    }
                }
                .padding(.top, 6)
            } label: {
                Text("Ficam de fora (\(p.excluded.count))")
                    .font(TypeScale.captionStrong)
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 4)
            .padding(.top, 14)
        }
    }
}

// MARK: - Apps removidos

struct OrphansView: View {
    @EnvironmentObject private var store: TatuStore
    let back: () -> Void

    var body: some View {
        let o = store.orphans.value
        SectionScreen(section: .orphans, subtitle: subtitle(o), itemCount: o?.orphans.count ?? 0, back: back) {
            Text("Arquivos de apps que não estão mais instalados, achados pelo bundle ID exato. Nada de apps da Apple.")
                .font(TypeScale.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 4)
                .padding(.bottom, 10)
            if let o {
                if o.orphans.isEmpty {
                    EmptyNote(symbol: "checkmark.seal", title: "Sem sobras",
                              detail: "Nenhum arquivo de app desinstalado encontrado.")
                } else {
                    list(o)
                }
            } else {
                LoadingRows()
            }
        }
    }

    private func subtitle(_ o: OrphansDTO?) -> String {
        guard let o else { return "Medindo…" }
        let total = o.orphans.reduce(0) { $0 + $1.size }
        return "\(Fmt.bytes(total)) em \(Fmt.count(o.orphans.count, "sobra", "sobras"))"
    }

    private func list(_ o: OrphansDTO) -> some View {
        ContentGroup {
            LazyVStack(spacing: 0) {
                ForEach(Array(o.orphans.enumerated()), id: \.element.id) { i, item in
                    if i > 0 { InsetDivider(leading: 8) }
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(item.bundleID).font(TypeScale.body).lineLimit(1).truncationMode(.middle)
                            Text("\(item.locationLabel) · \(Fmt.path((item.path as NSString).deletingLastPathComponent))")
                                .font(TypeScale.path)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                                .truncationMode(.head)
                        }
                        Spacer(minLength: 8)
                        Text(Fmt.bytes(item.size))
                            .font(TypeScale.amount)
                            .monospacedDigit()
                            .foregroundStyle(item.size < 100_000 ? .secondary : .primary)
                    }
                    .padding(.horizontal, 8)
                    .padding(.vertical, 7)
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }
}

// MARK: - Ambiente de DEBUG (screenshots do estado de confirmação)

private struct PreviewConfirmingKey: EnvironmentKey { static let defaultValue = false }
extension EnvironmentValues {
    var previewConfirming: Bool {
        get { self[PreviewConfirmingKey.self] }
        set { self[PreviewConfirmingKey.self] = newValue }
    }
}
