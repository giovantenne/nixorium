package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/giovantenne/nixorium/internal/domain"
)

const (
	minimumFreeBytes       = uint64(10 * 1024 * 1024 * 1024)
	sshProbeTimeout        = 500 * time.Millisecond
	hostSystemProbeTimeout = 3 * time.Second
)

type DoctorOptions struct {
	Full bool
}

type Source interface {
	LabMeta(context.Context, string) (domain.LabMeta, error)
	DeploymentStatus(context.Context, string) (domain.DeploymentStatus, error)
	GitState(context.Context, string) (domain.GitState, error)
	GitRevision(context.Context, string) (string, error)
	ServiceState(context.Context, string) domain.ServiceState
	PXEPreparation(context.Context, string, domain.LabMeta) domain.PXEPreparationState
	InterfaceAddresses(string) ([]string, error)
	AddressOwners(string) ([]string, error)
	FreeBytes(string) (uint64, error)
	CacheKeyState(context.Context, string) (domain.CacheKeyState, error)
	CacheHealth(context.Context, string, int) error
	ListeningPorts() ([]domain.PortUse, error)
	SSHStatus(context.Context, []domain.HostMeta, time.Duration) map[string]domain.SSHProbe
	CurrentSystems(context.Context, []domain.HostMeta, time.Duration) map[string]domain.HostSystemProbe
	DeploymentHistory(string) (domain.DeploymentHistory, error)
	ControllerBuild(context.Context, string, string) error
	CommandAvailable(string) bool
}

type Inspector struct {
	source Source
	now    func() time.Time
}

func NewInspector(source Source) *Inspector {
	return &Inspector{source: source, now: time.Now}
}

func (i *Inspector) Status(ctx context.Context, repository string) (domain.StatusReport, error) {
	return i.status(ctx, repository, true, true)
}

// Overview loads evaluated identities and current PXE unit state, without
// evaluating system closures, installation artifacts or client reachability.
func (i *Inspector) Overview(ctx context.Context, repository string) (domain.StatusReport, error) {
	return i.status(ctx, repository, false, true)
}

// Startup observes only local Git and service state. Even labMeta evaluation can
// resolve every workspace target, so no Nix output belongs on this path.
func (i *Inspector) Startup(ctx context.Context, repository string) (domain.StatusReport, error) {
	return i.status(ctx, repository, false, false)
}

// Inventory supplies evaluated identities for selection, without making a
// readiness claim. The selected operation performs its own complete preflight.
func (i *Inspector) Inventory(ctx context.Context, repository string) (domain.StatusReport, error) {
	report, err := i.Startup(ctx, repository)
	if err != nil {
		return report, err
	}
	report.Meta, err = i.source.LabMeta(ctx, report.Repository)
	if err != nil {
		return report, domain.EvaluationError("labMeta", err)
	}
	return report, nil
}

func (i *Inspector) status(ctx context.Context, repository string, full, evaluate bool) (domain.StatusReport, error) {
	root, err := filepath.Abs(repository)
	if err != nil {
		return domain.StatusReport{}, fmt.Errorf("resolve repository path: %w", err)
	}

	var meta domain.LabMeta
	var deployment domain.DeploymentStatus
	if evaluate {
		meta, err = i.source.LabMeta(ctx, root)
		if err != nil {
			return domain.StatusReport{}, domain.EvaluationError("labMeta", err)
		}
		deployment, err = i.source.DeploymentStatus(ctx, root)
		if err != nil {
			return domain.StatusReport{}, fmt.Errorf("evaluate deploymentStatus: %w", err)
		}
	}
	gitState, err := i.source.GitState(ctx, root)
	if err != nil {
		return domain.StatusReport{}, fmt.Errorf("inspect Git worktree: %w", err)
	}

	preparation := domain.PXEPreparationState{}
	var artifacts []domain.ArtifactState
	if full {
		preparation = i.source.PXEPreparation(ctx, root, meta)
		artifacts = preparation.Artifacts
	}
	listener := i.source.ServiceState(ctx, PXEListenerUnit)
	network := i.source.ServiceState(ctx, PXENetworkUnit)
	pxeState := ObservePXELifecycle(listener, network, preparation)
	report := domain.StatusReport{
		SchemaVersion: domain.SchemaVersion,
		Operation:     "status",
		GeneratedAt:   i.now().UTC(),
		State:         "ready",
		Repository:    root,
		Meta:          meta,
		Deployment:    deployment,
		Git:           gitState,
		Services: []domain.ServiceState{
			i.source.ServiceState(ctx, HarmoniaUnit),
			listener,
			network,
		},
		PXE:            pxeState,
		PXEPreparation: preparation,
		Artifacts:      artifacts,
	}
	if !evaluate {
		report.State = "unchecked"
	} else if !deployment.Ready {
		report.State = "action-required"
	}
	if free, freeErr := i.source.FreeBytes("/nix/store"); freeErr == nil {
		report.StoreFreeBytes = &free
		report.StoreSpaceLow = free < minimumFreeBytes
	}
	if gitState.Dirty {
		report.Warnings = append(report.Warnings, "deployment repository has uncommitted changes")
	}
	if preparation.Present && !preparation.Ready {
		report.Warnings = append(report.Warnings, "managed PXE preparation is stale or invalid: "+preparation.Detail)
	}
	if pxeState.Mode == "degraded" || pxeState.Mode == "recovery-required" {
		report.Warnings = append(report.Warnings, "PXE lifecycle requires recovery: "+pxeState.Detail)
	}
	for _, service := range report.Services {
		if !service.Loaded {
			report.Warnings = append(report.Warnings, service.Name+" is not installed")
		} else if service.Name == "nixorium-harmonia.service" && !service.Active {
			report.Warnings = append(report.Warnings, service.Name+" is inactive")
		}
	}
	return report, nil
}

