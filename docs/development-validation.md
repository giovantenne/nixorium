# Development validation

Nixorium uses a validation pyramid. The normal edit-test loop must stay fast;
expensive system builds and virtual machines are selected only when the changed
boundary can affect them. The complete matrix is a checkpoint, not a default
development command.

## Validation levels

| Command | Purpose | Run it when |
|---|---|---|
| `./scripts/test-go.sh [packages/flags]` | Incremental Go tests with the locked compiler | During Go edits; defaults to `./...` |
| `./scripts/validate.sh` | Reproducible source gate | After a coherent change |
| `./scripts/validate.sh --eval` | Complete `mkLab` contract evaluation | Nix schemas, Flake API, host composition, package scopes, or module wiring changed |
| `./scripts/validate.sh --management-vm` | Controller and management integration | Operational adapters, privileged boundaries, controller lifecycle, or end-to-end TUI/CLI flows changed |
| `./scripts/validate.sh --client-installer-vm` | Installer integration | Enrollment, Disko installation, or installer runtime behavior changed |
| `./scripts/validate.sh --remote-client-installer-vm` | USB/SSH live-client boundary | Remote helper, signed cache transfer, live-session identity, disk/reboot receipts, or resume semantics changed |
| `./scripts/validate.sh --ci` | Evaluation-only source and template graph | CI and release-source evaluation |
| `./scripts/validate.sh --full` | Complete build, VM, template, and offline-equivalence checkpoint | Required in release-tag CI; local milestone/cross-cutting checks and optional release preflight |
| `nix develop --file tests/source-checks.nix security-shell --command ./scripts/security-check.sh` | Pinned Go static and known-vulnerability analysis | Security-sensitive Go changes and the dedicated security workflow |
| `nix develop --file tests/source-checks.nix lint-shell --command ./scripts/lint.sh` | ShellCheck and errcheck alone, with the pinned tools | Shell or Go error-handling edits when only the linters are needed; the default gate runs it |

The default gate checks whitespace, shell syntax, shell regression tests,
ShellCheck over every shell script, errcheck over the Go code, generated
documentation, allowlisted canonical-copy coherence, the Nix data schemas, and
the Go package with its unit tests. It also runs the packaged
command with an otherwise empty `PATH` to prove that required external tools
have a wrapper fallback. Its Nix expression imports the exact `nixpkgs` revision
from `flake.lock` directly. It deliberately avoids evaluating
`defaultLab`, so a warm run remains suitable for frequent use.

It also runs `bash scripts/check-agent-guidance.sh`: a cached Go test binary
uses the real CLI parser on instruction examples and checks links, discovery,
and maintainer-copy equality. It only reads the checkout and never executes
documented operations. The same check runs in the management-command CI job;
the `--ci` source/template job remains evaluation-only. See the
[guidance maintenance map](agent-guidance.md) for the required semantic review.

For Go edits, use the incremental runner. It accepts ordinary `go test`
arguments and retains Go's build/test cache:

```sh
./scripts/test-go.sh
./scripts/test-go.sh ./internal/presentation/...
./scripts/test-go.sh ./internal/presentation/... -run TestSoftware
```

To avoid even the shell startup cost, enter the locked toolchain once and keep
the shell open:

```sh
nix --extra-experimental-features 'nix-command flakes' \
  develop --file tests/source-checks.nix go-shell
go test ./...
```

Run the default gate before considering the change complete; it repeats all
Go tests in the reproducible package build and checks shell, docs and schemas.
Neither development command runs a VM or builds NixOS systems. Do not use
`-count=1` routinely: it deliberately disables Go's test-result cache.

The dedicated security workflow validates the workflow files with `actionlint`
and runs `staticcheck` and `govulncheck` from the same locked `nixpkgs`
revision. `staticcheck` is deterministic for that lock; `govulncheck` consults
the current Go vulnerability database, so a scheduled run can find a newly
published advisory without a source change. GitHub Actions also performs a
manual-build CodeQL analysis of the Go commands and publishes its results
through code scanning. These tools complement review of NixOS, shell,
privilege, network, and credential boundaries; they do not prove that a
deployment is secure.

`--eval` adds `checks.x86_64-linux.mk-lab` and the complete workspace API
assertions (`workspace-template`, `workspace-preparation`, `workspace-runtime`,
`workspace-candidate`, `workspace-rejection`) in separate evaluators. It is the
normal escalation for Nix behavior that does not require booting a machine.
Presentation-only Go refactors do not require a VM when focused unit tests cover
the changed state transitions. Use the management VM when behavior crosses the
terminal, process, filesystem, network, privilege, or systemd boundary.

