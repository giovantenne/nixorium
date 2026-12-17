# Nixorium management architecture

This document describes the management architecture and the boundaries that
implementation must preserve. Code and tests define current behavior; manual
VM and physical qualification requirements remain separate. Historical
execution plans are not specifications.

## Baseline and implementation state

Nixorium already has a sound declarative core:

- `lib.mkLab` turns a typed site configuration into NixOS hosts (one system
  per class of identical client computers, [ADR 0033](adr/0033-client-classes.md)),
  netboot outputs, helper applications, and an offline installer.
- `labMeta` is a versioned, non-secret operational interface. Shell helpers
  consume it through Nix evaluation instead of parsing Nix source.
- `deploymentStatus` reports configuration blockers without making the
  standalone public example unevaluable.
- a private deployment owns identities, network values, password hashes,
  public keys, assets, and site modules while the public repository owns
  reusable behavior;
- the installer bundle preserves the deployment's locked inputs and produces
  the same client derivation without client internet access.

At the start of this design, the administrator edited Nix, generated three key
pairs, invoked builds, ran Harmonia and PXE in two terminals, temporarily
changed an address with `ip`, chose a client identity by numeric argument, and
invoked Colmena directly. The management command, structured settings,
first-run reconciliation, secure key handling, reviewed controller apply, and
managed Harmonia service are now implemented. PXE preparation is systemd-owned
and records immutable artifacts/client closures. Transactional PXE networking
and systemd-owned listeners are also implemented. The public lifecycle now
performs confirmed start, idempotent stop, explicit recovery, and typed state
reconciliation through both CLI and the first task-oriented TUI screen. Local
guided client enrollment now consumes immutable inventory and enforces reviewed
disk installation. Revision-bound client deployment now has CLI and TUI
plan/apply workflows with mandatory build-first ordering, streamed/private
logs, explicit retry state, and bounded typed log browsing. Updates and richer
recovery are now implemented through bounded update discovery, reviewed
plan/apply, fail-visible two-file recovery, and the shared CLI/TUI operations.
System/package-base updates have a separate input adapter and policy while
sharing the reviewed storage and controller workflow. They preserve every
non-nixpkgs lock node and require explicit acknowledgement for channel changes.
Compatibility advice never authorizes bypassing evaluation/build failures;
see [ADR 0020](adr/0020-autonomous-package-base-updates.md) and
[the complete operator journey](updates.md).
Guided software changes now use a curated pinned catalog, evaluated client
scopes, candidate validation, and a token-bound atomic `lab-software.json`
writer. An optional deployment-owned `nixoriumSoftwarePresets` output supplies
versioned software profiles. The application resolves every selected package,
preserves existing scopes, and creates one additive candidate and one
content-bound review; catalog, package-resolution, declaration-file, or token
drift rejects apply. The CLI remains declaration-only and never writes the
catalog, modules, or lock. A successful TUI save can continue into the ordinary client selector
with the exact affected identities, but client deployment still has its own
fresh revision-bound plan and confirmation. Software also exposes an explicit
state snapshot: controller evidence comes from the matching durable activation
record and active closure, while client currency comes from authenticated live
observations. Historical deployment records are never promoted to current
state. Git recording and client deployment remain separate operations.
Reviewed client shutdown and restart now use the same CLI/TUI application service,
evaluated identities, session observations, expiring review, shared client
operation lock, and fixed SSH requests without claiming physical power state or
a completed reboot. The teacher-facing dashboard reaches only inventory,
Internet and these power operations through a group-private local worker. The
worker retains the fixed administrator-owned deployment and SSH identity;
neither the repository nor general management callbacks are delegated.
Later reviewed workflows follow the same plan/confirm/apply shape: reviewed
client host-key rotation, the declaration-only student workspace editor, local
support export ([contract](support-report.md)), deployment template reset
([guide](deployment-template-reset.md)), removal of old system generations
([ADR 0022](adr/0022-reviewed-generation-cleanup.md)), recovery of interrupted
operations ([ADR 0023](adr/0023-reviewed-recovery-of-interrupted-operations.md),
confirmation per [ADR 0026](adr/0026-proportionate-confirmation-for-recovery.md)),
encrypted controller backups
([ADR 0024](adr/0024-encrypted-controller-backups.md), supplemented by
[private Git recovery](adr/0025-private-git-lab-backups.md)) and discard of mistaken
uncommitted Git changes.
See the [administrator guide](../templates/site/README.md) for operator
procedures. Record manual VM and physical evidence separately.

Important constraints in the current implementation are:

- `masterDhcpIp` is an initial selection hint; managed preparation binds an
  observed unambiguous address to the session and iPXE passes it to the
  installer, while ambiguous multi-address interfaces fail closed;
- PXE listeners are owned by a controller-only systemd service; preparation is
  a fixed administrator-owned systemd action and Harmonia is controller-only
  and systemd-owned, while the old foreground helper remains an advanced
  compatibility app;
- the internal PXE network transition now has persistent session state and
  boot/explicit recovery and is ordered before the listener; CLI and TUI call
  the same confirmed start/stop/recover application operations;
- the client installer shows hardware, constrains host selection to embedded
  inventory, revalidates and exactly confirms the target disk, and reports
  progress/result; duplicate probing is intentionally best-effort and does not
  coordinate simultaneous installers;
- the controller bootstrap resolves one immutable upstream revision for its
  template, installer, layout and initial lock, installs an evaluable
  placeholder deployment, and the resumable first-run application reconciles
  configuration after reboot;
- the firewall admits product ports only on the configured laboratory
  interface, with controller-only rules for Harmonia and PXE;
- the student identity is excluded from the `networkmanager` group and denied
  all NetworkManager polkit actions, while teacher and admin retain management
  access and NetworkManager continues providing system connectivity;
- the `nixorium-classroom` group can connect only to the controller's local
  classroom worker. The teacher is a member, the student is not, and the
  mode-0700 deployment remains owned by `admin`. The worker exposes a closed
  typed protocol for inventory, Internet and client power actions rather than
  a shell, repository path override, arbitrary address or systemd unit;

## Architectural goals and invariants

The management system has three layers:

```text
terminal UI and human-readable CLI rendering
                    |
typed application/domain operations
                    |
Nix, Git, systemd, networking, SSH, and filesystem adapters
```

The TUI never owns operational logic and never scrapes the human-readable CLI.
CLI commands and the TUI call the same Go application services. Domain results
are typed values that may be rendered as terminal text or stable versioned
JSON. Long-running operations emit structured progress events.

The following invariants apply to every milestone:

1. The private Git deployment remains the declarative source of truth.
2. Runtime observations come from the operating system, not only marker files.
3. Public code never absorbs site identities, keys, network values, or policy.
4. Client installation and normal deployment require no client internet.
5. Destructive and disruptive actions require an explicit preview and
   confirmation; read-only commands do not require root.
6. Commands are executed with argument arrays, never by interpolating input
   into a shell program.
7. Operations are idempotent or report precisely why a repeated invocation is
   unsafe. Interrupted operations are reconciled from actual state.
8. Plaintext passwords and private keys never enter Git, Nix expressions,
   store paths, logs, process arguments, or world-readable temporary files.

## Management application

The application is a Go executable named `nixorium`. Go provides a small
deployable binary, explicit process execution, straightforward unit testing,
and good Nix packaging. Bubble Tea is used only in the presentation package.
The domain and adapter packages have no Bubble Tea dependency.

The frontend uses the aligned v2 Bubble Tea, Bubbles, and Lip Gloss family.
Reusable presentation components query whether the terminal background is
light or dark, add color only as a secondary cue, and render width-aware key
help. Bubbles list/input/progress/viewport primitives may manage interaction
state, but operational state continues to arrive only through typed
application callbacks.