func (i *Inspector) Hosts(ctx context.Context, repository string) (domain.HostsReport, error) {
	return i.hosts(ctx, repository, "")
}

// Host observes one exact client identity from the evaluated inventory. It is
// intentionally separate from Hosts so focused workflows do not wake, probe,
// or label unrelated powered-off computers.
func (i *Inspector) Host(ctx context.Context, repository, name string) (domain.HostsReport, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.HostsReport{}, errors.New("client identity is required")
	}
	return i.hosts(ctx, repository, name)
}

func (i *Inspector) hosts(ctx context.Context, repository, requested string) (domain.HostsReport, error) {
	root, err := filepath.Abs(repository)
	if err != nil {
		return domain.HostsReport{}, fmt.Errorf("resolve repository path: %w", err)
	}
	meta, err := i.source.LabMeta(ctx, root)
	if err != nil {
		return domain.HostsReport{}, domain.EvaluationError("labMeta", err)
	}
	rekeyDuringTransition(i.source, meta)
	hostsToObserve := meta.Clients.Hosts
	operation := "hosts"
	if requested != "" {
		operation = "host"
		hostsToObserve = nil
		for _, host := range meta.Clients.Hosts {
			if host.Name == requested {
				hostsToObserve = []domain.HostMeta{host}
				break
			}
		}
		if len(hostsToObserve) == 0 {
			return domain.HostsReport{}, fmt.Errorf("client identity %q is not in the evaluated inventory", requested)
		}
	}
	revision, err := i.source.GitRevision(ctx, root)
	if err != nil {
		return domain.HostsReport{}, fmt.Errorf("inspect desired Git revision: %w", err)
	}
	ssh := i.source.SSHStatus(ctx, hostsToObserve, sshProbeTimeout)
	observable := make([]domain.HostMeta, 0, len(hostsToObserve))
	for _, host := range hostsToObserve {
		if probe, found := ssh[host.Name]; found && probe.SSH == domain.SSHAvailable {
			observable = append(observable, host)
		}
	}
	current := i.source.CurrentSystems(ctx, observable, hostSystemProbeTimeout)
	history, historyErr := i.source.DeploymentHistory(root)
	lastSuccessful := map[string]domain.LastSuccessfulDeployment{}
	historyDetail := ""
	if historyErr != nil {
		historyDetail = "last successful deployment history is unavailable: " + historyErr.Error()
	} else {
		lastSuccessful = history.Hosts
	}
	hosts, deployment := hostStatuses(hostsToObserve, ssh, current, lastSuccessful, revision)
	state := "available"
	for _, host := range hosts {
		if host.SSH != domain.SSHAvailable {
			state = "partial"
			break
		}
	}
	if historyErr != nil {
		state = "partial"
	}
	return domain.HostsReport{
		SchemaVersion:   domain.SchemaVersion,
		Operation:       operation,
		GeneratedAt:     i.now().UTC(),
		State:           state,
		Repository:      root,
		DesiredRevision: revision,
		Deployment:      deployment,
		HistoryDetail:   historyDetail,
		Hosts:           hosts,
	}, nil
}