The VM modes include the fast gate. They are intentionally not part of
`--eval`: the management VM contains end-to-end terminal flows, the PXE client
installer VM exercises its local installation path, and the remote-client VM
uses a real signed Harmonia closure across the SSH/systemd/disk boundary. All
have materially higher fixed cost. The remote VM simulates the supported live
ISO contract; it does not certify the official ISO, VirtualBox networking, or
physical firmware and storage.

The installed targets in both installer VMs disable VirtualBox guest additions
through their shared QEMU-only instrumentation module. Otherwise systemd waits
for the absent `dev-vboxguest.device` before reaching `multi-user.target`, even
though the guest service has a virtualization condition. The tests assert that
the service is absent; production configurations retain their VirtualBox
default. This fixture optimization does not qualify VirtualBox support.

USB/SSH coverage is deliberately layered. Shell tests own exact live-installer
preflight predicates, Go adapter tests own the pinned SSH command contract, and
worker tests own the ordered receipt, log-publication, credential-revocation,
and reservation-release transition. The management VM owns durable recovery
and the controller systemd sandbox; the remote-client VM owns the signed cache,
independent job, Disko receipt, installation, and booted target. A runtime USB
regression must add a deterministic test at the lowest responsible layer and,
when the failure depended on filesystem, systemd, or network reality, a fixture
in the closest VM. Passing either VM alone does not prove the whole workflow.

There is currently no automated test that drives the public TUI from a
controller VM into an official NixOS Minimal ISO VM. The documented official
ISO acceptance run therefore remains a required separate checkpoint for that
cross-machine user journey; it must not be represented as covered by the
simulated remote-client VM.

## Deployment migration compatibility

The reusable `.github/workflows/migrations.yml` job runs on pull requests and
master pushes, and inside full validation for releases, nightly runs and manual
checks. It uses a complete checkout (`fetch-depth: 0`) with release tags and
the locked Go toolchain:

```sh
NIXORIUM_REQUIRE_MIGRATION_FIXTURES=1 ./scripts/test-go.sh ./internal/deploymigrate -count=1 -v
```

This gate requires Git history, the `v3.0.0` baseline tag and the current site
template. Missing fixtures fail instead of skipping. It checks every available
stable/beta release template in the supported range, comparing the complete
`modules/` and `scripts/` trees recursively with only the documented drift
exceptions. Missing modules, unreadable files and symbolic links fail the
comparison. The scripts directory may be absent after all scripts move into
core; any remaining script on the other side still counts as a difference.
The gate also verifies that the current template needs no migration. The
dedicated run disables test caching because the set of release tags is part
of its input.

The packaged Go tests remain unchanged in scope (`go test ./...`), but their
filtered source intentionally omits Git history and most template files. They
may skip these two checkout-only tests; a successful package build alone is
not migration compatibility evidence. Release publication waits for the
migration job as well as the full validation shards.

## Shell and error-handling lint

The default gate runs `scripts/lint.sh` before its Nix builds, in the `lint-shell`
of `tests/source-checks.nix`: ShellCheck, errcheck and the locked Go compiler from
the `flake.lock` revision of `nixpkgs`. The management-command CI job runs the
same command. To run only the linters:

```sh
nix --extra-experimental-features 'nix-command flakes' \
  develop --file tests/source-checks.nix lint-shell --command ./scripts/lint.sh
```

**ShellCheck** reads every tracked or new `*.sh` file: `install.sh`, `setup.sh`,
`scripts/`, `scripts/lib/`, `templates/site/scripts/` and `tests/`. It fails on
warnings and errors (`--severity=warning`); style and info notes do not fail
the gate. There is no `.shellcheckrc` because no global exclusion is justified.
When it fails:

- Fix the script: quote the expansion, use `read -r`, declare and assign in
  separate statements, or remove the unused variable.
- Where a finding is a false positive, or the fix would change what an
  installer does (for example variables set for the sourcing caller, SC2034),
  add a `# shellcheck disable=SCxxxx # reason` directive directly above that
  command. Never disable a check for a whole file or the repository.

**errcheck** runs in its default mode: it reports a call in non-test Go code
whose returned `error` is dropped. Test files are skipped (`-ignoretests`):
their fixtures fail through the test's own assertions. When it fails:

- Handle the error, or return it with context like the surrounding code.
- When dropping the result is the decision (cleanup after a commit, an unlock
  on the way out), write `_ = call()`. errcheck accepts it and the reader sees
  the intent; `defer func() { _ = call() }()` does the same for a deferred call.
- `.errcheck-exclude` lists functions whose error is never worth checking:
  closing a handle that was only read, `os.Remove`, `os.RemoveAll`, and
  `fmt.Fprint*` to a terminal or caller-supplied stream. An entry matches by
  function name everywhere, so add one only for a call that never matters. A
  write, a lock or a commit must be checked; `Flock` is deliberately absent so a
  missing lock error is still reported.

## Dependency updates

Both proposals arrive as pull requests that nobody merges automatically.

- **Dependabot** (`.github/dependabot.yml`) opens a weekly pull request for the
  Go modules, with minor and patch updates in one group, and a weekly one for
  GitHub Actions. A change to `go.mod` or `go.sum` also changes the vendored
  dependency hash: update `vendorHash` in `pkgs/nixorium.nix` (set it to
  `lib.fakeHash`, run `nix build --file tests/source-checks.nix nixorium
  --no-link`, copy the reported hash), then run `./scripts/validate.sh`.
- **The monthly nixpkgs proposal** (`.github/workflows/update-flake.yml`) runs on
  the first day of each month and from the Actions tab. It runs
  `nix flake update nixpkgs` and opens or refreshes the `update-nixpkgs` pull
  request, labelled `dependencies`, `nixpkgs` and `do-not-automerge`, with
  `flake.lock` as its only change. The pull request says that
  `./scripts/validate.sh --eval` and the VM tests decide: run `--eval` on the
  branch, add the VM test a changed package or module could affect, and merge
  only when they pass. Pull requests opened by an Action do not start the
  Validate and Security workflows; close and reopen the pull request to run
  them, or start *Full validation* on the branch. The repository setting
  "Allow GitHub Actions to create and approve pull requests" must be enabled.

## Selecting the smallest sound gate

- Go domain, application, adapter, or presentation logic: default gate; add
  `--management-vm` only for an affected integration boundary.
  The management VM also exercises workspace review/save with real Git/Nix as
  the unprivileged administrator, including private deployment validators,
  tracked-source drift, first creation and atomic profile replacement.
- JSON/Nix settings validation: default gate plus `--eval`.
- `lib.mkLab`, built-in module composition, or software scope semantics:
  `--eval`, followed by the affected real host build before completion.
- Controller service or privileged operation: `--management-vm` and the
  controller build.
- Disko or client installer runtime: `--client-installer-vm` and the affected
  installer/client build.
- USB/SSH worker/helper, credentials, signed transfer, remote Disko receipt, or
  resume/reboot behavior: `--management-vm` for the controller side and
  `--remote-client-installer-vm` for the remote side, plus the controller,
  representative client, and remote-installer bundle builds.
- Netboot, PXE firmware, assets embedded in systems, inputs, or offline bundle
  plumbing: use the complete checkpoint because several outputs must agree.
- Release preparation: focused local gates, optionally followed by `--full`;
  the release-tag workflow must pass `--full` before publication.

Do not run `--full` repeatedly while editing. First make the default gate green,
then run the single affected evaluator, VM, or build. A failure at a higher
level should be reproduced with the narrowest command that still exercises it.

## Performance model

The default gate uses `tests/source-checks.nix` instead of resolving checks
through the public Flake output. This avoids constructing the full laboratory
graph merely to test schemas or compile Go. Nix still verifies the locked
`nixpkgs` source, `buildGoModule` still runs the Go unit tests, and the isolated
runtime check exercises a real Git-backed command through the installed wrapper.
The package source contains only Go sources, module metadata, `VERSION`, and the
JSON fixtures consumed by Go tests, so documentation or unrelated Nix edits do
not invalidate Go compilation.

The package explicitly runs `go test ./...`, including `internal/` and developer
commands. `buildGoModule` otherwise limits its tests to the installed
`subPackages`, which would silently omit domain, application, adapter and TUI
tests. Git is a test dependency for the real temporary-repository fixtures.

