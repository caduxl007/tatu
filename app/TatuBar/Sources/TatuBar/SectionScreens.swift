import SwiftUI

// MARK: - Copy and color per section (the vocabulary stays the same through the flow:
// "Clean 30 GB" → confirm "Clean" → "30 GB freed")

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
            return SectionCopy(title: "Caches", verb: "Clean", running: "Cleaning…",
                               consequence: "Deletes permanently",
                               detail: "Apps recreate these caches", tint: Tone.shell)
        case .projects:
            return SectionCopy(title: "Projects", verb: "Delete", running: "Deleting…",
                               consequence: "Deletes permanently",
                               detail: "Rebuild with install or build", tint: Tone.shell)
        case .orphans:
            return SectionCopy(title: "Removed apps", verb: "Move", running: "Moving…",
                               consequence: "Goes to the Trash",
                               detail: "You can restore it from there", tint: Tone.slate)
        }
    }
}

extension TatuStore {
    /// Action bar state machine (ADR-018: only confirms a fresh preview).
    func actionBar(_ s: Section, itemCount: Int) -> (model: ActionBarModel, confirms: Bool) {
        let copy = SectionCopy.of(s)
        let confirmTitle: String
        let confirmDetail: String
        switch s {
        case .caches: (confirmTitle, confirmDetail) = ("Confirm cleanup?", "Skips the Trash")
        case .projects: (confirmTitle, confirmDetail) = ("Confirm deletion?", "Skips the Trash")
        case .orphans: (confirmTitle, confirmDetail) = ("Move \(Fmt.count(itemCount, "item", "items"))?", "They go to the Trash")
        }
        var m = ActionBarModel(caption: copy.consequence, detail: copy.detail, primary: "",
                               primaryTint: nil, primaryEnabled: false, busy: false,
                               confirmTitle: confirmTitle, confirmDetail: confirmDetail, confirmVerb: copy.verb,
                               confirmTint: copy.tint, success: false)

        if case .done(s, let msg) = outcome {
            m.caption = msg
            m.detail = "Logged in the history"
            m.success = true
        } else if case .failed(s, let msg) = outcome {
            m.caption = "Did not finish: \(msg)"
            m.detail = "Check the history for what was done"
        }

        if case .running(s) = outcome {
            m.primary = copy.running
            m.busy = true
            m.primaryTint = copy.tint
            return (m, false)
        }
        if isLoading(s) && amount(s) == nil {
            m.primary = "Measuring…"
            m.busy = true
            return (m, false)
        }
        if error(s) != nil {
            m.primary = "Try again"
            m.primaryEnabled = true
            return (m, false)
        }
        guard let amount = amount(s) else { return (m, false) }
        if amount == 0 {
            m.primary = "Nothing to \(copy.verb.lowercased())"
            return (m, false)
        }
        if !previewIsFresh(s) {
            m.primary = "Refresh preview"
            m.primaryEnabled = !isLoading(s)
            m.busy = isLoading(s)
            if !m.success {
                m.caption = "Preview " + (updatedAt(s).map { Fmt.relative($0, now: clock()) } ?? "outdated")
                m.detail = "Refresh to see the current state"
            }
            return (m, false)
        }
        m.primary = "\(copy.verb) \(Fmt.bytes(amount))"
        m.primaryTint = copy.tint
        m.primaryEnabled = canAct(s)
        return (m, true)
    }
}

/// Common structure: header, content (or error), action bar.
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
            // re-evaluates periodically: the preview expires after 5 min without interaction
            // and the button has to turn into "Refresh preview" by itself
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
                    EmptyNote(symbol: "checkmark.seal", title: "Caches all clear",
                              detail: "No known cache has content right now.")
                } else {
                    list(plan)
                }
            } else {
                LoadingRows()
            }
        }
    }

    private func subtitle(_ plan: CleanPlanDTO?) -> String {
        guard let plan else { return "Measuring…" }
        return "\(Fmt.bytes(plan.totalFreed)) in \(Fmt.count(plan.active.count, "location", "locations"))"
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
            GroupHeader(title: "Left out")
            ContentGroup {
                ForEach(Array(plan.protected.enumerated()), id: \.element.id) { i, item in
                    if i > 0 { InsetDivider(leading: 36) }
                    ProtectedRow(title: item.target.label, reason: item.protectionReason ?? "")
                }
            }
        }
        if !plan.empty.isEmpty {
            Text("Empty: " + plan.empty.map(\.target.label).joined(separator: ", "))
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
        .accessibilityLabel("Measuring")
    }
}

// MARK: - Projects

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
                    EmptyNote(symbol: "leaf", title: "Nothing idle for more than \(store.purgeAge.label)",
                              detail: "Active projects are left out. Pick a shorter period to see more.")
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
        guard let p else { return "Measuring…" }
        return "\(Fmt.bytes(p.eligibleTotal)) in \(Fmt.count(p.eligible.count, "artifact", "artifacts")) · \(Fmt.count(p.projectCount, "project", "projects"))"
    }

    private var ageControl: some View {
        HStack(spacing: 8) {
            Text("Idle for more than").font(TypeScale.body).foregroundStyle(.secondary)
            Picker("Minimum age", selection: Binding(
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
                Text("Left out (\(p.excluded.count))")
                    .font(TypeScale.captionStrong)
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 4)
            .padding(.top, 14)
        }
    }
}

// MARK: - Removed apps

struct OrphansView: View {
    @EnvironmentObject private var store: TatuStore
    let back: () -> Void

    var body: some View {
        let o = store.orphans.value
        SectionScreen(section: .orphans, subtitle: subtitle(o), itemCount: o?.orphans.count ?? 0, back: back) {
            Text("Files from apps that are no longer installed, found by exact bundle ID. Apple apps are never included.")
                .font(TypeScale.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 4)
                .padding(.bottom, 10)
            if let o {
                if o.orphans.isEmpty {
                    EmptyNote(symbol: "checkmark.seal", title: "No leftovers",
                              detail: "No files from uninstalled apps found.")
                } else {
                    list(o)
                }
            } else {
                LoadingRows()
            }
        }
    }

    private func subtitle(_ o: OrphansDTO?) -> String {
        guard let o else { return "Measuring…" }
        let total = o.orphans.reduce(0) { $0 + $1.size }
        return "\(Fmt.bytes(total)) in \(Fmt.count(o.orphans.count, "leftover", "leftovers"))"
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

// MARK: - DEBUG environment (screenshots of the confirmation state)

private struct PreviewConfirmingKey: EnvironmentKey { static let defaultValue = false }
extension EnvironmentValues {
    var previewConfirming: Bool {
        get { self[PreviewConfirmingKey.self] }
        set { self[PreviewConfirmingKey.self] = newValue }
    }
}