func (i *Inspector) Doctor(ctx context.Context, repository string, options DoctorOptions) (domain.DoctorReport, error) {
	status, err := i.Status(ctx, repository)
	if err != nil {
		return i.degradedDoctor(ctx, repository, err), nil
	}
	report := i.doctorFromStatus(ctx, status, options)
	i.addLocalFindings(ctx, repository, &report)
	return report, nil
}

type clockSource interface {
	ClockSynchronized() (bool, error)
}

// degradedDoctor still reports every check that needs no evaluated
// configuration when the laboratory cannot be read.
func (i *Inspector) degradedDoctor(ctx context.Context, repository string, statusErr error) domain.DoctorReport {
	root, err := filepath.Abs(repository)
	if err != nil {
		root = repository
	}
	report := domain.DoctorReport{SchemaVersion: domain.SchemaVersion, Operation: "doctor", GeneratedAt: i.now().UTC(), State: "errors", Repository: root}
	add := func(finding domain.Finding) {
		report.Findings = append(report.Findings, finding)
	}
	summary := strings.TrimSpace(statusErr.Error())
	if first, _, found := strings.Cut(summary, "\n"); found {
		summary = first
	}
	add(domain.Finding{ID: "CONFIG-EVAL", Level: domain.LevelError, Summary: "The laboratory configuration could not be read", Evidence: summary, Remediation: "Fix the first reported error; see What blocks (`nixorium recovery status`) for interrupted operations. Do not retry other operations."})
	for _, unit := range []string{HarmoniaUnit, PXEListenerUnit, PXENetworkUnit} {
		service := i.source.ServiceState(ctx, unit)
		if !service.Loaded {
			add(domain.Finding{ID: serviceFindingID(service.Name), Level: domain.LevelWarning, Summary: service.Name + " is not installed", Remediation: "Apply the saved configuration to this controller once it can be read."})
		} else if unit == HarmoniaUnit && !service.Active {
			add(domain.Finding{ID: serviceFindingID(service.Name), Level: domain.LevelWarning, Summary: service.Name + " is inactive", Evidence: service.State})
		} else {
			add(domain.Finding{ID: serviceFindingID(service.Name), Level: domain.LevelOK, Summary: service.Name + " is installed"})
		}
	}
	i.addCacheKeyFinding(ctx, root, add)
	if free, freeErr := i.source.FreeBytes(root); freeErr == nil {
		level, summary := domain.LevelOK, "Disk has at least 10 GiB available"
		if free < minimumFreeBytes {
			level, summary = domain.LevelWarning, "Available disk space may be too low for Nix builds"
		}
		add(domain.Finding{ID: "DISK-FREE", Level: level, Summary: summary, Evidence: formatGiB(free)})
	}
	for _, command := range []string{"nix", "git", "systemctl", "ssh"} {
		if !i.source.CommandAvailable(command) {
			add(domain.Finding{ID: "COMMAND-" + strings.ToUpper(command), Level: domain.LevelError, Summary: command + " is unavailable"})
		}
	}
	i.addLocalFindings(ctx, root, &report)
	report.State = "errors"
	return report
}

// addLocalFindings reports persistent blockers and the clock, when the source
// can observe them.
func (i *Inspector) addLocalFindings(ctx context.Context, repository string, report *domain.DoctorReport) {
	add := func(finding domain.Finding) {
		report.Findings = append(report.Findings, finding)
		if finding.Level == domain.LevelError {
			report.State = "errors"
		} else if finding.Level == domain.LevelWarning && report.State == "healthy" {
			report.State = "warnings"
		}
	}
	if recovery, ok := i.source.(RecoverySource); ok {
		for _, condition := range NewRecoveryInspector(recovery).Observe(ctx, repository).Conditions {
			level := domain.LevelError
			if condition.Kind == domain.RecoveryOperationBusy || condition.Kind == domain.RecoveryControllerChanged || condition.Kind == domain.RecoveryBackupDue || condition.Kind == domain.RecoveryNixOSOutdated || condition.Kind == domain.RecoveryDeferredUpdates || condition.Kind == domain.RecoveryNetworkChanging {
				level = domain.LevelWarning
			}
			remediation := condition.Next.Action
			if condition.Next.TUI != "" {
				remediation += " (" + condition.Next.TUI + ")"
			}
			if condition.Next.Command != "" {
				remediation += " `" + condition.Next.Command + "`"
			}
			add(domain.Finding{ID: "RECOVERY-" + strings.ToUpper(condition.Kind), Level: level, Summary: condition.Title, Evidence: condition.Detail, Remediation: remediation})
		}
	}
	if issue, found := flakePinIssue(i.source, repository); found {
		add(domain.Finding{ID: "PIN-OUTDATED", Level: domain.LevelError, Summary: "flake.lock does not match flake.nix; updating the computers will fail", Evidence: issue.Message, Remediation: "Select the configured version again in Maintenance → Update Nixorium (`nixorium update plan --target <configured version>`), or run `nix flake lock` in the deployment folder and save flake.lock in Maintenance → Review Git changes"})
	}
	if clock, ok := i.source.(clockSource); ok {
		if synchronized, err := clock.ClockSynchronized(); err == nil && !synchronized {
			add(domain.Finding{ID: "TIME-SYNC", Level: domain.LevelWarning, Summary: "The controller clock is not synchronized", Remediation: "Check network time (`timedatectl`); review expiry and update checks depend on a correct clock."})
		} else if err == nil {
			add(domain.Finding{ID: "TIME-SYNC", Level: domain.LevelOK, Summary: "The controller clock is synchronized"})
		}
	}
	if finding, found := lastControllerApplyFailure(i.source); found {
		add(finding)
	}
}

