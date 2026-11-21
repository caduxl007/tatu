import SwiftUI

/// O que o tatu fez nesta máquina (oplog). Prévias ficam escondidas por
/// padrão: o app faz dry-run a cada abertura e elas soterrariam as ações.
struct HistoryView: View {
    @EnvironmentObject private var store: TatuStore
    let back: () -> Void
    @State private var includePreviews = false
    /// Agrupar/ordenar/parsear datas é caro com o log grande: só refaz
    /// quando os registros ou o filtro mudam — não a cada renderização.
    @State private var days: [HistoryDay] = []
    @State private var realCount = 0

    private struct GroupKey: Hashable { let loadedAt: Date?; let previews: Bool }

    var body: some View {
        let records = store.history.value ?? []

        DetailScreen(title: "Histórico", subtitle: subtitle(realCount), onBack: back,
                     onRefresh: { Task { await store.loadHistory() } },
                     refreshing: store.history.isLoading) {
            if let error = store.history.error, store.history.value == nil {
                ErrorNote(message: error) { Task { await store.loadHistory() } }
            } else if store.history.value == nil {
                LoadingRows()
            } else if days.isEmpty {
                EmptyNote(symbol: "clock",
                          title: includePreviews ? "Nada registrado ainda" : "Nenhuma limpeza feita ainda",
                          detail: includePreviews
                            ? "As operações do tatu aparecem aqui."
                            : emptyDetail(previews: records.count - realCount))
            } else {
                ForEach(days) { day in
                    GroupHeader(title: day.title, trailing: Fmt.count(day.records.count, "registro", "registros"))
                    ContentGroup {
                        LazyVStack(spacing: 0) { // até 300 linhas com prévias ligadas
                            ForEach(Array(day.records.enumerated()), id: \.element.id) { i, r in
                                if i > 0 { InsetDivider(leading: 36) }
                                HistoryRow(record: r)
                            }
                        }
                    }
                }
            }
        } bar: {
            HStack {
                Toggle("Incluir prévias", isOn: $includePreviews)
                    .toggleStyle(.switch)
                    .controlSize(.mini)
                    .font(TypeScale.caption)
                Spacer()
                Button("Mostrar no Finder") { OpLog.reveal() }
                    .buttonStyle(TatuGlassButtonStyle())
            }
            .padding(.horizontal, Metrics.gutter)
            .padding(.bottom, 12)
        }
        .task {
            if store.history.value == nil || store.history.updatedAt == nil {
                await store.loadHistory()
            }
        }
        .task(id: GroupKey(loadedAt: store.history.updatedAt, previews: includePreviews)) {
            let records = store.history.value ?? []
            days = HistoryDay.group(records, includePreviews: includePreviews, now: store.clock())
            realCount = records.filter { !$0.isPreview }.count
        }
    }

    private func emptyDetail(previews: Int) -> String {
        guard previews > 0 else { return "Quando você limpar algo, aparece aqui." }
        return "Quando você limpar algo, aparece aqui. Já há \(Fmt.count(previews, "prévia registrada", "prévias registradas")) — ligue “Incluir prévias” para ver."
    }

    private func subtitle(_ real: Int) -> String {
        guard store.history.value != nil else { return "Carregando…" }
        return real == 0 ? "Nenhuma ação real ainda" : Fmt.count(real, "ação real", "ações reais")
    }
}

struct HistoryRow: View {
    let record: HistoryRecord

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: symbol)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(tint)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 1) {
                Text(Fmt.path(record.path))
                    .font(TypeScale.path)
                    .lineLimit(1)
                    .truncationMode(.head)
                Text(label)
                    .font(TypeScale.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 6)
            VStack(alignment: .trailing, spacing: 1) {
                if record.bytes > 0 {
                    Text(Fmt.bytes(record.bytes)).font(TypeScale.amount).monospacedDigit()
                }
                if let d = record.date {
                    Text(Fmt.time(d)).font(TypeScale.caption).foregroundStyle(.tertiary).monospacedDigit()
                }
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .accessibilityElement(children: .combine)
    }

    private var symbol: String {
        switch record.mode {
        case "permanent": return "trash.fill"
        case "trash": return "trash"
        case "skipped": return "lock.shield"
        default: return "eye"
        }
    }

    private var tint: Color {
        switch record.mode {
        case "permanent": return Tone.shell
        case "trash": return Tone.slate
        case "skipped": return Tone.clay
        default: return .secondary
        }
    }

    private var label: String {
        let base: String
        switch record.mode {
        case "permanent": base = "Apagado"
        case "trash": base = "Movido para a Lixeira"
        case "skipped": base = "Mantido"
        default: base = "Prévia"
        }
        guard let reason = record.reason, !reason.isEmpty else { return base }
        return base + " · " + Self.reason(reason)
    }

    static func reason(_ r: String) -> String {
        switch r {
        case "whitelist": return "whitelist"
        case "orphan": return "sobra de app"
        case "purge:artifact": return "artifact de projeto"
        default:
            if r.hasPrefix("leftover:") { return "dado do app" }
            if r.hasPrefix("refused") { return "recusado pelo guardião" }
            return r
        }
    }
}
