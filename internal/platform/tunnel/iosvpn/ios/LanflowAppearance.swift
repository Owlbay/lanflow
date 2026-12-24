import UIKit

/// The appearance the app's settings chose, for the time before Go draws and
/// for every window iOS connects again: MyGo gives it to the window that is
/// there when the setting changes, so one that comes later, or comes back
/// after iOS took it in the background, would follow the system.
enum LanflowAppearance {
    private static let key = "LanflowAppearance"

    /// The token Bg (internal/view/env/tokens.go), light and dark, which
    /// the launch screen shows too: TestLaunchBackground keeps them equal.
    private static let ground = UIColor { traits in
        traits.userInterfaceStyle == .dark
            ? UIColor(rgba: 0x111113FF)
            : UIColor(rgba: 0xF2F2F4FF)
    }

    /// Keeps the setting: "light", "dark", or anything else for the system's.
    static func keep(_ value: String) {
        UserDefaults.standard.set(value, forKey: key)
    }

    private static var style: UIUserInterfaceStyle {
        switch UserDefaults.standard.string(forKey: key) {
        case "light": return .light
        case "dark": return .dark
        default: return .unspecified
        }
    }

    /// Dresses the app's window whenever one appears. Without a queue the
    /// observer runs inside makeKeyAndVisible, before anything of the window
    /// is on screen.
    static func watch() {
        NotificationCenter.default.addObserver(
            forName: UIWindow.didBecomeVisibleNotification, object: nil, queue: nil
        ) { note in
            // The keyboard's and other windows of the system are not ours.
            guard let window = note.object as? UIWindow,
                  let root = window.rootViewController, root === Host.shared.root else { return }
            window.overrideUserInterfaceStyle = style
            window.backgroundColor = ground
            root.view.backgroundColor = ground
        }
    }
}