type operationRecordSource interface {
	OperationRecords(int) ([]domain.OperationRecord, error)
}

// lastControllerApplyFailure reports the latest controller apply when it
// failed, with its recorded cause, so Diagnostics shows it after the screen
// that reported it is gone. A later successful apply clears it.
func lastControllerApplyFailure(source any) (domain.Finding, bool) {
	records, ok := source.(operationRecordSource)
	if !ok {
		return domain.Finding{}, false
	}
	recent, err := records.OperationRecords(20)
	if err != nil {
		return domain.Finding{}, false
	}
	for _, record := range recent {
		if record.Operation != "controller-apply" && record.Operation != "setup-apply-controller" {
			continue
		}
		if record.State != "failed" {
			return domain.Finding{}, false
		}
		return domain.Finding{
			ID: "LAST-CONTROLLER-APPLY", Level: domain.LevelWarning,
			Summary:     "The last apply to the controller failed",
			Evidence:    record.RecordedAt.Local().Format("2006-01-02 15:04") + ": " + record.Summary,
			Remediation: "Fix the cause shown, then apply again in Maintenance → Apply to controller (`nixorium controller plan`).",
		}, true
	}
	return domain.Finding{}, false
}

func (i *Inspector) doctorFromStatus(ctx context.Context, status domain.StatusReport, options DoctorOptions) domain.DoctorReport {
	report := domain.DoctorReport{
		SchemaVersion: domain.SchemaVersion,
		Operation:     "doctor",
		GeneratedAt:   i.now().UTC(),
		State:         "healthy",
		Repository:    status.Repository,
	}
	add := func(finding domain.Finding) {
		report.Findings = append(report.Findings, finding)
		if finding.Level == domain.LevelError {
			report.State = "errors"
		} else if finding.Level == domain.LevelWarning && report.State == "healthy" {
			report.State = "warnings"
		}
	}

	add(domain.Finding{ID: "CONFIG-EVAL", Level: domain.LevelOK, Summary: "Lab configuration can be read", Evidence: fmt.Sprintf("labMeta schema %d, Nixorium %s", status.Meta.SchemaVersion, status.Meta.Version)})
	add(domain.Finding{ID: "NETWORK-SUBNET", Level: domain.LevelOK, Summary: "Lab network settings are consistent", Evidence: fmt.Sprintf("%s/%d; controller %s", status.Meta.Network.Base, status.Meta.Network.PrefixLength, status.Meta.Controller.StaticIP)})
	if status.Deployment.Ready {
		add(domain.Finding{ID: "DEPLOYMENT-READY", Level: domain.LevelOK, Summary: "Lab configuration is ready to deploy"})
	} else {
		add(domain.Finding{ID: "DEPLOYMENT-READY", Level: domain.LevelError, Summary: "Deployment is not ready", Evidence: strings.Join(status.Deployment.Issues, "; "), Remediation: "Resolve each deploymentStatus issue before installation or deployment."})
	}

	if status.Git.Dirty {
		add(domain.Finding{ID: "GIT-WORKTREE", Level: domain.LevelWarning, Summary: "Deployment repository has uncommitted changes", Evidence: fmt.Sprintf("%d changed path(s)", status.Git.Changes), Remediation: "Review the Git diff and keep management-generated changes separate from unrelated work."})
	} else {
		add(domain.Finding{ID: "GIT-WORKTREE", Level: domain.LevelOK, Summary: "Deployment repository worktree is clean"})
	}

	i.addNetworkFindings(status, add)
	if status.PXEPreparation.Ready {
		add(domain.Finding{ID: "PXE-PREPARATION", Level: domain.LevelOK, Summary: "Network-boot files and client systems are up to date", Evidence: status.PXEPreparation.Detail})
	} else if status.PXEPreparation.Present {
		add(domain.Finding{ID: "PXE-PREPARATION", Level: domain.LevelWarning, Summary: "Network-boot preparation is out of date", Evidence: status.PXEPreparation.Detail, Remediation: "Review the reported mismatch and run `nixorium pxe prepare` again."})
	} else {
		add(domain.Finding{ID: "PXE-PREPARATION", Level: domain.LevelWarning, Summary: "Network-boot preparation has not been done yet", Remediation: "Prepare the installation files in Installation → Network boot (PXE) (`nixorium pxe prepare`) before starting network installation."})
	}
	for _, artifact := range status.Artifacts {
		level := domain.LevelOK
		remediation := ""
		summary := artifact.Name + " is present"
		if !artifact.Present {
			level = domain.LevelWarning
			summary = artifact.Name + " is not prepared"
			remediation = "Prepare netboot artifacts before starting PXE installation mode."
		}
		add(domain.Finding{ID: "ARTIFACT-" + identifier(artifact.Name), Level: level, Summary: summary, Evidence: artifact.Path, Remediation: remediation})
	}

	for _, service := range status.Services {
		if !service.Loaded {
			add(domain.Finding{ID: serviceFindingID(service.Name), Level: domain.LevelWarning, Summary: service.Name + " is not installed", Remediation: "Apply the saved configuration to this controller (Maintenance → Apply to controller, or `nixorium controller apply`)."})
		} else if service.Name == PXEListenerUnit || service.Name == PXENetworkUnit {
			continue
		} else if !service.Active {
			add(domain.Finding{ID: serviceFindingID(service.Name), Level: domain.LevelWarning, Summary: service.Name + " is inactive", Evidence: service.State, Remediation: "Open Maintenance → Controller services (`nixorium services`); restart the binary cache there, or read `journalctl -u " + service.Name + "` for the cause."})
		} else {
			add(domain.Finding{ID: serviceFindingID(service.Name), Level: domain.LevelOK, Summary: service.Name + " is active"})
		}
	}
	switch status.PXE.Mode {
	case "active":
		add(domain.Finding{ID: "PXE-LIFECYCLE", Level: domain.LevelOK, Summary: "PXE installation mode is active", Evidence: status.PXE.Detail})
	case "ready", "stopped":
		add(domain.Finding{ID: "PXE-LIFECYCLE", Level: domain.LevelOK, Summary: "PXE installation mode is " + status.PXE.Mode, Evidence: status.PXE.Detail})
	case "degraded", "recovery-required":
		add(domain.Finding{ID: "PXE-LIFECYCLE", Level: domain.LevelError, Summary: "Network installation needs recovery", Evidence: status.PXE.Detail, Remediation: "Recover the controller network in Installation → Network boot (PXE) (`nixorium pxe recover`) before starting network installation again."})
	default:
		add(domain.Finding{ID: "PXE-LIFECYCLE", Level: domain.LevelWarning, Summary: "Network installation state is unavailable", Evidence: status.PXE.Detail})
	}

	i.addCacheKeyFinding(ctx, status.Repository, add)
	i.addCacheHealthFinding(ctx, status, add)
	i.addPortFindings(status, add)

	if free, freeErr := i.source.FreeBytes(status.Repository); freeErr == nil {
		if free < minimumFreeBytes {
			add(domain.Finding{ID: "DISK-FREE", Level: domain.LevelWarning, Summary: "Available disk space may be too low for Nix builds", Evidence: formatGiB(free), Remediation: "Remove old system versions with Maintenance → Free disk space (`nixorium cleanup plan --on controller`) before building all clients."})
		} else {
			add(domain.Finding{ID: "DISK-FREE", Level: domain.LevelOK, Summary: "Disk has at least 10 GiB available", Evidence: formatGiB(free)})
		}
	} else {
		add(domain.Finding{ID: "DISK-FREE", Level: domain.LevelWarning, Summary: "Available disk space could not be determined", Evidence: freeErr.Error()})
	}

	for _, command := range []string{"nix", "git", "systemctl", "ssh", "nix-copy-closure"} {
		if i.source.CommandAvailable(command) {
			add(domain.Finding{ID: "COMMAND-" + strings.ToUpper(command), Level: domain.LevelOK, Summary: command + " is available"})
		} else {
			add(domain.Finding{ID: "COMMAND-" + strings.ToUpper(command), Level: domain.LevelError, Summary: command + " is unavailable", Remediation: "Rebuild the controller with the current Nixorium configuration."})
		}
	}

	hosts, _ := hostStatuses(status.Meta.Clients.Hosts, i.source.SSHStatus(ctx, status.Meta.Clients.Hosts, sshProbeTimeout), nil, nil, "")
	i.addSSHFinding(hosts, add)
	if options.Full {
		if buildErr := i.source.ControllerBuild(ctx, status.Repository, status.Meta.Controller.Name); buildErr != nil {
			add(domain.Finding{ID: "CONTROLLER-BUILD", Level: domain.LevelError, Summary: "Controller configuration failed to build", Evidence: buildErr.Error(), Remediation: "Review the Nix build error before applying or deploying configuration."})
		} else {
			add(domain.Finding{ID: "CONTROLLER-BUILD", Level: domain.LevelOK, Summary: "Controller configuration builds successfully"})
		}
	}

	return report
}