The dashboard home presents typed local status above four operator areas.
Arrow keys plus Enter are the discoverable primary navigation; task-local
shortcuts appear only in their owning area. Shared semantic styles make
title, sections, descriptions, and ready/attention/failure states visually
distinct on light and dark terminals while preserving explicit textual labels.
All routine screens reuse this hierarchy and the official width-adaptive help
component instead of defining independent color or key-hint conventions.
Mutating workflows terminate in compact typed result states. Presentation maps
each result only to existing typed navigation callbacks—for example Git review,
bounded logs, retry/review, further editing, or dashboard. The computer
installation flow is the explicit orchestration exception: presentation chains
only typed settings, key, controller, method-selection and installation
callbacks. PXE stops before its network mutation; USB/SSH stops before its
content-bound disk mutation. Both require the exact confirmation owned by their
typed plan.
All non-terminal dashboard wait states reuse one background-aware official
Bubbles spinner. It provides liveness only: the accompanying authored activity
label describes the work, while spinner state is never treated as operational
progress or success evidence.
PXE is the deliberate exception to a terminal result screen because it manages
a live multi-step mode. Its view derives one recommended next step and the
available controls from typed preparation and lifecycle state; it does not
advance the mode or infer client installation from presentation state.

The Bubble Tea root owns terminal size/theme, global help, top-level
navigation, message routing and the guard that prevents leaving a running
mutation. Feature state is held by explicit models for Software, Computers,
Deployment, Shutdown, Installation/PXE, Settings, Controller activation,
Update/Package Base and Maintenance. Software, Deployment and Shutdown emit
typed intents that the root maps to injected application callbacks; async
controller and PXE progress identities stay inside their owning model so a
message from an older job cannot update the current operation. Cross-feature
continuations pass only typed reports or target identities, never cursors,
scroll positions or confirmation text.

The administrative dashboard opens using saved setup fields, local Git and
service state only. Nix evaluation, including `labMeta`, may resolve a complete
student workspace and must stay outside this initial path. The startup report
is explicitly unchecked. Before selecting clients, a cancellable inventory
read supplies evaluated identities; failures keep the originating view and late
responses cannot resume cancelled actions. Software and single-host deployment
follow-ups use the same inventory boundary. Reviewed operations retain their
complete validation independently of navigation.

The CLI composition root parses arguments, resolves the deployment and selects
a command family. Family handlers live in the `commands_*.go` files (for
example software, workspace, operations, setup, install, internet, recovery,
backup, cleanup, host trust and support); reviewed apply boundaries live in
`command_apply.go`. These handlers select application managers and
renderers, while adapters retain filesystem, process and privilege effects.

The initial package layout is:

```text
cmd/nixorium/           command parsing, family handlers and dependency composition
internal/domain/        statuses, findings, plans, state transitions
internal/app/           use cases and orchestration interfaces
internal/adapters/      exec, filesystem, Git, Nix, systemd, network adapters
internal/presentation/  text, JSON, and Bubble Tea renderers
modules/management.nix  executable, services, policy, and first-run discovery
```

The first increment installs the executable only on the controller. Repository
discovery prefers an explicit `--repo`, then `NIXORIUM_REPO`, the current
directory when it contains `flake.nix`, and finally
`~/nixorium-deployment`.

Adapters receive validated values such as a deployment root, host selector, or
service name. They construct fixed executable/argument arrays and return
captured structured results. Domain tests use fakes; integration tests exercise
the real adapters in isolated repositories or NixOS VMs.

Every non-interactive command supports `--json`. JSON responses have a top
level schema version, operation, status, findings or data, and optional next
actions. Exit status is zero for a successfully completed operation, including
a status report containing warnings; it is nonzero for invalid invocation,
failed operation, or a doctor report containing errors. Exact exit semantics
are documented with each command before stabilization.

## Command model

The compact command surface is:

```text
nixorium                    open the TUI
nixorium setup              resume first-run setup
nixorium status             summarize controller and deployment state
nixorium doctor             run actionable diagnostics
nixorium config             review or change managed settings
nixorium hosts              inspect configured machines
nixorium deploy             build and deploy selected machines
nixorium shutdown           review and request power-off for selected clients
nixorium restart            review and request restart for selected clients
nixorium controller         review, rebuild, activate, and verify the controller
nixorium pxe                prepare, start, inspect, stop, or recover PXE mode
nixorium services           inspect services; restart only the signed cache
nixorium logs               list or inspect bounded private operation logs
nixorium update             prepare a reviewable upstream release update
nixorium package-base       review a NixOS base refresh or channel migration
nixorium software           review guided software declarations and profiles
nixorium workspace          review and save the student workspace profile
nixorium internet           review temporary client Internet blocking
nixorium install usb        run a reviewed USB/SSH client installation
nixorium host-key           review a client host-key rotation after reinstall
nixorium git                review, commit, or discard selected deployment files
nixorium cleanup            review removal of old system generations
nixorium backup             plan/publish private Git backup; clone to restore; offline create/verify/restore
nixorium recovery           list interrupted operations and their next steps
nixorium template-reset     recover an interrupted deployment template reset
nixorium support            preview or export a local support report
```

The parser in `cmd/nixorium/main.go` and `nixorium --help` list the complete
subcommands and options. Deployment template reset itself is TUI-only.

Advanced output names and raw tool commands remain documented and usable. The
management layer wraps rather than replaces Nix.

`status` is deliberately cheap and read-only. It reports configuration
readiness, Git state, controller identity, configured clients, Harmonia/PXE
unit state, PXE recovery need, and artifact presence. Network probes and builds
are opt-in or belong to `doctor`, so opening the dashboard is predictable.

`hosts` is the explicit observed client-inventory operation. The application
layer preserves configured ordering and emits typed reachability and SSH
availability rather than a boolean that conflates connection refusal, timeout,
and probe failure. The local adapter limits concurrent TCP/22 probes to eight.
For reachable SSH services, it then uses the existing non-interactive root
SSH identity to execute one fixed `nixorium-host-state` command, again with at
most eight workers and a per-host timeout. The helper is installed in every
managed generation and returns only the canonical active system path and the
embedded private-deployment revision. The application compares that observed
revision with the repository HEAD and preserves `current`, `outdated`, and
`unknown` as distinct states. It never treats an open port or a reported update
success as proof of convergence, and an older generation without the helper is
explicitly unknown. Both the CLI/JSON frontend and the TUI **Computers** screen
consume the same report; `doctor` retains the cheaper TCP classification for
its aggregate SSH finding. A separate per-repository, administrator-owned
history records the last post-apply observation that authenticated each host at
the reviewed revision with a concrete system path. Inventory renders that
timestamp and revision, but live observation remains authoritative.

`deploy plan --on` accepts one client, a comma-separated set, or `@lab`, then
resolves only configured client identities into a canonical selector.
A plan is ready only when `deploymentStatus` is ready, Git is clean, and HEAD
is available; it records that revision and requires build-before-deploy.
Unknown, empty, or duplicate targets fail closed, and planning never changes a
computer.

`deploy apply --on ... --expect <revision>` is the corresponding unprivileged
execution boundary. It repeats the plan checks before execution and after the
build, asks `Continue? [y/N]` (or takes the explicit
automation-only `--yes`), and constructs fixed argument arrays that build each selected
computer's system once with `nix build` (computers of one class share one
system, so it is built once for the class), copy it with `nix-copy-closure`, and
start its activation in a service on the computer. Before a computer is
switched to a shared system, the engine writes its identity record
(`/var/lib/nixorium/identity.json`, only its number) over SSH; a record that
names another computer leaves the computer unchanged, and verification of a
shared system requires the number the computer reports. A per-administrator
non-blocking lock prevents overlapping Nixorium deploys. Output is streamed and
duplicated to a no-follow, mode-0600 operation log under the XDG state
directory. After every apply attempt, the application reuses the bounded
authenticated host-state adapter and atomically updates a mode-0600 deployment
history only for selected hosts whose active revision matches the reviewed
revision. Reports distinguish preflight, build, apply, verify, and complete
phases. Apply success is partial until all targets are verified and recorded;
an apply failure remains failed while still preserving independently verified
hosts. Retrying is convergent: it requires a fresh valid review and rebuilds
before applying again. The flake has no `colmena` output; Nixorium builds and
applies the systems itself (ADR 0031).