The guidance checker also compiles from code-only sources and reads instruction
files at runtime. Editing skills or AGENTS files therefore reruns a small check
without rebuilding the management application or any system closure.
The documentation generator is a separate code-only command; its check reads
`docs/tui-gallery.md` in a small derivation. Editing narrative or generated
prose does not invalidate the packaged management application.

The complete gate submits related outputs in bounded `nix build` groups.
`tests/validation-groups.nix` is shared by full validation and evaluation CI;
its membership must cover every declared Flake check exactly once. Missing,
unexpected or duplicated checks fail before any group can be skipped. Each
group shares its Flake/module evaluation and normal Nix build scheduling, then
releases that evaluator's memory before unrelated graphs are evaluated.
The base and workspace API scenarios are separate checks so each releases
unrelated scenario graphs. Limiting build jobs alone does not bound evaluator
memory; a single invocation for every check can otherwise cause heavy swapping.
For the generated site it builds the management executable once and reuses the
result for all CLI checks instead of evaluating `nix run` for every command.

CI evaluates those check groups, upstream systems and template outputs through
`tests/ci-eval.nix`, avoiding repeated evaluation within related groups.
Each group shares its NixOS module graphs within one evaluator; separate groups
bound memory use. All declared checks are included, and import-from-derivation
remains disabled. Profile variants are still evaluated independently because
they change the temporary deployment's declarations.

Pull requests and pushes to `master` run Go packaging/tests, the lint described
below and `--ci`, retaining the 15-minute limit per job. Full validation lives in the reusable
`full-validation.yml` workflow. The release workflow for `v*.*.*` tags,
including prereleases, validates metadata first and then calls it; it also runs
nightly on `master` and on demand from the Actions tab, so failures surface
before a tag. Every job checks out the event's exact commit. Publication depends
on every full-validation job; a failed, cancelled or timed-out shard leaves the
tag without a GitHub Release.

`--full` splits with `NIXORIUM_FULL_SHARD`: one group of
`tests/validation-groups.nix` builds only that group, and `systems` runs the
representative system builds, template profiles (one after another) and offline
equivalence. A planning job lists the groups from that file, so a new group
always gets its own job; an unknown shard name is rejected. Without the
variable, `--full` still runs everything, as it does locally.

Evaluating a generated deployment's outputs passes through its complete host
configuration and needs several GiB. The template profiles therefore run one
at a time in a shard, and site packages are built from a separately evaluated
derivation, so a builder never competes with an evaluator still holding that
memory. A 16 GB hosted runner otherwise runs out of memory and is shut down.