func (i *Inspector) addNetworkFindings(status domain.StatusReport, add func(domain.Finding)) {
	addresses, addressErr := i.source.InterfaceAddresses(status.Meta.Network.Interface)
	if addressErr != nil {
		add(domain.Finding{ID: "NETWORK-INTERFACE", Level: domain.LevelError, Summary: "Configured network interface is unavailable", Evidence: addressErr.Error(), Remediation: "Choose an existing controller interface before preparing PXE mode."})
	} else {
		add(domain.Finding{ID: "NETWORK-INTERFACE", Level: domain.LevelOK, Summary: "Configured network interface exists", Evidence: strings.Join(addresses, ", ")})
		if containsAddress(addresses, status.Meta.Controller.DHCPIP) {
			add(domain.Finding{ID: "NETWORK-DHCP-IP", Level: domain.LevelOK, Summary: "Configured controller DHCP address is assigned"})
		} else if status.PXEPreparation.Ready && status.PXEPreparation.DHCPAddress != "" && containsAddress(addresses, status.PXEPreparation.DHCPAddress) {
			add(domain.Finding{ID: "NETWORK-DHCP-IP", Level: domain.LevelOK, Summary: "Prepared runtime controller address is assigned", Evidence: fmt.Sprintf("prepared: %s; configured hint: %s", status.PXEPreparation.DHCPAddress, status.Meta.Controller.DHCPIP)})
		} else {
			add(domain.Finding{ID: "NETWORK-DHCP-IP", Level: domain.LevelWarning, Summary: "Configured controller DHCP address is not currently assigned", Evidence: "configured hint: " + status.Meta.Controller.DHCPIP, Remediation: "Usually harmless: the school network gave the controller a new address. Preparing the installation files again (Installation → Network boot (PXE), or `nixorium pxe prepare`) uses the current one when there is exactly one candidate."})
		}
	}

	owners, ownerErr := i.source.AddressOwners(status.Meta.Controller.StaticIP)
	if ownerErr != nil {
		add(domain.Finding{ID: "NETWORK-STATIC-IP", Level: domain.LevelWarning, Summary: "Local ownership of the controller static address could not be checked", Evidence: ownerErr.Error()})
	} else if len(owners) == 0 {
		add(domain.Finding{ID: "NETWORK-STATIC-IP", Level: domain.LevelWarning, Summary: "Controller static address is not currently assigned", Evidence: status.Meta.Controller.StaticIP, Remediation: "Restore normal controller networking unless PXE installation mode intentionally removed the address."})
	} else if len(owners) == 1 && owners[0] == status.Meta.Network.Interface {
		add(domain.Finding{ID: "NETWORK-STATIC-IP", Level: domain.LevelOK, Summary: "Controller static address belongs to the configured interface"})
	} else {
		add(domain.Finding{ID: "NETWORK-STATIC-IP", Level: domain.LevelError, Summary: "Controller static address is assigned on an unexpected local interface", Evidence: strings.Join(owners, ", "), Remediation: "Resolve the local address conflict before deployment or PXE mode."})
	}
}

