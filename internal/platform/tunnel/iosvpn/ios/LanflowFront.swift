import UIKit
import notify

/// Tells the packet tunnel whether the app is in front, where the app itself
/// says that the VPN went down (AppFront in mobile/ios/PacketTunnel). It is in
/// front until it is in the background, as for the app's own notices
/// (Shell.inFront).
enum LanflowFront {
    private static var token = NOTIFY_TOKEN_INVALID

    static func watch() {
        let group = Bundle.main.object(forInfoDictionaryKey: "LanflowAppGroup") as? String ?? ""
        // Kept for as long as the app runs: the state goes with it.
        guard !group.isEmpty, notify_register_check(group + ".front", &token) == NOTIFY_STATUS_OK else { return }
        set(UIApplication.shared.applicationState != .background)
        let center = NotificationCenter.default
        center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: nil) { _ in set(false) }
        center.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil, queue: nil) { _ in set(true) }
    }

    private static func set(_ front: Bool) { notify_set_state(token, front ? 1 : 0) }
}