Each disposable Ubuntu runner reclaims unused preinstalled SDK space, enables
and checks KVM, and runs one Nix build at a time with four cores. Nix build and
silence timeouts are disabled, while test-specific deadlines are preserved.
Each job has a 240-minute limit within GitHub's
[maximum hosted duration of six hours](https://docs.github.com/en/actions/reference/limits).
Each shard's log is retained for 14 days when artifact upload can run; GitHub's
job log also remains available. Release notes and logs live outside the
checkout so they do not change the Flake source being qualified.

Full local release preflight is optional; successful full CI on the tagged
commit is mandatory. If the full matrix exceeds hosted disk, memory or runtime
limits, publication stays blocked until the runner or workload is addressed.
Do not substitute evaluation-only success for full qualification.

Validation uses a persistent evaluation cache at
`${XDG_CACHE_HOME:-$HOME/.cache}/nixorium-validation`. Set
`NIXORIUM_VALIDATION_CACHE_HOME` only when an isolated cache is required. An
empty cache is expected to be slower because locked sources must first be
materialized. Validation creates no persistent result links and must never run
Nix store garbage collection.

## Maintaining the pyramid

Deployment-template reset has real-Git transaction tests (backup, ignored files,
stale snapshots and interrupted-checkout recovery), plus unprivileged real-Nix
and coordination-gate checks in the management VM.

New regression tests belong at the lowest level that proves the invariant:

1. pure Go or shell unit test;
2. direct Nix schema assertion;
3. complete `mkLab` evaluation;
4. one targeted VM or real closure build;
5. full release checkpoint.

The internal workspace schema has a shared raw-JSON corpus in
`tests/workspace-validation-cases.json`. Both Go and Nix check rejection and
normalization, including duplicate object keys, exact field names, nulls,
ordered favorites and sorted extension sets. Run the focused checks with
`./scripts/test-go.sh ./internal/domain -run Workspace` and
`nix build --file tests/source-checks.nix workspace-schema --no-link`.
The evaluator takes JSON text, not an attrset: decoding it first would erase
duplicate keys. These tests validate data only, not installed applications,
extension loading, student-home changes, or a public management workflow.

`workspace-resolution` checks the internal catalog/baseline resolver, complete
target coverage (including controller-only), package and extension dependencies,
and unavailable, blocked or mismatched package identities. Synthetic packages
cover failure modes; a separate assertion resolves an extension from the locked
package set. No manifest is read from a derivation during evaluation. Passing
this check proves neither live installed state nor extension loading.

The workspace API checks cover preparation against generated system
packages, controller-only mode, downstream removals, unchanged representative
system derivations and template compatibility without workspace input.
`workspace-offline` compares system derivations and workspace metadata with
the serialized installer in preparation-only, runtime-enabled laboratory and
runtime-enabled controller-only modes. `workspace-systems` builds a managed
controller, representative client and controller-only system. Both build
checks belong to the full checkpoint, not the quick loop.

The focused `workspace-seed` and `workspace-seed-pinned` checks build the
internal preference payload. They read compiled dconf values using the pinned
GNOME schemas, verify copied preferences remain editable, check browser/editor
files and extension links, and reject inconsistent extension manifests. The
first uses a synthetic extension; the second checks a real pinned extension
payload. Run both, plus `desktop-profile`, through `tests/source-checks.nix`.
They are full-checkpoint checks, not part of the fast edit loop. They do not
activate homes, exercise the reset service, or prove VS Code loads an extension.

The internal home-reset engine has ordinary Go filesystem tests under
`internal/homereset`. Run them with
`./scripts/test-go.sh ./internal/homereset -race`. The dedicated
`nix build --file tests/source-checks.nix home-reset-filesystem-vm --no-link`
check adds real same-filesystem file/directory bind mounts and nested Btrfs
subvolumes on a disposable VM disk. It also exercises immutable-seed validation,
account ownership, a held login barrier, active student-process rejection,
whole-home preflight, private snapshot sanitization, configured snapshot rotation (lowering it, 0 and back),
restore ownership, editable preferences and dconf/wallpaper composition.
A failure before deletion discards its own work. Simulated interruptions
before and after the read-only snapshot, and after publication, recover at
the next attempt without losing the retained snapshot or repeating its
publication; a recovery that fails again records `recovery.json` and blocks
further attempts across a VM reboot.
Negative lifecycle cases assert the rejection reason, not just any error.
These are internal engine tests, not proof of systemd ordering, deployment
activation. Mount/lifecycle tests are explicitly disabled
outside that fixture. The VM belongs to the full checkpoint, not the quick loop.

The separate `workspace-reset-service-vm` check imports the internal service
module in a minimal system. It verifies successful boot ordering and the
packaged helper's fixed root-only entry point, then performs real NixOS
configuration switches while a student-owned process runs. A seed update
preserves the process and session files until the next boot. Retained failure evidence blocks the display-manager fixture and normal
user sessions on reboot. This check uses a small login consumer, not GNOME;
the workspace API checks, `workspace-systems`, `workspace-offline` and `desktop-profile` own
the separate generated-system, offline and template-preference contracts.
Run it through `tests/source-checks.nix`; it is also in the full checkpoint.

`workspace-editor-vm` reuses that reset fixture with the locked VS Code and
Live Server packages. It runs a real Extension Host as the student under Xvfb,
reads the default home paths, checks the loaded package identity/version and
editable preferences, activates Live Server and requests a page over loopback.
The VM blocks all non-loopback output, checks both extension-update settings
and editor updates are disabled, switches generations without changing the
active student's files, and boots the new preferences. A further generation
removes the extension; the next boot must remove it from editor discovery too.
This qualifies the pinned pair in a disposable system, not arbitrary plugins,
a full GNOME login, newer vendor releases, or a physical lab deployment.

```sh
nix --extra-experimental-features 'nix-command flakes' \
  build --file tests/source-checks.nix workspace-editor-vm --no-link
```

`programming-profile-vm` qualifies the template's Programming profile the same
way: the managed reset restores its extensions (linked, or copied for the
debuggers that write into their own folder), every one activates offline in
the pinned VS Code, the C/C++, Java, Python and PHP toolchains run as the
student, PHP loads Xdebug and mysqli, and the teaching MySQL server listens on
loopback only, survives a rebuild-time tmpfiles pass and is empty after boot.
It does not cover GNOME or Marketplace pins, which depend on an external
service; check a Marketplace extension on one computer instead. MySQL
Workbench has its own check, `mysql-workbench-vm`: in a real GNOME login
without a secret service it opens the connection the application offers on
first start and runs a query as `root`.

```sh
nix --extra-experimental-features 'nix-command flakes' \
  build --file tests/source-checks.nix programming-profile-vm --no-link
```

Both checks also belong to `--full`; ordinary `--quick` and `--eval` do not run
the editor or the VM.

`session-state-vm` boots a real GNOME automatic login and checks the
power-control session helper: an untouched login reports `unused`, keyboard
input reports `active`, and the user's systemd manager session is not counted
as a login. The shell regressions cover the helper's other branches without a
VM:

```sh
nix --extra-experimental-features 'nix-command flakes' \
  build --file tests/source-checks.nix session-state-vm --no-link
```

`stay-active-vm` boots the same kind of GNOME login with the Caffeine
extension: it is enabled and off at sign-in, turning it on holds a session idle
inhibitor, and the lab screensaver's own check (taken from
`scripts/screensaver-monitor.sh`) sees it; turning it off releases it. A
window that opens fullscreen, as the screensaver does, holds no inhibitor:
Caffeine's fullscreen rule is off.