func (i *Inspector) addCacheKeyFinding(ctx context.Context, repository string, add func(domain.Finding)) {
	key, err := i.source.CacheKeyState(ctx, repository)
	if err != nil {
		add(domain.Finding{ID: "CACHE-SIGNING-KEY", Level: domain.LevelError, Summary: "Software cache signing key could not be checked", Evidence: err.Error(), Remediation: "Inspect the key files without copying private material into Git or logs."})
		return
	}
	if !key.PrivatePresent {
		add(domain.Finding{ID: "CACHE-SIGNING-KEY", Level: domain.LevelWarning, Summary: "Software cache signing key is missing", Remediation: "Generate the signing key outside Git before starting Harmonia."})
		return
	}
	if key.PrivateMode&0077 != 0 {
		add(domain.Finding{ID: "CACHE-SIGNING-KEY", Level: domain.LevelError, Summary: "Software cache signing key is readable by too many users", Evidence: fmt.Sprintf("mode %04o", key.PrivateMode), Remediation: "Restrict the signing key to its owner."})
		return
	}
	if !key.PublicPresent {
		add(domain.Finding{ID: "CACHE-SIGNING-KEY", Level: domain.LevelError, Summary: "Software cache public key is missing", Remediation: "Derive and add only the public key to the private deployment."})
		return
	}
	if !key.Matches {
		add(domain.Finding{ID: "CACHE-SIGNING-KEY", Level: domain.LevelError, Summary: "Software cache public key does not match the signing key", Remediation: "Derive the public key again; do not overwrite the private key."})
		return
	}
	add(domain.Finding{ID: "CACHE-SIGNING-KEY", Level: domain.LevelOK, Summary: "Software cache signing key is present and protected", Evidence: fmt.Sprintf("private mode %04o", key.PrivateMode)})
}

