import SwiftUI

/// What tatu has done on this machine (oplog). Previews are hidden by
/// default: the app does a dry-run on every open and they would bury the actions.
struct HistoryView: View {
    @EnvironmentObject private var store: TatuStore
    let back: () -> Void
    @State private var includePreviews = false
    /// Grouping/sorting/parsing dates is expensive with a large log: only redo it
    /// when the records or the filter change — not on every render.
    @State private var days: [HistoryDay] = []
    @State private var realCount = 0

    private struct GroupKey: Hashable { let loadedAt: Date?; let previews: Bool }

    var body: some View {
        let records = store.history.value ?? []

        DetailScreen(title: "History", subtitle: subtitle(realCount), onBack: back,
                     onRefresh: { Task { await store.loadHistory() } },
                     refreshing: store.history.isLoading) {
            if let error = store.history.error, store.history.value == nil {
                ErrorNote(message: error) { Task { await store.loadHistory() } }
            } else if store.history.value == nil {
                LoadingRows()
            } else if days.isEmpty {
                EmptyNote(symbol: "clock",
                          title: includePreviews ? "Nothing recorded yet" : "No cleanup done yet",
                          detail: includePreviews
                            ? "tatu's operations show up here."
                            : emptyDetail(previews: records.count - realCount))
            } else {
                ForEach(days) { day in
                    GroupHeader(title: day.title, trailing: Fmt.count(day.records.count, "record", "records"))
                    ContentGroup {
                        LazyVStack(spacing: 0) { // up to 300 rows with previews on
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
                Toggle("Include previews", isOn: $includePreviews)
                    .toggleStyle(.switch)
                    .controlSize(.mini)
                    .font(TypeScale.caption)
                Spacer()
                Button("Show in Finder") { OpLog.reveal() }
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
        guard previews > 0 else { return "When you clean something, it shows up here." }
        return "When you clean something, it shows up here. There \(previews == 1 ? "is" : "are") already \(Fmt.count(previews, "recorded preview", "recorded previews")) — turn on “Include previews” to see \(previews == 1 ? "it" : "them")."
    }

    private func subtitle(_ real: Int) -> String {
        guard store.history.value != nil else { return "Loading…" }
        return real == 0 ? "No real actions yet" : Fmt.count(real, "real action", "real actions")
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
        case "permanent": base = "Deleted"
        case "trash": base = "Moved to the Trash"
        case "skipped": base = "Kept"
        default: base = "Preview"
        }
        guard let reason = record.reason, !reason.isEmpty else { return base }
        return base + " · " + Self.reason(reason)
    }

    static func reason(_ r: String) -> String {
        switch r {
        case "whitelist": return "whitelist"
        case "orphan": return "app leftover"
        case "purge:artifact": return "project artifact"
        default:
            if r.hasPrefix("leftover:") { return "app data" }
            if r.hasPrefix("refused") { return "refused by the guard" }
            return r
        }
    }
}
