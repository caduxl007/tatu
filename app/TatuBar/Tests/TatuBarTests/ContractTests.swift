import XCTest
@testable import TatuBar

/// The app depends on the CLI's JSON (CLAUDE.md: "--json output paths must stay
/// stable"). The fixtures are REAL binary output, anonymized.
func fixture(_ name: String) throws -> Data {
    let url = try XCTUnwrap(Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures"))
    return try Data(contentsOf: url)
}

final class ContractTests: XCTestCase {
    func testCleanPlanDecodesAndSplits() throws {
        let plan = try TatuJSON.decode(CleanPlanDTO.self, from: fixture("clean"))
        XCTAssertTrue(plan.dryRun)
        XCTAssertGreaterThan(plan.totalFreed, 0)
        XCTAssertEqual(plan.active.map(\.target.id), ["yarn-cache", "user-cache"])
        XCTAssertEqual(plan.active.first?.target.path, "~/Library/Caches/Yarn")
        XCTAssertEqual(Set(plan.protected.map(\.target.id)), ["arc-cache", "evil"])
        XCTAssertEqual(plan.protected.first { $0.target.id == "arc-cache" }?.protectionReason, "on your whitelist")
        XCTAssertEqual(plan.empty.map(\.target.id), ["npm-cache"])
    }

    func testPurgeDecodesEligibilityAndIdle() throws {
        let p = try TatuJSON.decode(PurgeDTO.self, from: fixture("purge"))
        XCTAssertEqual(p.eligible.count, 2)
        XCTAssertEqual(p.excluded.count, 1)
        XCTAssertEqual(p.eligibleTotal, p.eligible.reduce(0) { $0 + $1.size })
        XCTAssertEqual(p.eligible[0].idleDays, 16) // 1383249786641382 ns
        XCTAssertEqual(p.eligible[0].projectName, "web")
        XCTAssertEqual(p.excluded[0].friendlyReason, "recently used")
    }

    func testOrphansDecode() throws {
        let o = try TatuJSON.decode(OrphansDTO.self, from: fixture("orphans"))
        XCTAssertEqual(o.orphans.count, 3)
        XCTAssertEqual(o.orphans[0].bundleID, "com.exemplo.editor")
        XCTAssertEqual(o.orphans[0].kindLabel, "Container")
    }

    func testStatusDecodesDisk() throws {
        let s = try TatuJSON.decode(StatusSnapshotDTO.self, from: fixture("status"))
        let disk = try XCTUnwrap(s.disks.first)
        XCTAssertGreaterThan(disk.totalBytes, disk.freeBytes)
        XCTAssertEqual(s.host, "Mac-de-Teste.local")
    }

    func testHistoryDecodesGoTimestamps() throws {
        let h = try TatuJSON.decode([HistoryRecord].self, from: fixture("history"))
        XCTAssertEqual(h.count, 4)
        // Go emits nanoseconds ("…30.768646-03:00"), a short fraction, or none
        for r in h { XCTAssertNotNil(r.date, r.time) }
    }
}

final class FormattingTests: XCTestCase {
    let now = Date(timeIntervalSince1970: 1_800_000_000)

    func testRelative() {
        XCTAssertEqual(Fmt.relative(now.addingTimeInterval(-20), now: now), "just now")
        XCTAssertEqual(Fmt.relative(now.addingTimeInterval(-120), now: now), "2 min ago")
        XCTAssertEqual(Fmt.relative(now.addingTimeInterval(-3 * 3600), now: now), "3 h ago")
        XCTAssertEqual(Fmt.relative(now.addingTimeInterval(-2 * 86400), now: now), "2 days ago")
        XCTAssertEqual(Fmt.relative(now.addingTimeInterval(-86400), now: now), "1 day ago")
    }

    func testIdle() {
        XCTAssertEqual(Fmt.idle(days: 1), "idle for 1 day")
        XCTAssertEqual(Fmt.idle(days: 16), "idle for 16 days")
    }

    func testCountNouns() {
        XCTAssertEqual(Fmt.count(1, "location", "locations"), "1 location")
        XCTAssertEqual(Fmt.count(11, "location", "locations"), "11 locations")
    }
}

final class HistoryTests: XCTestCase {
    func testRealOnlyByDefaultNewestFirstGroupedByDay() throws {
        let recs = try TatuJSON.decode([HistoryRecord].self, from: fixture("history"))
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "America/Sao_Paulo")!
        let now = try XCTUnwrap(TatuDate.parse("2026-11-19T21:00:00-03:00"))

        let real = HistoryDay.group(recs, includePreviews: false, now: now, calendar: cal)
        XCTAssertEqual(real.map(\.title), ["Yesterday"])
        XCTAssertEqual(real[0].records.map(\.mode), ["skipped", "permanent"]) // newest first

        let all = HistoryDay.group(recs, includePreviews: true, now: now, calendar: cal)
        XCTAssertEqual(all.map(\.title), ["Today", "Yesterday"])
    }
}