`shutdown plan --on` and `restart plan --on` accept the same explicit client selector grammar as
deployment but never permits the controller. It observes TCP reachability,
authenticated SSH access, and the exact `active`/`unused`/`idle` output of the
fixed `nixorium-session-state` helper installed in every managed host
generation. A normal-UID session is `unused` only when it is a local graphical
session whose GNOME Shell reports no keyboard or mouse input for ten minutes or
since the session started; anything it cannot observe stays `active`. Older
helpers print only `active` or `idle`. Unreachable
targets remain visible but ineligible and are never queued for later. Active
sessions remain eligible after an explicit data-loss warning; unknown session
state requires the distinct `acknowledge-unknown` policy and a new reviewed
plan.

The ready plan binds action, repository, normalized targets, evaluated addresses,
observations, policy, and an expiry window to a review token and the matching
(only when a computer's session is active or unknown) one-word `SHUTDOWN` or `RESTART` confirmation. If such sessions are present, the review states
explicitly that this word authorizes their interruption; when every computer is idle, logged in without use, or off, the CLI asks `Continue? [y/N]` and the plan has no confirmation word. `shutdown apply`
or `restart apply` validates that reviewed plan, takes the
same non-blocking client-operation lock used by deployment, rejects active or
degraded PXE networking, reevaluates inventory, and repeats session checks
immediately before dispatch. The adapter receives only evaluated host metadata
and constructs fixed non-interactive SSH argument arrays for
`nixorium-session-state`, `systemctl poweroff --no-block`, or
`systemctl reboot --no-block`; presentation
cannot provide a command, address, or shell fragment.

Per-target outcomes are limited to `accepted`, `not-sent`, and `unconfirmed`.
Accepted means only that the operating system accepted the request. A lost SSH
connection or subsequent network absence never proves physical power state,
or that a restart completed, and an unconfirmed dispatch is explicitly not safe for blind retry. Operation
history stores the bounded typed outcome rather than remote command output.

`wake --on` (Switch on, also in Power controls and the classroom view page)
accepts the same client selector grammar, refuses the whole request when a
name is not a configured client, and never permits the controller. It
changes no system state, so it has no review token, confirmation word or
operation lock; the TUI and page still show a review first. A brief TCP
reachability check marks computers already on, which are skipped. Hardware
addresses come only from the controller's private record
(`/var/lib/nixorium/classroom/wake-addresses.json`, mode 0600 in the
classroom service's mode-0700 state directory), filled from the kernel's
IPv4 neighbor table right after a client answered on the lab network; apply
reads them again and never accepts one from a plan or a request. The adapter
sends the standard magic packet over an unprivileged UDP socket to port 9 of
the lab subnet's broadcast address and of `255.255.255.255`, three times
over about one second. Outcomes are `sent`, `on`, `unknown` or `failed`; a
sent packet is never reported as a computer that started.

When the configured teacher starts `nixorium` on the controller, ordinary
repository discovery fails because `/home/admin/nixorium-deployment` remains
mode 0700. The frontend then connects to `/run/nixorium-classroom/control.sock`,
whose parent and socket are group-private to `nixorium-classroom`. The worker
runs as `admin`, reads only the declaratively fixed deployment, and composes the
same inspector, Internet and power application managers used by the full
dashboard. Its response supplies only the typed status/plan/result needed by a
restricted Computers area; presentation hides and ignores deployment and every
maintenance shortcut. Filesystem permissions deny the student before protocol
handling. Request content never selects a repository, SSH command, address or
privileged unit, and apply rechecks all client identities against the fixed
deployment.

`logs` lists at most the newest 50 recognized deployment logs in the current
administrator's XDG state; it does not require a deployment checkout. It also
shows typed safe summaries recorded after important configuration, key, fixed
controller, PXE, cache, and deployment actions. The compact record is locked,
atomically replaced, mode 0600, and explicitly retains only the newest 1000
outcomes; raw report messages are never copied and detailed deployment logs are
never deleted by that retention. `logs show <id>` accepts only the generated
basename grammar and returns at most the final 64 KiB. The adapter opens
directories/files without following symlinks, requires the current UID, exact
0700 directories and 0600 regular files, and neutralizes terminal
control/format characters. Unsafe recognized entries are reported as
unavailable rather than read. CLI text/JSON and the scrollable TUI detail use
the same typed list/show reports. This is a recovery surface, not a database or
a substitute for live host reconciliation.

`doctor` returns ordered findings with `OK`, `WARNING`, or `ERROR`, a stable
finding identifier, evidence safe to display, and a remediation. Expensive
checks are grouped behind `doctor --full`; its first such check performs a real
controller build. Automatic remediation is a
separate confirmed operation, not a side effect of diagnosis.

## TUI information architecture

The default screen prioritizes tasks rather than implementation names. The
Overview opens four areas; rows above them appear only under **Needs
attention** when local observations or earlier session evidence require
action:

```text
Overview
  [c] Computers     inventory, update computers, Internet access, power
  [n] Installation  network boot (PXE) or USB over SSH
  [w] Software      configured choices and pinned package search
  [m] Maintenance   settings, updates, logs, diagnostics, backup;
                    advanced: free disk space, controller apply, services,
                    Git review, deployment template reset
```

With controller opt-in, a fifth **Assistant** area prepares a private candidate
through seven fixed tools. Typed callbacks connect the turn runner, evaluation
and native review/save. The save shares the template-reset transaction and
recovery journal, with an Assistant-specific backup prefix and journal kind.
Subscription admission and separate consent precede content sharing. No model
tool saves, builds or applies systems. See [Assistant](assistant.md).

The [generated TUI gallery](tui-gallery.md) shows the current screens.

Each action has a review screen before mutation. Long operations show the
current stage, elapsed time, recent events, and a route to detailed logs.
Failures state what failed, what was left intact, whether retry is safe, and
the next action. ASCII text conveys critical state; color and Unicode are
enhancements only. The layout targets ordinary 80-column terminals and SSH.

The implemented installation-mode, computer-inventory, deployment, power, Internet, and update
screens follow this structure. Presentation callbacks invoke typed PXE
lifecycle, host-inspection, deployment, power, Internet, and upstream-update services; the TUI
itself contains no command execution, log creation, locking, systemd policy,
network/filesystem mutation, or CLI-output parsing. It renders reconciled state,
runs host probes only when the inventory is opened/refreshed, and shows exact
PXE/deployment/update reviews. Typed phrases remain reserved for destructive or
especially easy-to-mistarget actions; controller and framework update reviews
use Enter after a separate visible review. Long-lived PXE services remain under systemd when the view exits;
foreground computer update and update apply instead block accidental TUI
exit until their typed final result is available.
The build and copy intentionally remain unprivileged children of the
administrator rather than a system service: they use that account's SSH
authority and stream direct output into the private operation log, while the
activation itself runs in a service on each computer. Application-authored phase events
cross a separate typed in-process callback so the TUI can show elapsed time, a
four-stage progress bar, up to five bounded activities, and authenticated-host
counts without parsing or rendering raw tool output. Terminal or process
loss may interrupt it, so recovery is `logs` plus fresh authenticated `hosts`
state and a new revision-bound plan. A user-systemd executor is deferred because reliable
logout survival would also require linger policy and a durable job/result
protocol; it is not introduced merely to move the same process out of view.
The controller screen follows the same boundary: Bubble Tea renders the typed
revision/current-state plan and invokes the application callback only after a
second Enter on the review. The CLI asks `Continue? [y/N]`. The systemd-owned rebuild may outlive the
dashboard and retains its build/activation journal. Completion refreshes the
ordinary typed dashboard status, presents a compact result, and leaves bounded
activity available on demand with explicit dashboard, log, and review routes.
The services screen likewise receives typed component status and one cache
restart callback. It renders the persistent cache and composite on-demand PXE
lifecycle, is confirmed with Enter, and cannot issue raw
systemd actions. PXE remains linked to its dedicated transactional workflow.
The operation-log screen receives typed bounded list/detail callbacks. Bubble
Tea owns recent-outcome rendering, log selection, and viewport scrolling only;
record construction, persistence, basename validation, no-follow filesystem
access, ownership/mode enforcement, bounds, and terminal-text sanitization stay
in the application/adapter layers.

The dashboard Settings area loads typed managed settings through an application
callback and groups routine edits into Network, Computers, Accounts, Regional,
Browser, and Git, plus the separate Student workspace editor described below.
Each category reuses the field editor and regional
Bubbles selectors from first-run setup, but validates the complete candidate
through the same Nix-backed plan before showing a redacted semantic review.
Apply is bound to the reviewed source fingerprint and atomically replaces only
`lab-settings.json`; commit, push, rebuild, activation, and deployment remain
explicit later tasks.

Password changes are a separate account selector. Bubble Tea releases the
terminal through its blocking interactive-command boundary, the composition
root runs the existing no-echo confirmed credential collector for exactly one
chosen account, and only the resulting hash returns to the dashboard candidate.
Plaintext never becomes a Bubble Tea message or model field. Recoverable input
errors retry inside that account step; terminal or hashing failures return to
Settings without planning or writing a candidate.

## Configuration ownership and editing

New deployments will opt into a deterministic `lab-settings.json` file:

```json
{
  "schemaVersion": 1,
  "lab": {
    "masterDhcpIp": "192.0.2.10",
    "networkBase": "10.0.0.0",
    "networkPrefixLength": 24
  }
}
```

The complete `lab` object contains the same typed fields currently accepted by
`lib.mkLab`. Nix reads it with `builtins.fromJSON`; the existing Nix module
schema remains the final authority and rejects unknown values. A small
management schema validates input before writing and is kept in conformance
with Nix evaluation tests. Deterministic pretty-printed JSON provides stable
Git diffs and is the only file the management application edits.

The application first evaluates a complete candidate through the deployment
Flake's candidate hook, including controller configuration instantiation. It
then shows an ordered semantic diff whose password values are always redacted.
Acceptance carries the reviewed SHA-256 fingerprint of the source settings.
The writer locks the deployment directory, compares the source at the start
and immediately before commit, writes a sibling mode-`0600` temporary file,
fsyncs it, and atomically renames it after rejecting symlinks. Existing
unrelated changes are preserved; stale or concurrent managed-file edits become
explicit conflicts.

Plaintext passwords are read without terminal echo, sent to a local hashing
process over standard input, retained in memory only as long as needed, and
cleared where practical. Salted SHA-512 password hashes live in ignored, mode-0600
`lab-credentials.json`; only its version is saved in Git. Local preparation adds
them to a tracked-only evaluation copy, preserving existing Nix store and PXE
behavior. Private Harmonia and SSH keys stay outside Git and the Nix store. Their public counterparts remain in
the deployment and may be committed.

The credential backend implements this boundary with terminal-only confirmed
input, explicit rejection of short/default values, best-effort slice wiping,
and `mkpasswd -m sha-512 --stdin`. Short, public-default, and confirmation
mistakes are typed recoverable input errors: guided setup retries only the
current account and preserves the already collected non-secret candidate.
Terminal I/O, cancellation, and hashing failures remain fatal rather than
looping indefinitely. The password flow stays outside ordinary Bubble Tea text
inputs so immutable Go strings do not extend plaintext lifetime.

Existing deployments that import `lab-config.nix` continue to work unchanged.
The management application treats arbitrary Nix configuration as read-only.
No legacy migration workflow is in product scope because managed deployments
are new; setup optimizes for `lab-settings.json` while preserving upstream
standalone compatibility.

The internal workspace application boundary adds a separate, declaration-only
plan/save contract for `workspace-profile.json`, exposed through `workspace
plan`/`apply` and composed by the administrative TUI's student workspace editor. Review binds the normalized
candidate and full resolved preparation
metadata to the repository, Git revision/source, lock and original file identity.
Absence of the file is not an implicit import of template defaults. Apply
regenerates the review before checking its token, including unchanged proposals,
and requires a locked snapshot recheck from its writer. Only the profile may be
replaced. A successful result says `saved`, never active; an unconfirmed durable
write is a recovery-required partial result. CLI apply does not commit; the
ordinary TUI save composes a confined local commit. No build, deployment or
reset is implicit. A saved profile always configures boot preferences without
a separate runtime switch.

The workspace adapter now implements that boundary using the deployment-root
advisory lock and descriptor-relative, no-follow filesystem operations. The
review source is Git-filtered and content-bound; ignored credentials are not
exported. Both candidate hooks run without updating the lock or enabling
import-from-derivation. The source is checked again after evaluation and under
the writer lock, while first creation uses no-replace semantics. Tracked module
edits and unrelated staged changes are permitted, preserved and bound to review;
they must be reviewed again if they change. The deployment must have a committed
revision and tracked `flake.nix`/`flake.lock`, with no submodules or unresolved
index entries. Symlinked deployment paths and non-regular managed files are
refused. These are cooperative edit checks, not a sandbox against the deployment
owner rewriting arbitrary files during an operation. CLI confirmation (or
explicit `--yes`) authorizes only the profile save; JSON output remains separate
from interactive prompts. The TUI feature model edits only a local typed draft;
all reads, resolution and writes use typed application callbacks. Cancellation
invalidates read request IDs, late results cannot reopen a screen, and an atomic
save must finish before quitting. The review rejects a base file changed while
editing. The ordinary TUI composes this file-only boundary with a local commit
of exactly the just-written candidate. Pre-existing profile edits are refused;
the commit rechecks the reviewed HEAD and immutable candidate blob, preserving
other staged paths and the existing disabled hooks/signing/remote boundary.
Only a confirmed record exposes the next controller review. An uncertain
write/commit opens Git inspection, never automatic token replay. CLI apply
remains file-only. Controller application is offered, not chained, and client
selection requires fresh inventory and independent deployment confirmation.

## Computer-installation state machine

Installation is a resumable reconciliation, not a single `configured` flag.
The ordinary TUI presents it as one continuous operation:

```text
choose PXE or USB over SSH
  -> inspect environment
  -> collect complete laboratory settings and credentials
  -> validate and save managed configuration
  -> create, verify and install missing key material
  -> apply controller configuration
  -> prepare the selected installation boundary
  -> review its network/session and destructive effects
  -> start the selected installation
```

The private deployment records only non-secret intent and completed review
decisions. Runtime completion is inferred from configuration, public/private
key correspondence, system generations, service state, and artifact metadata.
Per-host deployment history is observed operational evidence stored outside the
private Git repository, not declarative configuration or a setup stage marker.
On restart, the flow re-runs safe inspections and selects the earliest unmet
stage. `Esc` while editing settings returns to the overview without writing.

The implemented setup slices expose read-only reconciliation through
`nixorium setup` and `nixorium setup status`, standalone guided configuration
through `nixorium setup configure`, and explicit key reconciliation through
`nixorium setup keys`. The first-run wizard proposes
the default-route interface and a non-static IPv4 address observed on that
interface, so an already-active declarative controller address cannot mask the
live DHCP lease. It groups 11 essential questions into Network, Laboratory,
Accounts, Regional settings, and Preferences stages.
Only time zone and keyboard layout are user choices in Regional settings; the
US locale defaults remain internal and the text console is derived from the
chosen XKB layout (the former console keymap setting is deprecated and ignored). Both visible choices use offline Bubbles lists with fuzzy
filtering, curated common values, and a validated custom path. Optional Git author identity retains the deployment
template defaults instead of extending first run. The wizard retains entries
across backward navigation, collects default credentials without echo, and
uses the same candidate-plan/apply backend as automation. In the dashboard's
**Installation** area, choosing **Network boot (PXE)** or **USB over SSH**
starts one continuous "Install computers" flow for that method. It validates
and saves the complete form without a second review, while omitting time zone
and keyboard because the installed controller values are retained. It then
creates missing keys and activates the controller. Existing valid
keys are reused; importing an existing private key is available only under
Maintenance settings. PXE prepares every configured client and stops at its
exact start confirmation immediately before the controller's static address is
removed. USB/SSH prepares one selected target without the fleet PXE build and
stops at its exact host/disk review. Reopening either path reconciles only
prerequisites already observed as current.
Status derives stage state from the managed settings,
required commands, password-hash readiness, verified key correspondence and
private modes, clean Git review state, Nix evaluation, controller activation,
and prepared artifacts; it never advances a stage by writing a global
completion flag. Setup ends when the controller and installation artifacts are
ready for the selected method. PXE client identity and destructive disk
confirmation remain local to the downloaded installer. USB/SSH instead stores
one strict controller operation record and obtains its destructive confirmation
on the controller after physically binding the live session.

Key creation uses create-new semantics. Existing keys are verified and reused;
they are never overwritten. Regeneration is a separately named recovery action
that describes affected clients and requires confirmation. Controller rebuild
and artifact preparation are restartable because output paths are content
addressed; their logs are recorded by systemd or the operation event stream.

First-run discoverability is provided by the controller-only **Nixorium**
desktop entry, which the site template pins first in the staff dock on the
controller. It runs as the logged-in administrator and does not use shell
profile hooks, autostart, or automatic root execution.

## Privilege model

The TUI and most of the CLI run as the administrator account. They may read
public Flake outputs, inspect Git, edit the administrator-owned deployment,
build in the Nix store, probe hosts, and copy systems to the computers as that account.

Root operations are exposed as fixed controller services/actions:

- install or verify private key material at fixed destinations;
- apply the controller NixOS configuration;
- start, stop, and recover PXE networking and services;
- restart the binary cache through one fixed action and verify it unprivileged;
- inspect narrowly selected system units and journals.

Systemd owns the long-running processes and root-only state. Polkit grants the
administrator group access only to named Nixorium actions. There is no generic
root command executor and no user-provided executable path or shell fragment.
The deployment path used by privileged actions is configured declaratively on
the controller and validated as a local, administrator-owned Git worktree.

The administrator is already a wheel user, but the narrow interface still
reduces accidental misuse and makes every disruptive operation auditable.
Deployment to clients continues through SSH (`nix-copy-closure` and an
activation service) with the existing keys and
host-key policy. Read-only current-generation reconciliation reuses that exact
root trust path and a fixed installed helper; it neither adds a controller
daemon nor grants new client privileges. A future enrollment API, if justified,
is separate from this local privilege interface and must have its own
authentication design.

The first implemented privileged action is
`nixorium-install-secrets.service`, reached only through `nixorium setup
install-secrets` or the typed continuous installation flow. It reads the
declaratively fixed,
administrator-owned deployment, re-verifies both pairs, and copies them
only to fixed SSH and Harmonia destinations. Its polkit rule permits
wheel members to start that exact unit only. The systemd sandbox makes the
deployment read-only and exposes write access only to the three pre-created
destination directories; differing existing keys and symlinks are fatal.

The second privileged action is `nixorium-apply-controller.service`, reached
through `nixorium setup apply`. The CLI first requires every pre-apply setup
stage to be observably complete and obtains exact interactive confirmation (or
an explicit automation-only `--yes`). The service accepts no path, target, or
command parameters: it uses only the declarative deployment path and the
controller identity evaluated from `labMeta`.

The service rejects dirty Git worktrees, invalid or unready configurations,
key mismatches, and installed-secret drift. Evaluation and the build run as
the administrator through a `git+file` Flake URL, deliberately excluding
ignored private keys from the Nix source/store. Root receives only the single
resulting store closure and executes its `switch-to-configuration switch`.
That activation unit permits writes to declared user homes and `/run/user`,
because NixOS activation and user-generation reloads legitimately update both;
`ProtectHome` therefore cannot wrap the switch process. The fixed deployment
path remains mounted explicitly read-only, and the command, target closure,
Git revision, and polkit unit shape remain constrained independently.
Systemd/journald retain preflight, build, and activation output across TUI or
terminal exits. A separate administrator-readable mode-0600 progress record
inside the root-owned state directory uses the shared
strict operation-progress contract to expose only four authored macro stages
(validation, build, activation, verification), bounded recent activity, and
timestamps/counters. CLI setup/routine apply renders changed activity on
stderr, while the dashboard polls the typed callback and uses a Bubbles bar;
neither frontend reads journald and JSON stdout remains clean. Before
switching, the service invalidates any earlier
root-owned activation receipt. Only after `switch-to-configuration` exits zero
and `/run/current-system` resolves to the built closure does it atomically
write `/var/lib/nixorium/controller/applied.json`, bound to the reviewed Git
revision and exact store path. Setup completion requires the evaluated
controller, active symlink, current Git revision, and durable receipt to agree.
This prevents a late activation-script failure from being mistaken for success
when NixOS has already advanced `/run/current-system`.

Both controller-apply units set `restartIfChanged = false`. Their own
`switch-to-configuration` may install a newer management command and therefore
change the unit's `ExecStart` store path; NixOS must not stop the in-flight job
that is responsible for verifying the switch and writing the success receipt.
The systemd daemon still loads the new unit definition for the next invocation.

Routine administration reuses that implementation through `controller plan`
and `controller apply --expect <revision>`. The latter starts only
`nixorium-apply-controller@<40-hex-revision>.service`; the adapter and polkit
policy independently constrain that unit shape. The root service validates the
instance, pins the Git fetcher to the reviewed commit, builds as `admin`, and
rechecks clean HEAD before activating the exact returned closure. The
application then verifies HEAD, `/run/current-system`, and the durable success
receipt. The original
parameterless unit remains for first-run-compatible `setup apply` and now also
pins/rechecks the revision it discovers internally.

Each controller preflight evaluates identity, readiness and the desired closure
in one Nix process, then observes the active system and activation receipt. It
does not cache the observation between review, apply and verification. Lightweight
inventory/package discovery does not evaluate host configurations; workspace
prerequisite checks still guard readiness, validators and build/deployment
outputs. Update planning passes the complete required output set to one Nix
build with the exact candidate lock without dropping checks. PXE preparation
resolves every shared artifact and client derivation in one fresh evaluation,
then builds deduplicated derivation paths without further Flake evaluation. Its
private temporary result roots retain outputs until permanent managed roots
exist; exact client identities and canonical store paths are checked before
publishing, and repository drift prevents manifest replacement.
When a workspace hook receives the same decoded declaration, it reuses that
evaluator's complete prerequisite resolution. This reuse cannot cross a process,
source revision or input pin, and downstream validation hooks still run.

Routine cache recovery uses `nixorium-restart-cache.service`. Polkit permits
wheel administrators only to start that fixed capability-free oneshot; it does
not authorize restarting `harmonia.service` or arbitrary units. The action
performs the exact native restart as root, while the application independently
re-observes the product alias and HTTP endpoint before reporting success.

## Managed services

The controller architecture defines:

- `nixorium-harmonia.service` (implemented as an alias of the native
  `harmonia.service`), a persistent service with the installed non-store key
  delivered through `LoadCredential`, socket activation, restart/watchdog
  behavior, journald logs, and status/HTTP readiness checks. Harmonia accepts
  one bind address, while the firewall limits its port to the configured
  laboratory interface on the controller;
- `nixorium-pxe.service`, an on-demand service for ProxyDHCP/TFTP/HTTP whose
  runtime directory and generated configuration are owned by systemd. It
  validates the prepared revision and active network session before binding,
  reports readiness only after an HTTP health probe, and runs HTTP and dnsmasq
  under separate unprivileged identities after the narrow bind setup;
- `nixorium-pxe-network.service`, a root oneshot that applies and reverts the
  temporary address transition idempotently;
- preparation/apply jobs as transient or oneshot units so their logs survive a
  TUI exit.

`nixorium services` groups those raw units into two operator-facing typed
components: a persistent signed binary cache and the composite on-demand PXE
lifecycle. Inactive PXE units are healthy standby, while inconsistent or failed
listener/network state is degraded. Generic service management exposes only
cache restart; all PXE mutations remain behind prepare/start/stop/recover so
the address transaction cannot be bypassed.

The preparation job is implemented as `nixorium-prepare-pxe.service`. It runs
without root capabilities as the deployment owner, requires a clean and ready
Git source plus a healthy Harmonia service on an unambiguous live controller
address,
builds all netboot outputs and client closures, and atomically records schema
version 1 under `/var/lib/nixorium/prepared/prepared.json`. It prefers the
configured `masterDhcpIp` hint when live, otherwise accepts exactly one usable
non-static, non-link-local IPv4 candidate. The record binds that observed
address, fixed artifact names, and canonical store roots to the full deployment revision.
Revision-scoped indirect GC roots retain those closures; older roots are
removed only after the new manifest has been durably published.
During the job, the service atomically replaces a private mode-0600 schema-1
progress record under the same state directory. It contains only a fixed
operation/state/phase vocabulary, timestamps, bounded counters, and the five
most recent application-authored activities—not raw Nix or journal output. A
no-follow, size- and mode-checking adapter passes it through strict domain
decoding before Bubble Tea renders a Bubbles progress bar. Polling therefore
does not widen journal access, allow an arbitrary path, or move operational
logic into presentation; verbose output remains in journald.
Status/setup reconciliation validates it against current Git, `labMeta`, store
availability, and client ordering. Privileged consumers revalidate the
administrator-owned record rather than treating it as authority.

The internal network unit is also implemented. Before removing the exact
declarative static CIDR, it requires a strictly valid prepared revision whose
network values match the active configuration, the prepared live controller
address, and the expected static address. It durably
writes a root-owned mode-0600 session containing the original observed
addresses and prepared artifacts, then removes only that static CIDR. Stop and
`nixorium-pxe-recover.service` restore only the recorded address, preserve
unrelated addresses, verify live state, and archive the result. Malformed or
unowned session records fail closed. The automatic recovery unit is conditioned
on the durable session record, so a normal controller activation with no PXE
transition to recover does not contend for the controller operation lock. The
listener is ordered after both this
boundary and Harmonia. Public start repeats the unprivileged preflight after
confirmation, starts only the listener unit, and verifies both service and
address state. A failure triggers synchronous listener/network cleanup. Public
stop and recover use only fixed unit/action pairs and verify the restored
static address before success.

PXE ordering requires the cache, prepared artifacts, and network transition
before starting the proxy. Stopping PXE stops network services first and then
restores normal addressing. Firewall openings are scoped to the configured
interface and by host role. The NixOS firewall policy is static, but stopped
on-demand PXE services leave no listening endpoint. The management application
never keeps infrastructure alive by remaining open.

## PXE lifecycle and recovery

The lifecycle is:

```text
stopped -> inspecting -> preparing -> ready -> starting -> active
   ^                                               |
   +--------- stopping <- active/degraded <--------+
                    |
                 recovering
```

Preparation is non-disruptive. The implemented action verifies deployment
readiness and interface addresses, selects the configured DHCP hint or exactly
one usable non-static, non-link-local candidate, builds necessary client
closures and netboot artifacts, obtains the locked iPXE binary, and verifies cache reachability on
the selected address. The listener generates the runtime iPXE script with that
address in both its HTTP URL and a strictly parsed kernel parameter. The
installer uses it explicitly for signed cache downloads; the netboot system
therefore embeds no address-dependent substituter. Content-addressed build
results are recorded by store path and configuration revision, not merely by
the existence of `result-*` symlinks.

Because preparation can take several minutes, CLI text and JSON modes emit an
immediate activity line on stderr with the fixed journal follow command. The
TUI shows the same activity and detailed-log path while the systemd-owned job
runs. Final reports remain typed and bounded; verbose build output stays in
journald and the job is not moved into presentation.

Starting creates a root-owned session record under `/var/lib/nixorium/pxe/`
containing a schema version, original observed addresses, desired transition,
artifact store paths, and timestamps. The network unit then reconciles the
actual interface, followed by PXE service startup. A session is `active` only
when both actual unit/network state and health checks agree.

Stopping is idempotent. It stops listeners, restores the declarative static
address if absent, verifies the resulting interface, and archives a concise
operation result. Ctrl-C closes only the interactive view unless the operator
explicitly chooses to stop installation mode. On controller reboot, normal
declarative networking returns; a boot-time recovery unit detects an unfinished
session, verifies reality, performs any missing cleanup, and marks it recovered.
On the next invocation, stale records are never trusted over actual addresses,
listeners, processes, and systemd unit state.

The first implementation does not add a controller/client protocol. Passive
information from dnsmasq journald and neighbor state may be displayed as
untrusted observations. Reliable host reservation or duplicate-assignment
prevention requires an authenticated enrollment protocol and is deferred until
authenticated client identity can be established without embedding a reusable
secret in the public netboot closure.

## Reviewed USB/SSH installation

The USB path is a controller-orchestrated installation for one configured host,
not a second deployment transport. The client boots the official NixOS 26.11 or 26.05
Minimal or Graphical ISO for `x86_64-linux` in UEFI mode with Ethernet or Wi-Fi connectivity.
The operator reads its canonical IPv4 address from the physical console and sets a temporary
live password. The controller performs a credential-free SSH host-key exchange,
shows the observed Ed25519 fingerprint, and requires the operator to compare it
with the value on the still-visible physical console. Only after the explicit
`MATCH` confirmation does it request the temporary password. The fingerprint
is therefore pinned before the password is attempted. A short-lived operation
key replaces password authentication as
soon as the live boot is verified; neither secret is stored in Git, a Nix
derivation, process arguments, durable session JSON, or the operation log.

The live IPv4 address must belong to the declared client interface; its wired
or wireless type is not an eligibility condition for the live session. Network
policy must allow controller-to-client SSH and client-to-controller signed-cache
traffic. The installed system takes its laboratory address only on a wired
card (the laboratory profile is Ethernet), so a client installed over Wi-Fi
needs its cable before the restart, and the TUI never saves a Wi-Fi card as
the computer's interface. Live Wi-Fi profiles are not imported.

`packages.x86_64-linux.remoteInstallerBundle` is target-independent. It
contains the fixed remote helper, strict metadata, and precompiled Disko
scripts but no selected client's system closure. Preparation builds and roots
that bundle, the exact deployment source, and the selected client closure,
then requires the live host to fetch only signed paths from the controller's
Harmonia cache with fallback disabled. The helper rechecks the boot-medium
exclusion, selected NIC, exact disk, cache key, closure and deployment revision
before it dispatches a transient `nixorium-remote-install-<id>.service`.

The administrator-owned `nixorium-remote-install.service` is the sole
controller worker. It exposes a mode-0600 Unix socket at
`/run/nixorium/remote-install/control.sock`, keeps credentials only under
`/run/nixorium/remote-install`, and records strict mode-0600 operation state
under `/var/lib/nixorium/remote-install`. Its root-owned coordination marker at
`/var/lib/nixorium/coordination/usb-reservation.json` is bound to the exact
operation and held with the same non-blocking fleet lock used by PXE and
deployment. PXE rechecks this marker after acquiring its own lock, so the two
installation methods cannot cross at startup.

The controller state machine separates artifact preparation, live-boot
verification, hardware probe, content-bound plan, apply dispatch, receipt
observation, reboot dispatch, post-boot verification, and close. Cancellation
is allowed before dispatch and after a definitive failed receipt proves that
disk mutation did not start. Status automatically revokes the live key and
releases the reservation for that definitive case, while retaining explicit
safe cancellation as a cleanup retry. Once Disko may have started, or a
response is absent, the state is `reconciliation-required`, not permission to
retry or cancel. Worker or controller restart recovers the durable marker and
state; credentials may be physically
re-pinned only after the controller re-observes and the operator reconfirms the
same address, fingerprint, host and live boot ID. Recovery
then observes status only. A different live boot revokes the recovered key and
remains blocked. Reboot and host-key rotation are separate reviewed actions;
the configured static-address key changes only after installed-host verification.
The live helper returns a durable acknowledgement before a delayed transient
unit reboots the machine. After that acknowledgement, the TUI automatically
retries only the read-only installed-host verification at the configured static
address; it never repeats Disko or the reboot request.

## Client enrollment

The client-side application reads the configured host list from the versioned
`labMeta` document embedded in the immutable installer bundle, shows firmware,
system, CPU, memory, NIC/MAC, disks, and the exact target disk, and lets the
operator choose a host identity. It requires an unmistakable final
confirmation containing both hostname and the canonical disk path before Disko
runs, revalidates that target immediately before mutation, reports explicit
progress and outcome, and treats reboot as a separate confirmed action. An
unattended mode is disabled by default and requires an explicit deployment
policy plus invocation token.

The bundle contains a precompiled Disko no-dependency script generated from the
shared layout and parameterized only by the validated device basename. The
netboot system contains the exact runtime tools derived from that layout, so
disk setup does not evaluate, fetch, or compile tooling in the client ramdisk.
The selected client's prepared system path and closure size are also resolved
offline before disk selection. The installer refuses a target smaller than the
closure plus 2 GiB, then installs that exact path with substitution fallback
disabled.

Without a trusted controller protocol, the installer probes the chosen static
address where routing permits and refuses a responding identity, but it cannot
claim that a silent address is reserved or free. A later protocol must bind to
the installation network, authenticate the controller, prevent unauthenticated
clients from reserving arbitrary identities indefinitely, and retain a manual
recovery path.

## Git workflow and operation records

Configuration changes are prepared in the existing working tree. The
application refuses to conflate its generated patch with overlapping existing
edits. The read-only review adapter consumes NUL-delimited porcelain status,
classifies index/worktree/untracked and Nixorium-managed/unexpected paths, and
captures separate staged and unstaged patches with external diff and textconv
drivers disabled. Each command result and path count is bounded. Untracked
contents are not opened automatically, settings password hashes are redacted,
terminal controls are neutralized, and the presence of a known private-key
path stops patch capture and blocks the report. Private paths are independently
excluded from every diff, and status plus HEAD are rechecked so a concurrent
change discards the review. CLI/JSON and the TUI render the same typed report;
the review itself cannot stage, discard, commit, or push.

The optional commit workflow takes only clean repository-relative regular-file
paths that were present in a fresh review. It rejects directories, symbolic
links (including traversal through linked parents), and rename/copy changes
whose two identities cannot be expressed by the selected review row. Planning
rejects conflicts, private paths,
unknown or unchanged selections, invalid managed settings, active Git filters/
encoding/ident transforms, oversized patches, and recognizable private-key,
access-token, or plaintext-secret additions. It creates an isolated temporary
index from HEAD, stages only the allowlist there, and returns the exact proposed
tree, redacted diff, generated message, content-bound token, and confirmation.

Apply repeats the plan and compares the token, then recreates and verifies the
tree. Git plumbing creates a commit object from that tree and atomically updates
HEAD only if the reviewed parent is still current. Only selected entries in the
real index are reconciled to the new HEAD, preserving unrelated staged,
unstaged, and untracked state. Repository hooks, commit signing, remotes, and
push do not run. A partial result explicitly reports the rare case where HEAD
advanced but index reconciliation failed; retry is then unsafe until inspected.
A commit remains optional, requires exact confirmation, and needs no remote.

The separate discard workflow (`git discard plan`/`apply`, or **Review Git
changes → Discard changes**) reverses mistaken uncommitted edits to selected
tracked files. Its review lists the changes that would be lost and is bound to
their current content. Apply requires the exact `DISCARD` confirmation, first
stores that content as a commit under `refs/nixorium/discard-backups/`, and
only then restores the selected paths to HEAD. Untracked files, new files and
private-key paths are never touched, and nothing is pushed.

The undo workflow (`git undo plan`/`apply`, or key `u` on **Review Git
changes**, whose saved result opens the ordinary controller review on Enter)
reverts the last saved change as a new saved change. It needs a clean tree on a branch and refuses a first
version, a merge, an earlier undo, an update of Nixorium or of the package base
(their own recovery), recorded keys or recovery file, a change that belongs to
the guided change of the laboratory network, links, submodules, private files,
Git attribute rules, a managed file whose earlier version is not valid, and
files that cannot go back safely (an ignored file in the way, assume-unchanged
entries, secret-like content returning). Because the last commit is reverted,
the undo commit has the tree of its parent: Apply repeats the review, compares
the token, creates the commit object, moves the index and worktree with a
two-tree `read-tree` (which refuses to overwrite edited files, so a refusal
leaves HEAD where it was) and then advances HEAD only from the reviewed
revision. Hooks, signing, remotes and push do not run, and Apply to controller
and Update computers stay separate reviews.

## Guided upstream update

The normal upgrade surface is a separate typed workflow:

```text
nixorium update check
nixorium update plan --target master
nixorium update plan --target vMAJOR.MINOR.PATCH[-PRERELEASE]
nixorium update apply --target vMAJOR.MINOR.PATCH[-PRERELEASE] --expect TOKEN
```

`check` is the only update-discovery operation and may contact the configured
public upstream when the controller has internet access. It is bounded,
non-interactive, disables Git credential prompting/helpers, and reports stable
and prerelease tags separately alongside the Development `master` branch. The
concrete adapter derives one HTTPS GitHub URL from the managed input identity,
ignores user/system Git configuration, stops after 15 seconds and 256 KiB,
queries only `refs/heads/master` and `refs/tags/v*`, and returns at most the
newest 20 tags per release channel with an explicit truncation flag. An explicit
target remains usable without discovery. Dashboard/status/doctor and all client
operations remain independent of this external request.

Planning requires a clean private deployment at a stable full Git revision and
reads exactly one simple `inputs.nixorium.url` string assignment. The command
preserves the configured upstream identity and accepts only the exact `master`
branch or a `v`-prefixed Semantic Version tag as the new reference; it never
accepts an arbitrary source URL or arbitrary branch from the command line.
`master` is reported as a moving Development target. Selecting a prerelease
requires an explicit prerelease opt-in, and a known semantic-version downgrade
requires a distinct downgrade opt-in and stronger confirmation. Complex
computed input declarations remain a documented manual-operation case instead
of being rewritten heuristically.

For compatibility, the reader also accepts the equivalent `nixorium.url`
assignment inside the explicit `inputs = { ... };` form emitted briefly by the
site template. New templates use the canonical fully qualified assignment, so
the compatibility path can update those deployments without requiring a
manual bootstrap edit.

The plan renders candidate `flake.nix` bytes in memory, stages a private
immutable copy of the committed deployment with that proposed `flake.nix` and
the current `flake.lock`, and asks Nix to write a candidate lock outside the
checkout with `flake lock <copy> --override-input nixorium ...
--output-lock-file ...`. Nix records each input's `original` reference from
the `flake.nix` it locks, so locking the proposed file keeps the saved pair
consistent (3.8.0 and earlier locked the current file, which left the old
reference as `original`; Colmena then failed on the read-only store copy). It
validates that other top-level inputs remain owned by the deployment while
allowing the selected upstream's transitive lock closure to change. A second
immutable copy holds the proposed `flake.nix` and `flake.lock`; `nix flake lock
--no-update-lock-file` on it must succeed before anything is evaluated, and all
evaluation and builds use that copy with `--no-update-lock-file` (never
`--no-write-lock-file`, which would let Nix relock in memory). Review never
writes the deployment lock. When an existing `flake.lock` records another
`nixorium` reference than `flake.nix`, the update check reports it, the
configured release can be planned again to repair the pair, and `deploy plan`
and `doctor` report `PIN-OUTDATED` instead of building.

Before a plan becomes ready, evaluate `labMeta` and `deploymentStatus`, then
build one configured client, the controller, netboot ramdisk, PXE firmware, and
offline installer bundle with no result links. An explicit `controller`
deployment mode instead requires zero clients and controller readiness and
builds only the candidate controller; unknown modes and inconsistent
inventories are rejected. This work may download/build on
the controller and populate the shared Nix store, but it does not deploy or
introduce client internet access. The report contains current reference and
revision, target/channel, bounded redacted `flake.nix`/`flake.lock` patch,
validation results, a token bound to HEAD plus both original/candidate file
digests, and an exact confirmation phrase for CLI apply.

CLI apply takes the same target and opt-ins, repeats the complete plan so cached
builds are normally reused, and requires the exact token and confirmation. It
then takes the same deployment-root lock used by managed configuration writes,
rechecks HEAD, clean Git state, and both original file digests, writes sibling
fsynced temporary files, replaces `flake.lock` before `flake.nix`, and fsyncs
the directory. In-process failure attempts to restore both originals; a crash
between the two renames is detectable as a source/lock mismatch and recoverable
by planning the same target again. Such an outcome is reported partial and is
not blindly retry-safe.

The explicit CLI apply result is deliberately an uncommitted, reviewable change
to only `flake.nix` and `flake.lock`. The ordinary TUI records that exact pair
locally through the bounded managed-configuration save after the update review;
repository mechanics remain available only under Advanced. Deployment remains
a separate explicit operation. The update plan/apply primitives never create
or switch branches, merge, push, activate the controller, prepare PXE artifacts,
or deploy clients. After a successful managed save, the ordinary TUI invokes
the separate typed controller plan/apply boundary. It does not own Nix, network,
filesystem, or repository mutation logic. Its **Update Nixorium** task selects
only a discovered Development master or release, renders all typed candidate
checks plus a bounded scrollable patch, and accepts Enter on that review while
retaining the token-bound apply boundary. Candidate planning emits authored
phase events for lock generation, metadata/readiness evaluation, every
representative build, review preparation, and the final repository recheck;
the TUI renders those events with elapsed time and never parses Nix output.
It prevents exit during the save and subsequent controller activation.
Candidate planning
remains safe to cancel; the TUI does not offer downgrade targets.

Privileged/systemd operations retain detailed output in journald. Foreground
deployments stream output to private mode-0600 files under the administrator's
XDG state, alongside a separate mode-0600 authenticated per-host success
history. Important user-facing action reports are reduced in the application
layer to fixed typed fields—operation, state, bounded subject, and a generated
summary—and appended under a separate lock by atomically replacing a strict
mode-0600 newest-1000 record. Persistence failure is surfaced without changing
the already-observed operation outcome. Bounded typed list/detail operations
make records and deployment logs available to CLI/JSON and the TUI without a
database or arbitrary path reads. A small root-owned state directory contains
only active/recovery state that journald cannot provide; it is not an
alternative configuration database. Logs must never include credential input,
key contents, environment secrets, or command output known to contain secrets.

## Testing strategy

Testing is layered:

- unit tests cover validation, command plans, status aggregation, state
  transitions, redaction, host selection, bounded log reads, and cleanup decisions;
- adapter tests use temporary Git repositories and fake executables with
  recorded argument arrays and controlled output;
- Nix evaluation tests cover package/module exports, strict configuration,
  public metadata schemas, template generation and inputs;
- NixOS VM tests cover first-run discovery, systemd ordering, Harmonia health,
  PXE start/stop/recovery, the remote worker's unit/socket/ownership and orphan
  recovery boundaries, mutual PXE/USB exclusion, permission boundaries, CLI
  status, fake-engine success/failure/retry, a forced-command SSH shutdown
  boundary, the group-private classroom worker with student exclusion, and real
  PTY traversals of reviewed installation, deployment, and power flows;
- the remote-client VM test uses a real signed Harmonia closure and exercises
  wrong signatures, unreachable cache, boot-media/disk/NIC/key refusals,
  post-Disko interruption, exact-operation resume without a second Disko run,
  completion, explicit reboot, and installed-revision verification;
- offline equivalence continues comparing the direct and bundled client
  derivations;
- a QEMU PXE scenario is added when deterministic ProxyDHCP behavior can be
  isolated;
- physical validation separately covers firmware varieties, NICs, disk wipe,
  DHCP coexistence, power loss, and multi-client deployment.

Every implementation increment runs the smallest relevant tests plus the
repository validation matrix required by `skills/nixorium-developer`.
Evaluation alone is not evidence that affected packages or host roles build.

## Risks and open questions

- A multi-address controller interface can make runtime PXE address selection
  ambiguous; preparation prefers the configured hint and otherwise fails
  closed unless exactly one usable non-static, non-link-local IPv4 candidate
  is present.
- Address changes can interrupt controller connectivity; systemd cleanup and
  reboot reconciliation need VM and hardware testing before the workflow is
  called safe.
- A single configured interface can carry both laboratory and institutional
  traffic. Public defaults scope services to that interface but cannot safely
  guess a narrower institutional DHCP source range; physical deployments must
  review whether downstream source-specific overrides are appropriate.
- Git cannot safely include private keys or plaintext credentials; key and
  password flows need adversarial tests for files, process arguments, logs,
  and Nix store references.
- Go module vendoring and Nix packaging must remain reproducible and must not
  add network use to installed management commands.
- Hardware diversity may invalidate assumptions about interface ownership,
  UEFI PXE, disk naming, and `snponly.efi`; physical validation remains distinct
  from VM validation.
- PXE still cannot provide authenticated duplicate enrollment without a
  controller protocol. USB/SSH reserves one configured identity through its
  controller worker, but that guarantee does not retroactively apply to the
  standalone PXE installer.

The following decisions are recorded separately:

- [ADR-0001: terminal-first management](adr/0001-terminal-first-management.md)
- [ADR-0002: Go and Bubble Tea](adr/0002-go-bubble-tea.md)
- [ADR-0003: structured deployment settings](adr/0003-structured-deployment-settings.md)
- [ADR-0004: narrow privileged actions](adr/0004-narrow-privileged-actions.md)
- [ADR-0005: systemd-owned runtime services](adr/0005-systemd-owned-runtime-services.md)
- [ADR-0006: interface-scoped laboratory firewall](adr/0006-interface-scoped-firewall.md)
- [ADR-0007: local guided client enrollment](adr/0007-local-guided-client-enrollment.md)
- [ADR-0008: bounded private operation records](adr/0008-bounded-private-operation-records.md)
- [ADR-0009: bounded read-only Git review](adr/0009-bounded-read-only-git-review.md)
- [ADR-0010: reviewed local Git commits](adr/0010-reviewed-local-git-commits.md)
- [ADR-0011: guided upstream updates](adr/0011-guided-upstream-update.md)
- [ADR-0012: preparation-bound PXE controller address](adr/0012-preparation-bound-pxe-address.md)
- [ADR-0013: guided software declarations](adr/0013-guided-software-declarations.md)
- [ADR-0014: reviewed client shutdown](adr/0014-reviewed-client-shutdown.md)
- [ADR-0015: controller-first capabilities](adr/0015-controller-first-capabilities.md)
- [ADR-0016: explicit shared and controller software scopes](adr/0016-shared-software-scopes.md)
- [ADR-0017: role-aware network interfaces](adr/0017-role-aware-network-interfaces.md)
- [ADR-0018: revision-bound controller bootstrap](adr/0018-revision-bound-controller-bootstrap.md)
- [ADR-0019: deployment-owned package-base pin](adr/0019-deployment-owned-package-base.md)
- [ADR-0020: laboratory-owned system updates](adr/0020-autonomous-package-base-updates.md)
- [ADR-0021: reviewed USB installation over verified SSH](adr/0021-reviewed-usb-ssh-installation.md)
- [ADR-0022: reviewed cleanup of old system generations](adr/0022-reviewed-generation-cleanup.md)
- [ADR-0023: reviewed recovery of interrupted operations](adr/0023-reviewed-recovery-of-interrupted-operations.md)
- [ADR-0024: encrypted controller backups](adr/0024-encrypted-controller-backups.md)
- [ADR-0026: proportionate confirmation for recovery](adr/0026-proportionate-confirmation-for-recovery.md)
- [ADR-0033: one system per class of identical client computers](adr/0033-client-classes.md)
- [ADR-0034: deployment migrations](adr/0034-deployment-migrations.md)
