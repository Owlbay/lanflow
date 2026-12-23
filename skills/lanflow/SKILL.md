---
name: lanflow
description: Manage the Lanflow (澜流) proxy client running on this computer through its MCP tools or the `lanflow ctl` command — check status, switch nodes, route a domain through a node or group, update subscriptions, change settings, diagnose sites that do not load and fix DNS leaks. Use when the user asks about their proxy, VPN-like connectivity, 澜流/Lanflow, Mihomo/Clash rules, nodes or subscriptions.
---

# Lanflow (澜流)

Lanflow is a desktop proxy client built on Mihomo (Clash Meta). It runs on the user's Mac or PC; you reach it through the `lanflow` MCP server (preferred) or the `lanflow ctl` command line. Both talk to the running app over a private local socket and pass the same permission checks: `lanflow ctl` run by you (not by a person at a terminal) asks the user before writing exactly as the MCP tools do, so it is never a way around a refusal. If a call says Lanflow is not running, ask the user to open it — do not try to start it yourself.

## Tools

Names are the MCP tool names; `lanflow ctl` equivalents in brackets.

**Look (read-only)**
- `status` [`ctl status`] — core state, system proxy, TUN, mode, port, current subscription.
- `diagnose` [`ctl diag`, `ctl diag --run`] — overall snapshot with findings; `run: true` re-tests sites and leaks first.
- `proxies` [`ctl proxies list [group]`] — groups, their selection, every node's last delay (ms; 0 = untested, -1 = failed).
- `subscriptions` [`ctl sub list`] — subscriptions without their links.
- `rules`, `custom_rules`, `rule_providers`, `test_rule` [`ctl rule test <host>`] — which rule and proxy chain a host takes.
- `settings` [`ctl config get [Path]`] — settings, redacted. `effective_dns`, `net_info`, `sites`, `leak_check`, `exit_routes`, `you`, `traffic_stats`, `app_logs`.
- Measurements that change nothing: `test_proxy_delay`, `test_group_delay`, `test_all_delays`, `test_sites`, `run_leak_check`, `dns_query`, `probe_ip`, `probe_unlock`, `refresh_network`.

**Change (asks the user the first time, audited, undoable)**

The user answers in Lanflow: just this time, always, or deny. "Always" covers the small changes only.
- `select_proxy` [`ctl proxies select <group> <node>`] — on a url-test / fallback group this fixes the node; `unfix_proxy` [`ctl proxies unfix <group>`] returns it to automatic selection. `set_mode` [`ctl mode set rule|global|direct`], `set_main_group`.
- `save_custom_rule`, `delete_custom_rule`, `move_custom_rule` [`ctl rule add <TYPE> <payload> <target> [--dry-run]`].
- `patch_settings` [`ctl config set <Path> <value> [--dry-run]`, `ctl config apply <file> [--dry-run]`] — change settings field by field, e.g. `{"Mode":"rule","Advanced":{"ipv6":true}}`; name fields as `settings` returns them, and send a list whole (it replaces the stored one; masked entries such as `user:***` stand for the stored ones). `dryRun: true` returns the diff only. Patching `TUN`/`TUNStack`/`TUNSetDNS`, `DNS.*`, `MixedPort` and the other ports, `AllowLAN` and the LAN address and authentication lists, `AutoSystemProxy` and `Advanced.pac*`, `Advanced.tun*`/`dns*`/`interfaceName`, `SSIDRules`/`SSIDDefaultSub` or the `Geo` database URLs is a high-impact change (below). `CorePath`, `CoreVersion`, `CoreChannel`, `CoreAutoInstall`, `DownloadMirror`, `WebDAV`, `Feedback`, `Sync` and `Probe` (which sources and lists the detection page uses, and whether it records history) cannot be patched: the user sets those in Lanflow.
- `update_subscription` / `update_all_subscriptions` [`ctl sub update [--all]`].

