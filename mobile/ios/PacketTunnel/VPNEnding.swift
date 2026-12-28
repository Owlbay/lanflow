// Why the tunnel ended, kept in the App Group for the app to read, and what to
// tell the user of it: package iosvpn (ending.go) has the files, and the app
// decides which reason is told, and how, in its language (vpn-notices.json).
// Nothing but the reason's number goes into a file.

import Foundation
import notify

/// The extension's side of the files. One for each run of the tunnel.
final class VPNEnding {
    struct Notice {
        let id, title, body: String
    }

    /// iosvpn.NoticeKey.
    static let noticeID = "conn"

    private let group: URL
    private let lock = NSLock()
    private var run: [String: Any] = [:]

    private var file: URL { group.appendingPathComponent("vpn-end.json") }

    init(group: URL) { self.group = group }

    static var current: VPNEnding? {
        FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: AppFront.group).map(VPNEnding.init)
    }

    /// Forgets the run before, but for a notification of its end, which stands
    /// until the VPN is up ("left"). A start that fails leaves nothing else: the
    /// app has its error.
    func begin() {
        lock.lock()
        defer { lock.unlock() }
        let was = read("vpn-end.json")
        run = [:]
        if was["told"] as? Bool == true || was["left"] as? Bool == true {
            run["left"] = true
            write()
        } else {
            try? FileManager.default.removeItem(at: file)
        }
    }

    /// The tunnel is up. Without an end later, the extension was killed. Returns
    /// whether a notification of an end before is left, which is to go now.
    func up() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard run["reason"] == nil else { return false } // stopped meanwhile
        let left = run.removeValue(forKey: "left") != nil
        save([:])
        return left
    }

    /// The tunnel ends for reason (NEProviderStopReason). Returns what to tell
    /// the user, nil for nothing.
    func end(reason: Int) -> Notice? {
        lock.lock()
        defer { lock.unlock() }
        save(["reason": reason])
        guard let n = read("vpn-notices.json")[String(reason)] as? [String: Any],
              let id = n["id"] as? String, let title = n["title"] as? String, let body = n["body"] as? String
        else { return nil }
        return Notice(id: id, title: title, body: body)
    }

    /// The user was notified.
    func told() {
        lock.lock()
        defer { lock.unlock() }
        save(["told": true])
    }

    private func read(_ name: String) -> [String: Any] {
        guard let data = try? Data(contentsOf: group.appendingPathComponent(name)) else { return [:] }
        return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] ?? [:]
    }

    private func save(_ more: [String: Any]) {
        if run["run"] == nil {
            run["run"] = UUID().uuidString
            run["since"] = Int(Date().timeIntervalSince1970)
        }
        run.merge(more) { $1 }
        write()
    }

    private func write() {
        guard let data = try? JSONSerialization.data(withJSONObject: run) else { return }
        try? data.write(to: file, options: .atomic)
    }
}

/// Whether the app is in front, where it tells the user itself: the state of a
/// Darwin notification that the app keeps (LanflowFront in the app). The system
/// drops it with the app's process, so one that was killed is never in front.
enum AppFront {
    static let group = Bundle.main.object(forInfoDictionaryKey: "LanflowAppGroup") as? String ?? ""

    static var isInFront: Bool { state(of: group + ".front") == 1 }

    static func state(of name: String) -> UInt64 {
        var token: Int32 = 0
        guard notify_register_check(name, &token) == 0 else { return 0 }
        defer { notify_cancel(token) }
        var state: UInt64 = 0
        return notify_get_state(token, &state) == 0 ? state : 0
    }
}

/// A callback that is called once, by whoever comes first.
final class Once {
    private let lock = NSLock()
    private var fn: ((Bool) -> Void)?

    init(_ fn: @escaping (Bool) -> Void) { self.fn = fn }

    func call(_ value: Bool) {
        lock.lock()
        let fn = self.fn
        self.fn = nil
        lock.unlock()
        fn?(value)
    }
}
