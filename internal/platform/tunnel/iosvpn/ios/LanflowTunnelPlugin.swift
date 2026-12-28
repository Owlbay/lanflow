import Foundation
import NetworkExtension
import UIKit

/// The system VPN of Lanflow's packet tunnel extension
/// (<app>/PlugIns/PacketTunnel.appex), for package iosvpn: one
/// NETunnelProviderManager, made when the user is asked to allow the VPN,
/// started, stopped and messaged.
///
/// Methods: "state" → {"state": "none", "off" or "on"}, "allow" →
/// {"allowed"}, "enable", "start", "stop", "status" → {"status"}, "message"
/// {"data": JSON text} → {"data": JSON text}, "wifi" → {"vpn", "ssid"},
/// "settings". Only "allow" has iOS ask the user, and only "allow" and
/// "enable" save anything; "start" fails with the code "NoVPN" while the
/// configuration is not there or not enabled. Event
/// "status" {"status", "error"?} on every change. The App Group paths Go
/// finds itself (group_ios.go): the service needs them before the app runs.
///
/// An app's plugin is made as the app launches, before its window, so this
/// one also gives the window its appearance (LanflowAppearance), whose
/// method is "appearance" {"value"}.
final class LanflowTunnelPlugin: MyGoPlugin {
    private var manager: NETunnelProviderManager?
    private var observer: NSObjectProtocol?

    private var providerID: String { (Bundle.main.bundleIdentifier ?? "") + ".PacketTunnel" }