/// Go encodes an empty slice as `null` ("orphans": null with no orphans,
/// empty history = null). The app must not break on the happy path of "nothing".
final class NullArrayTests: XCTestCase {
    func testNullArraysDecodeAsEmpty() throws {
        let o = try TatuJSON.decode(OrphansDTO.self, from: Data(#"{"dry_run":true,"orphans":null,"freed":0}"#.utf8))
        XCTAssertEqual(o.orphans.count, 0)
        let p = try TatuJSON.decode(PurgeDTO.self, from: Data(#"{"dry_run":true,"older_than":"1w","artifacts":null,"total":0}"#.utf8))
        XCTAssertEqual(p.artifacts.count, 0)
        let h = try TatuJSON.decode(HistoryList.self, from: Data("null\n".utf8))
        XCTAssertEqual(h.records.count, 0)
    }
}

final class BytesPartsTests: XCTestCase {
    func testSplitsValueAndUnit() {
        let p = Fmt.bytesParts(106_700_000_000)
        XCTAssertFalse(p.value.isEmpty)
        XCTAssertEqual(p.unit, "GB")
        XCTAssertFalse(p.value.contains("GB"))
    }
}

/// Readable summary: 1 decimal place below 100, whole number above; en-US
/// decimal point; base 1000 like Finder.
final class BytesFormatTests: XCTestCase {
    func testHumanPrecision() {
        XCTAssertEqual(Fmt.bytes(107_520_000_000), "108 GB")
        XCTAssertEqual(Fmt.bytes(494_380_000_000), "494 GB")
        XCTAssertEqual(Fmt.bytes(14_604_662_887), "14.6 GB")
        XCTAssertEqual(Fmt.bytes(9_816_298_636), "9.8 GB")
        XCTAssertEqual(Fmt.bytes(1_000_000_000), "1 GB")
        XCTAssertEqual(Fmt.bytes(285_000_000), "285 MB")
        XCTAssertEqual(Fmt.bytes(12_345), "12 KB")
        XCTAssertEqual(Fmt.bytes(82), "82 B")
        XCTAssertEqual(Fmt.bytes(0), "0 KB")
        XCTAssertEqual(Fmt.bytes(2_100_000_000_000), "2.1 TB")
        XCTAssertEqual(Fmt.bytesParts(14_604_662_887).value, "14.6")
    }
}

final class OrphanLabelTests: XCTestCase {
    func testLocationLabelFollowsFolderNotCLIKind() throws {
        let o = try TatuJSON.decode(OrphansDTO.self, from: Data(#"""
        {"dry_run":true,"freed":3,"orphans":[
          {"path":"/Users/t/Library/WebKit/com.a.b","kind":"container","size":1},
          {"path":"/Users/t/Library/Containers/com.c.d","kind":"container","size":2},
          {"path":"/Users/t/Library/Preferences/com.e.f.plist","kind":"preference","size":3}]}
        """#.utf8))
        let byID = Dictionary(uniqueKeysWithValues: o.orphans.map { ($0.bundleID, $0.locationLabel) })
        XCTAssertEqual(byID, ["com.a.b": "Web data", "com.c.d": "Container", "com.e.f": "Preferences"])
    }
}

final class HistoryDayIdentityTests: XCTestCase {
    /// The ID was the title ("Nov 19"): the same day in different years
    /// collided in the ForEach (rows swapped/vanished in the list).
    func testSameDayInDifferentYearsHasDistinctIDs() throws {
        let recs = try TatuJSON.decode([HistoryRecord].self, from: Data(#"""
        [{"time":"2025-11-19T10:00:00-03:00","mode":"permanent","action":"removed","path":"/a","bytes":1},
         {"time":"2026-11-19T10:00:00-03:00","mode":"permanent","action":"removed","path":"/b","bytes":1}]
        """#.utf8))
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "America/Sao_Paulo")!
        let now = try XCTUnwrap(TatuDate.parse("2026-11-25T12:00:00-03:00"))
        let days = HistoryDay.group(recs, includePreviews: false, now: now, calendar: cal)
        XCTAssertEqual(days.count, 2)
        XCTAssertNotEqual(days[0].id, days[1].id)
    }
}