func (i *Inspector) addCacheHealthFinding(ctx context.Context, status domain.StatusReport, add func(domain.Finding)) {
	addresses := []string{}
	if status.PXEPreparation.Ready && status.PXEPreparation.DHCPAddress != "" {
		addresses = append(addresses, status.PXEPreparation.DHCPAddress)
	}
	if status.Meta.Controller.StaticIP != status.PXEPreparation.DHCPAddress || !status.PXEPreparation.Ready {
		addresses = append(addresses, status.Meta.Controller.StaticIP)
	}
	if status.Meta.Controller.DHCPIP != status.Meta.Controller.StaticIP && status.Meta.Controller.DHCPIP != "MASTER_DHCP_IP" {
		alreadyIncluded := false
		for _, address := range addresses {
			alreadyIncluded = alreadyIncluded || address == status.Meta.Controller.DHCPIP
		}
		if !alreadyIncluded {
			addresses = append(addresses, status.Meta.Controller.DHCPIP)
		}
	}
	errorsByAddress := []string{}
	for _, address := range addresses {
		if err := i.source.CacheHealth(ctx, address, status.Meta.Network.CachePort); err == nil {
			add(domain.Finding{ID: "CACHE-HEALTH", Level: domain.LevelOK, Summary: "Software cache responds correctly", Evidence: fmt.Sprintf("%s:%d", address, status.Meta.Network.CachePort)})
			return
		} else {
			errorsByAddress = append(errorsByAddress, address+": "+err.Error())
		}
	}
	add(domain.Finding{ID: "CACHE-HEALTH", Level: domain.LevelWarning, Summary: "Software cache is not reachable", Evidence: strings.Join(errorsByAddress, "; "), Remediation: "Start Harmonia and verify its configured address, port, and signing key."})
}

func (i *Inspector) addPortFindings(status domain.StatusReport, add func(domain.Finding)) {
	uses, err := i.source.ListeningPorts()
	if err != nil {
		add(domain.Finding{ID: "PXE-PORTS", Level: domain.LevelWarning, Summary: "PXE port conflicts could not be checked", Evidence: err.Error()})
		return
	}
	pxeActive := serviceActive(status.Services, "nixorium-pxe.service")
	required := []domain.PortUse{
		{Protocol: "udp", Port: 67},
		{Protocol: "udp", Port: 69},
		{Protocol: "udp", Port: 4011},
		{Protocol: "tcp", Port: status.Meta.Network.PXEHTTPPort},
	}
	occupied := []string{}
	for _, expected := range required {
		if hasPortUse(uses, expected) {
			occupied = append(occupied, fmt.Sprintf("%s/%d", expected.Protocol, expected.Port))
		}
	}
	if !pxeActive && len(occupied) > 0 {
		add(domain.Finding{ID: "PXE-PORTS", Level: domain.LevelError, Summary: "PXE ports are occupied while installation mode is inactive", Evidence: strings.Join(occupied, ", "), Remediation: "Identify and stop conflicting listeners before starting PXE installation mode."})
		return
	}
	if pxeActive && len(occupied) < len(required) {
		add(domain.Finding{ID: "PXE-PORTS", Level: domain.LevelError, Summary: "PXE installation mode is active but not all expected ports are listening", Evidence: strings.Join(occupied, ", "), Remediation: "Inspect nixorium-pxe.service logs."})
		return
	}
	add(domain.Finding{ID: "PXE-PORTS", Level: domain.LevelOK, Summary: "No conflicting PXE listeners were detected", Evidence: strings.Join(occupied, ", ")})
}