**High-impact changes (the user confirms once per session, even after "always"; with `lanflow ctl`, every command)**
- Subscriptions: `import_subscription_url` [`ctl sub add <url|-> [--name] [--use]`; `-` reads the link from standard input], `use_subscription` [`ctl sub use`].
- Overrides: `save_override`, `save_override_entry`, `delete_override_entry`.
- Core and switches: `start_core`, `stop_core`, `restart_core`, `set_system_proxy`, `set_tun`.
- `apply_config_file` without `dryRun` (see lanflow.yaml below).
- `patch_settings` of the settings listed above, and `undo` of any high-impact change.

Say what you are about to do before calling one of these, so the confirmation in Lanflow does not surprise the user. There is no tool that imports a subscription from a local file; the user does that in Lanflow.

**Undo and audit**
- `undo` [`ctl undo`] — reverts the latest write (settings, custom rules, overrides, node selection, current subscription). A setting the user changed again after that write is left alone and named in the result. `audit_log` [`ctl audit`] lists recent writes.

**Composite (prefer these)**
- `route_domain` — make a domain go through a node, group, DIRECT or REJECT: rule test → rule → diff → apply → verify (`verified`: the domain hits that very custom rule and goes to the target). Supports `dry_run`.
- `diagnose_site` — why one site does not load: rule, chain, DNS answer, exit node delay, findings.
- `switch_node` — select a node in a group (or the fastest after testing) and measure it.
- `search` — find where something lives before reading or changing it: one query over the tools, proxy groups and nodes, subscriptions, custom and runtime rules, rule providers, overrides and every settings field by its path (the names `patch_settings` takes). Each hit names the tool to use next. Runtime rules are named as the config spells them (`DOMAIN-SUFFIX`); the core spelling (`DomainSuffix`) matches too. Use it when you do not know a node's exact name, which setting controls something, or which tool does a job.

Sensitive reads (`connections`, `logs`, `subscription_raw`, `runtime_config`) need the user's approval in Lanflow for this session; ask only when the task really needs them.

## Standard flow

1. **Look**: `status` (and `diagnose` when something is wrong); `search` when you need a name or a setting's path. Read names exactly as returned — node and group names are often Chinese with emoji.
2. **Preview**: use `dry_run` / `dryRun` (or `--dry-run`) and show the user the diff for any settings or rule change that is not a plain node switch.
3. **Apply**: make the smallest change that does the job. The first write from you makes Lanflow ask the user (just this time / always / deny), and each session's first high-impact change asks again (allow / deny; through `lanflow ctl` the user may also allow those for good); the request shows your process, and the audit log records it. If denied, stop and tell the user — do not retry or look for another route (switching between the MCP tools and `lanflow ctl` does not change the answer).
4. **Verify**: `test_rule` for routing, `test_proxy_delay` / `switch_node` for nodes, `diagnose_site` or `test_sites` for reachability. Report what changed and that `undo` reverts it.

## Common requests

- **"Make X go through node/group Y"** → `proxies` to find the exact name → `route_domain {domain, target, dry_run: true}` → show the diff → `route_domain {domain, target}` → report `verified`, the exit node and its delay. Use `rule_type: DOMAIN` for one exact host, the default DOMAIN-SUFFIX for a site and its subdomains. To send a site direct, target `DIRECT`.
- **"Switch to a faster node" / "the current node is slow"** → `switch_node {group}` (empty `node` picks the fastest); name a specific node only if the user asked for it.
- **"Update my subscription"** → `update_subscription` (current one) or `update_all_subscriptions`; then `subscriptions` to report `UpdatedAt` and `LastError`. Never ask for or print the subscription link.
- **"X does not load"** → `diagnose_site {host}`; act on its findings: core stopped → `start_core`; neither system proxy nor TUN on → offer `set_system_proxy`; exit node fails → `switch_node`; wrong route → `route_domain`; DNS empty → check `effective_dns` and `dns_query`.
- **DNS leak** → `run_leak_check` then `leak_check`. If DNS leaks while the system proxy is used, the usual fix is TUN (`set_tun true`; needs the privileged helper — if it is missing, tell the user to install it in Lanflow) or letting Lanflow take over DNS: `patch_settings {"DNS":{"TakeOver":true}, dryRun:true}`, show the diff, apply, re-run the leak check. For IPv6 leaks, report the finding's advice; do not disable IPv6 system-wide.
- **Mode** → `set_mode rule` is the normal mode; `global` sends everything through the main group, `direct` turns the proxy off for all traffic. Say which one you set.