`printer-hotplug-vm` starts `configure-printer@` for a USB printer that has
nothing left to set up, as a printer event replayed during a NixOS release
change does: the helper exits 1, and the desktop module makes that no failure
of the unit, so a controller apply or client update is not stopped by it.

`staff-home-writes-vm` runs the root activation steps that write into the
administrator's and teacher's homes (core users, home-reset and desktop
modules, and the template's home profile) twice: once on clean homes, where the
files land owned by their users, and once after the teacher has replaced each
target with a symbolic link to a system file, which must stay unchanged.

Existing lower-level seed/resolution tests retain fast
failure coverage without launching the graphical application.

After the automated milestone, follow the documented VirtualBox recipe with
the official Minimal ISO. Keep that result separate from physical-hardware
evidence; neither is replaced by a simulated NixOS VM pass.

Do not move a test upward merely because a higher level can exercise it. When a
new integration scenario requires fixed sleeps or a full desktop closure,
also add a lower-level deterministic test for its state machine or validation
logic whenever possible.

## Isolated client firewall test

After changing client ingress rules, run:

```sh
nix develop --file tests/source-checks.nix network-shell --command scripts/check-client-firewall.sh
```

This uses the production rule generator in unprivileged user/network namespaces.
It refuses the host namespaces, creates only temporary virtual links, and checks
master access, peer denial, IPv6, loopback, external VNC and established peer
connections. No live firewall, gateway or client is changed. Run the mkLab
contract evaluation and affected system builds as well.

The same namespace test covers temporary Internet blocking, existing external
connections, IPv6, management reachability, firewall reload and unblock. The
management VM additionally exercises authenticated CLI dispatch, real systemd,
student denial and reboot restoration. On development hosts without KVM, run
the Internet scenario in the same management VM, using software emulation:

```sh
nix build --file tests/source-checks.nix internet-management-vm-tcg --no-link
```

### First administrator launch

`onboarding-vm` exercises the packaged TUI in a real pseudo-terminal: disclaimer
exit and acknowledgement, skipping telemetry without saving consent, invitation
on the next launch, remembered refusal and the unconfigured-client notice.
The fixture blocks external endpoints and starts no telemetry sender. For hosts
without KVM, run the same test using software emulation:

```sh
nix build --file tests/source-checks.nix onboarding-vm-tcg --no-link
```

The normal KVM check belongs to the full gate's management shard. Unit tests
cover update channel selection, persistent cache/dismissal, late replies and
rendering at 80×24, 120×30 and 180×45.

## Focused remote-backup integration

`nix build --file tests/source-checks.nix git-backup-vm-tcg --no-link -L`
exercises real SSH Git publication, original-key recovery, backup reminders
and the standalone Restore lab terminal on a disposable NixOS machine. It uses
CPU emulation when KVM is unavailable, without relaxing SSH host verification.
The management VM also verifies that a current offline archive clears the
advisory backup reminder. Run it without KVM using
`nix build --file tests/source-checks.nix management-vm-tcg --no-link -L`.
The backup VM checks encrypted account recovery and the prepared local Nix
source, including offline settings equivalence. No provider account or real
laboratory is used.