    init() {
        LanflowAppearance.watch()
        LanflowFront.watch()
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "appearance":
            LanflowAppearance.keep(args["value"] as? String ?? "")
            reply(.success(nil))
        case "status":
            // A failed query is an error, not "invalid": that would say that
            // there is no VPN.
            load { manager, error in
                if let error {
                    reply(.failure(PluginFailure("Config", error.localizedDescription)))
                    return
                }
                reply(.success(["status": Self.name(manager?.connection.status ?? .invalid)]))
            }
        case "state":
            load { manager, error in
                if let error {
                    reply(.failure(PluginFailure("Config", error.localizedDescription)))
                    return
                }
                // Off: the user has chosen another VPN, or that one took over.
                reply(.success(["state": manager.map { $0.isEnabled ? "on" : "off" } ?? "none"]))
            }
        case "allow":
            load { [weak self] manager, error in
                if let error {
                    reply(.failure(PluginFailure("Config", error.localizedDescription)))
                    return
                }
                if manager != nil {
                    reply(.success(["allowed": true]))
                    return
                }
                self?.save(NETunnelProviderManager()) { error in
                    guard let error else {
                        reply(.success(["allowed": true]))
                        return
                    }
                    if Self.refused(error) {
                        reply(.success(["allowed": false]))
                    } else {
                        reply(.failure(PluginFailure("Config", error.localizedDescription)))
                    }
                }
            }
        case "enable":
            load { [weak self] manager, error in
                guard let self, let manager, !manager.isEnabled else {
                    reply(error.map { .failure(PluginFailure("Config", $0.localizedDescription)) } ?? .success(nil))
                    return
                }
                self.save(manager) { error in
                    reply(error.map { .failure(PluginFailure("Config", $0.localizedDescription)) } ?? .success(nil))
                }
            }
        case "settings":
            guard let url = URL(string: UIApplication.openSettingsURLString) else { return reply(.success(nil)) }
            UIApplication.shared.open(url) { _ in reply(.success(nil)) }
        case "start":
            load { manager, error in
                if let error {
                    reply(.failure(PluginFailure("Config", error.localizedDescription)))
                    return
                }
                guard let manager, manager.isEnabled else {
                    reply(.failure(PluginFailure("NoVPN", "the VPN is not allowed, or not enabled")))
                    return
                }
                do {
                    try manager.connection.startVPNTunnel(options: nil)
                    reply(.success(nil))
                } catch {
                    reply(.failure(PluginFailure("Start", error.localizedDescription)))
                }
            }
        case "stop":
            load { manager, _ in
                manager?.connection.stopVPNTunnel()
                reply(.success(nil))
            }
        case "message":
            let text = args["data"] as? String ?? "{}"
            load { manager, _ in
                guard let session = manager?.connection as? NETunnelProviderSession,
                      session.status == .connected || session.status == .reasserting else {
                    reply(.failure(PluginFailure("NotRunning", "the VPN is not connected")))
                    return
                }
                do {
                    try session.sendProviderMessage(Data(text.utf8)) { data in
                        guard let data else {
                            reply(.failure(PluginFailure("NoAnswer", "the tunnel did not answer")))
                            return
                        }
                        reply(.success(["data": String(decoding: data, as: UTF8.self)]))
                    }
                } catch {
                    reply(.failure(PluginFailure("Message", error.localizedDescription)))
                }
            }
        case "wifi":
            // iOS tells the name to an app that has a VPN configuration, so
            // without one it is not even asked for.
            load { manager, error in
                if let error {
                    reply(.failure(PluginFailure("Config", error.localizedDescription)))
                    return
                }
                guard manager != nil else {
                    reply(.success(["vpn": false, "ssid": ""]))
                    return
                }
                NEHotspotNetwork.fetchCurrent { network in
                    let ssid = network?.ssid ?? ""
                    DispatchQueue.main.async { reply(.success(["vpn": true, "ssid": ssid])) }
                }
            }
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    /// load finds Lanflow's VPN configuration, nil while there is none, and
    /// watches its status. It neither makes nor changes one.
    private func load(_ done: @escaping (NETunnelProviderManager?, Error?) -> Void) {
        NETunnelProviderManager.loadAllFromPreferences { [weak self] managers, error in
            DispatchQueue.main.async {
                guard let self else { return }
                if let error {
                    done(nil, error)
                    return
                }
                let existing = managers?.first {
                    ($0.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == self.providerID
                }
                if let existing { self.watch(existing) }
                done(existing, nil)
            }
        }
    }

    /// save saves m as Lanflow's VPN configuration, enabled; for a new one iOS
    /// asks the user to allow it. It does not start the VPN.
    private func save(_ m: NETunnelProviderManager, _ done: @escaping (Error?) -> Void) {
        let proto = NETunnelProviderProtocol()
        proto.providerBundleIdentifier = providerID
        proto.serverAddress = "Lanflow"
        proto.disconnectOnSleep = false
        m.protocolConfiguration = proto
        m.localizedDescription = "Lanflow"
        m.isEnabled = true
        m.saveToPreferences { error in
            DispatchQueue.main.async { done(error) }
        }
    }

    /// refused reports whether error is the user's no to a new configuration:
    /// iOS has no code of its own for it, and the one it gives, for any
    /// configuration it could not write, has the reason in its text alone.
    private static func refused(_ error: Error) -> Bool {
        let e = error as NSError
        return e.domain == NEVPNErrorDomain && e.code == NEVPNError.configurationReadWriteFailed.rawValue
    }

    private func watch(_ m: NETunnelProviderManager) {
        if manager === m, observer != nil { return }
        if let observer { NotificationCenter.default.removeObserver(observer) }
        manager = m
        observer = NotificationCenter.default.addObserver(
            forName: .NEVPNStatusDidChange, object: m.connection, queue: .main
        ) { [weak self] _ in
            self?.statusChanged(m.connection)
        }
    }

    private func statusChanged(_ connection: NEVPNConnection) {
        let status = connection.status
        guard status == .disconnected || status == .invalid else {
            PluginHost.emit("lanflowtunnel", "status", ["status": Self.name(status)])
            return
        }
        // Why it went down: the extension's start error, the user turning
        // it off in Settings, another VPN taking over.
        connection.fetchLastDisconnectError { error in
            DispatchQueue.main.async {
                var event: [String: Any] = ["status": Self.name(status)]
                if let error { event["error"] = error.localizedDescription }
                PluginHost.emit("lanflowtunnel", "status", event)
            }
        }
    }

    static func name(_ s: NEVPNStatus) -> String {
        switch s {
        case .invalid: return "invalid"
        case .disconnected: return "disconnected"
        case .connecting: return "connecting"
        case .connected: return "connected"
        case .reasserting: return "reasserting"
        case .disconnecting: return "disconnecting"
        @unknown default: return "unknown"
        }
    }
}