func (i *Inspector) addSSHFinding(hosts []domain.HostStatus, add func(domain.Finding)) {
	available := 0
	unavailable := []string{}
	for _, host := range hosts {
		if host.SSH == domain.SSHAvailable {
			available++
		} else {
			unavailable = append(unavailable, host.Name)
		}
	}
	if len(unavailable) == 0 {
		add(domain.Finding{ID: "CLIENT-SSH", Level: domain.LevelOK, Summary: "Every configured client accepts TCP connections on SSH", Evidence: fmt.Sprintf("%d/%d available", available, len(hosts))})
		return
	}
	sort.Strings(unavailable)
	add(domain.Finding{ID: "CLIENT-SSH", Level: domain.LevelWarning, Summary: "SSH is unavailable or unknown on some configured clients", Evidence: fmt.Sprintf("%d/%d available; unavailable or unknown: %s", available, len(hosts), strings.Join(unavailable, ", ")), Remediation: "Power on expected clients and check their static network path before deployment."})
}

func hostStatuses(hosts []domain.HostMeta, probes map[string]domain.SSHProbe, current map[string]domain.HostSystemProbe, lastSuccessful map[string]domain.LastSuccessfulDeployment, revision string) ([]domain.HostStatus, domain.HostDeploymentSummary) {
	statuses := make([]domain.HostStatus, 0, len(hosts))
	summary := domain.HostDeploymentSummary{}
	for _, host := range hosts {
		probe, found := probes[host.Name]
		if !found {
			probe = domain.SSHProbe{
				Reachability: domain.ReachabilityUnknown,
				SSH:          domain.SSHUnknown,
				Detail:       "no probe result",
			}
		}
		status := domain.HostStatus{
			Name:            host.Name,
			IP:              host.IP,
			PreviousIP:      host.PreviousIP,
			Role:            "client",
			Reachability:    probe.Reachability,
			SSH:             probe.SSH,
			Network:         probe.Network,
			Detail:          probe.Detail,
			Deployment:      domain.DeploymentUnknown,
			DesiredRevision: revision,
		}
		observed, observedFound := current[host.Name]
		if observed.Network != "" && observed.Network != domain.HostNetworkUnknown {
			status.Network = observed.Network
		}
		status.HostKeyCondition = observed.HostKeyCondition
		status.CurrentSystem = observed.SystemPath
		status.CurrentRevision = observed.Revision
		if last, found := lastSuccessful[host.Name]; found {
			lastCopy := last
			status.LastSuccessfulDeploy = &lastCopy
		}
		switch {
		case revision == "":
			status.DeploymentDetail = "desired revision is unavailable"
			summary.Unknown++
		case !observedFound || observed.Revision == "":
			status.DeploymentDetail = observed.Detail
			if status.DeploymentDetail == "" {
				status.DeploymentDetail = "current deployment revision is unavailable"
			}
			summary.Unknown++
		case observed.Revision == revision:
			status.Deployment = domain.DeploymentCurrent
			summary.Current++
		default:
			status.Deployment = domain.DeploymentOutdated
			status.DeploymentDetail = "active deployment revision differs from the desired revision"
			summary.Outdated++
		}
		statuses = append(statuses, status)
	}
	return statuses, summary
}

func containsAddress(addresses []string, expected string) bool {
	for _, address := range addresses {
		if address == expected {
			return true
		}
	}
	return false
}

func serviceActive(services []domain.ServiceState, name string) bool {
	for _, service := range services {
		if service.Name == name {
			return service.Active
		}
	}
	return false
}

func hasPortUse(uses []domain.PortUse, expected domain.PortUse) bool {
	for _, use := range uses {
		if use == expected {
			return true
		}
	}
	return false
}

func identifier(value string) string {
	return strings.ToUpper(strings.ReplaceAll(value, " ", "-"))
}

func serviceFindingID(name string) string {
	name = strings.TrimSuffix(name, ".service")
	name = strings.TrimPrefix(name, "nixorium-")
	return "SERVICE-" + strings.ToUpper(name)
}

func formatGiB(bytes uint64) string {
	return fmt.Sprintf("%.1f GiB available", float64(bytes)/(1024*1024*1024))
}
