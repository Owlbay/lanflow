// Plays the packet tunnel for TestExtensionEnds: `run <group> <step>...`, each
// step a call of VPNEnding, whose answer it prints on a line of its own.
import Foundation
import notify

setvbuf(stdout, nil, _IOLBF, 0)
var args = Array(CommandLine.arguments.dropFirst())
let ending = VPNEnding(group: URL(fileURLWithPath: args.removeFirst()))
var front: Int32 = 0
for step in args {
    let part = step.split(separator: ":", maxSplits: 1).map(String.init)
    switch part[0] {
    case "begin": ending.begin(); print("begin")
    case "up": print(ending.up() ? "up, takes the notification away" : "up")
    case "end":
        let n = ending.end(reason: Int(part[1])!)
        print(n.map { "\($0.id)|\($0.title)|\($0.body)" } ?? "nothing")
    case "told": ending.told(); print("told")
    case "front": // as the app does; read as the extension does
        let name = "com.lanflow.test.front.\(getpid())"
        notify_register_check(name, &front)
        let before = AppFront.state(of: name)
        notify_set_state(front, 1)
        let during = AppFront.state(of: name)
        notify_cancel(front)
        print(before, during, AppFront.state(of: name))
    default: fatalError(step)
    }
}