## Editing lanflow.yaml (configuration sync)

When the user has turned on 配置同步 (Settings › Sync › Configuration Sync), the whole configuration also lives in one declarative file, `lanflow.yaml`, in the sync folder. `config_sync_status` [`ctl config sync status`] gives its `Path`, whether the last change loaded, and the error with its line when it did not.

You may edit that file directly (settings, `overrides`, `customRules`, `subscriptions`); the structure is described by `docs/schema/lanflow.schema.json`, and a missing key means the default value. Lanflow notices the change within a few seconds and validates it (the file's own rules and `mihomo -t` on the composed config). A change it cannot verify — any edit made outside Lanflow, including yours, since it carries no valid `encryption.mac` — is not loaded on its own: `config_sync_status` shows state `pending`, and the user confirms it in Lanflow's window (agents cannot; loading the pending sync file through `apply_config_file` is refused). Once confirmed it loads hot, by reloading the core, or by restarting it, as each change needs. An invalid change is refused and nothing changes; read `config_sync_status` afterwards and fix the line it names. To preview first, write your version to another `.yaml` file in the same folder as `lanflow.yaml` and call `apply_config_file {path, dryRun: true}` [`ctl config sync apply <file> --dry-run`], which returns the diff; without `dryRun` it loads that file the same way (undoable; a high-impact change, so the user confirms it). Through MCP, and through `lanflow ctl` run by a script or an agent rather than a person at a terminal, the path must be empty (the sync file itself) or a `.yaml` file in that folder; other paths are refused. A file that would change a setting agents cannot patch (`CoreChannel`, `CoreAutoInstall`, `DownloadMirror`, `WebDAV`, `Feedback`, …) is refused too, dry runs excepted: the user loads that one in Lanflow.

- Keep `format: 1`. Subscription links are written `keychain:sub-<id>`, or `enc:v1:…` when the user encrypts them with a sync passphrase; never replace a reference or an `enc:` value with the real link, never edit or move `enc:` values or the `encryption` block, and never put links, passwords or tokens into the file. The passphrase is entered in Lanflow's window only.
- Machine-local items (TUN, the core path, interface names, UI state, agent grants, the sync setting, the detection settings `Probe`) are not in the file and are ignored if you add them.
- Local-file subscriptions, aggregate subscriptions and aggregate templates are not in `lanflow.yaml`; they travel in the data bundle (`data/` next to it, or a `.lanflow` file; see `docs/data-bundle.md`). The only data-bundle call open to you is `DataBundlePlan`, which is read-only: it compares this machine with the sync folder and writes nothing. Applying a plan, exporting and importing `.lanflow` files write data or need a passphrase, so they are not offered to agents; send the user to Settings › Sync › Configuration Sync.
- Lanflow rewrites the file in its canonical form after loading it, so comments you add are not kept.

## Never

- Never export, reveal or ask for subscription links or node credentials (`subscription_raw`, `runtime_config` only when the user explicitly needs them and approves).
- Never turn off safety checks: do not weaken leak protection, aTrust compatibility, LAN authentication or strict routing to "make it work".
- Never touch the privileged helper, the root certificate or HTTPS decryption, the core binary, backups or WebDAV credentials — these are not offered to agents; send the user to Lanflow's settings instead.
- Never delete subscriptions or reset statistics. Do not loop retries after a refusal; one clear explanation is better.
