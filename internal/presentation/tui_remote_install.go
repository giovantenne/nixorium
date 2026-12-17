package presentation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/giovantenne/nixorium/internal/domain"
)

func (model dashboardModel) installationAreaView() string {
	if model.navigation.menuRows == 0 {
		return model.fitMenu(len(installationAreaTasks), func(fitted dashboardModel) string { return fitted.installationAreaView() })
	}
	lines := []string{
		tuiTitle("Install client computers", model.isDark),
		"Choose how to start the client PC. Both methods erase its chosen disk.",
		"",
	}
	lines = append(lines, model.taskMenu(installationAreaTasks, model.navigation.installationAreaCursor))
	if model.busy != "" {
		lines = append(lines, "", model.busyView())
	}
	notices := []tuiNotice{}
	actions := []tuiAction{{key: "↑/↓", label: "Select"}, {key: "Enter", label: "Continue"}, {key: "Esc", label: "Overview"}, {key: "F1", label: "Help"}}
	if model.installation.remote.operationID != "" {
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "A USB installation operation is still known", detail: "Operation " + model.installation.remote.operationID + " can be refreshed without repeating apply."})
		actions = append([]tuiAction{{key: "r", label: "Reattach USB operation"}}, actions...)
	}
	return model.renderShell(tuiShell{
		path: []string{"Installation"}, body: strings.Join(lines, "\n"),
		notices: notices, actions: actions,
	})
}

// The administrator TUI does not evaluate the configuration at startup, and
// settings may have changed during the guided flow: load the evaluated
// inventory each time before offering computers to install.
func (model dashboardModel) openRemoteInstallHostSelection() (tea.Model, tea.Cmd) {
	if model.actions.LoadInventory != nil {
		return model.loadInventoryThen(func(ready dashboardModel) (tea.Model, tea.Cmd) {
			return ready.showRemoteInstallHostSelection()
		})
	}
	return model.showRemoteInstallHostSelection()
}

func (model dashboardModel) showRemoteInstallHostSelection() (tea.Model, tea.Cmd) {
	model.busy = ""
	model.message = ""
	model.screen = dashboardUSBInstall
	model.installation.remote = remoteInstallationModel{stage: remoteInstallSelectHost}
	return model, nil
}

func (model dashboardModel) remoteInstallHosts() []domain.HostMeta {
	return model.report.Meta.Clients.Hosts
}

func (model dashboardModel) selectedRemoteInstallDisk() (domain.RemoteDisk, bool) {
	if model.installation.remote.response.Session == nil || model.installation.remote.response.Session.Preparation == nil {
		return domain.RemoteDisk{}, false
	}
	disks := model.installation.remote.response.Session.Preparation.Facts.Disks
	index := model.installation.remote.diskCursor
	if index < 0 || index >= len(disks) {
		return domain.RemoteDisk{}, false
	}
	return disks[index], true
}

func (model dashboardModel) remoteInstallView() string {
	remote := model.installation.remote
	// The breadcrumb names the task; the step heading is the page title.
	title := "Install one computer from USB"
	if remote.reopened && remote.stage >= remoteInstallResult {
		title = "Resume or close the USB installation"
	}
	lines := []string{tuiTitle(title, model.isDark)}
	if step, name := remoteInstallStep(remote.stage); step > 0 && model.busy == "" {
		lines = []string{tuiStepHeading(step, 6, name, model.isDark)}
	}
	notices := []tuiNotice{}
	actions := []tuiAction{{key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	fixedBody := ""
	jump, detailsKey, details := false, false, false
	if model.busy != "" {
		lines = append(lines, "", model.busyView())
		lines = append(lines, model.remoteInstallProgressLines()...)
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "You can close this view; the controller keeps working", detail: "No disk is changed until you type the erase confirmation."})
		actions = []tuiAction{{key: "q", label: "Detach"}, {key: "F1", label: "Help"}}
		return model.renderShell(tuiShell{path: []string{"Installation", "USB over SSH"}, body: strings.Join(lines, "\n"), notices: notices, actions: actions})
	}

	switch remote.stage {
	case remoteInstallSelectHost:
		lines = append(lines, "",
			"Which lab computer will this PC become? It keeps that name and address", "after installation.", "")
		hosts := model.remoteInstallHosts()
		if len(hosts) == 0 {
			lines = append(lines, tuiStatus("No client computers are configured yet", tuiStatusFailure, model.isDark), "Set the number of computers in Maintenance → Change settings → Computers.")
		} else {
			// Each identity takes two rows; keep the focused one visible.
			start, end := listWindow(len(hosts), remote.hostCursor, max(2, (model.height-ctaRows(model.height)-16)/2))
			for index := start; index < end; index++ {
				host := hosts[index]
				detail := fmt.Sprintf("address %s · network card %s", host.IP, host.Interface)
				lines = append(lines, tuiSelection(host.Name, index == remote.hostCursor, model.isDark), tuiMuted("    "+detail, model.isDark))
			}
			if start > 0 || end < len(hosts) {
				lines = append(lines, tuiMuted(fmt.Sprintf("%d–%d of %d computers", start+1, end, len(hosts)), model.isDark))
			}
		}
		actions = []tuiAction{{key: "↑/↓", label: "Select computer"}, {key: "Enter", label: "Prepare"}, {key: "Esc", label: "Installation"}, {key: "F1", label: "Help"}}
	case remoteInstallConsole:
		// Compact so the three commands and the address field fit together on
		// small screens: each command is one row with what it is for.
		lines = append(lines, "",
			tuiSection("On the PC to install ("+remote.host+")", model.isDark),
			"Boot NixOS 26.11 or 26.05 (Minimal or Graphical) from USB (UEFI), connect the laboratory cable, run:",
		)
		lines = append(lines, tuiFields(model.isDark,
			[2]string{"1", tuiFieldValue("passwd", model.isDark) + tuiMuted("   set a temporary password", model.isDark)},
			[2]string{"2", tuiFieldValue("systemctl is-active sshd", model.isDark) + tuiMuted("   if not active: sudo systemctl start sshd", model.isDark)},
			[2]string{"3", tuiFieldValue("ip -4 -br address show scope global", model.isDark) + tuiMuted("   shows its IP address", model.isDark)},
		)...)
		fixedBody = strings.Join([]string{
			tuiSection("On this controller: IP address of the PC", model.isDark) + tuiMuted(" (command 3, no /xx)", model.isDark),
			tuiInputField("", remote.address+"█", true, model.isDark) + map[bool]string{true: tuiMuted("e.g. 192.168.1.20", model.isDark), false: ""}[remote.address == ""],
			tuiMuted("Enter checks the PC's identity; no password is sent yet.", model.isDark),
		}, "\n")
		if remote.passwordAgain {
			notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "Network card saved. Type passwd again on the PC", detail: "The previous temporary password was locked; set a new one, then continue."})
		}
		if remote.recovery {
			notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "Reconnect to the same USB-booted PC", detail: "Use its original address. Its identity will be checked against the interrupted installation before any password is sent."})
		}
		actions = []tuiAction{{key: "Enter", label: "Check PC identity"}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallFingerprint:
		lines = append(lines, "",
			tuiSection("On the PC to install ("+remote.host+")", model.isDark),
			"Run this command to display its identity (the SSH fingerprint):",
			tuiFieldValue("ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub", model.isDark), "",
			tuiSection("Back on this controller", model.isDark),
			"Compare the SHA256 fingerprint with the one below.",
			"Every character must match.", "",
			remoteInstallField("Computer", remote.host, false, false),
			remoteInstallField("IP address of the PC", remote.address, false, false),
			remoteInstallField("Fingerprint", remote.fingerprint, false, false),
		)
		if remote.recovery && remote.response.Session != nil && remote.response.Session.Bootstrap != nil {
			lines = append(lines, remoteInstallField("Reserved fingerprint", remote.response.Session.Bootstrap.HostFingerprint, false, false))
		}
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "Type MATCH only if the two fingerprints are identical", detail: "This checks that you are connecting to the intended PC. No password has been sent."})
		actions = []tuiAction{{key: "Enter", label: "Confirm match"}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallPassword:
		lines = append(lines, "",
			tuiSection("On this controller", model.isDark),
			"Enter the password you set with passwd on the PC to install.",
			"Use that temporary password, not your controller login password.", "",
			tuiFieldDetail("PC to connect to", remote.host+" at "+remote.address, model.isDark),
			tuiStatus("PC identity confirmed", tuiStatusSuccess, model.isDark),
		)
		next := "Enter connects to this PC. You will choose its disk next."
		if remote.recovery {
			next = "Enter reconnects to check the interrupted installation."
		}
		fixedBody = model.remoteInstallInput("Temporary password", remote.password, "Type here (hidden)", true) + "\n" + tuiMuted(next, model.isDark)
		notices = append(notices, tuiNotice{kind: tuiStatusNeutral, title: "The password is used only for this connection", detail: "It is replaced by a temporary connection key and then forgotten."})
		actions = []tuiAction{{key: "Enter", label: "Connect to PC"}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallSelectDisk:
		lines = append(lines, "",
			fmt.Sprintf("Connected to the PC that becomes %s (%s). Choose the disk to install on.", remote.host, remote.address),
			"Disks that cannot be used, such as the USB stick, are listed but not selectable.", "")
		preparation := remote.response.Session.Preparation
		for index, disk := range preparation.Facts.Disks {
			detail := fmt.Sprintf("%s · %s · serial %s", humanBytes(disk.SizeBytes), unescapeUdev(disk.Model), disk.Serial)
			if !disk.Eligible {
				detail = "not selectable: " + remoteDiskExclusions(disk.ExclusionReasons) + " · " + detail
			}
			lines = append(lines, tuiSelection(disk.Path, index == remote.diskCursor, model.isDark), tuiMuted("    "+detail, model.isDark))
		}
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "The chosen disk will be completely erased", detail: "You review it on the next step; it is checked again just before erasing."})
		actions = []tuiAction{{key: "↑/↓", label: "Select disk"}, {key: "Enter", label: "Review disk"}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallInterfaceMismatch:
		configured := ""
		if remote.response.Session != nil && remote.response.Session.Preparation != nil {
			configured = remote.response.Session.Preparation.Host.Interface
		}
		if domain.WirelessInterfaceName(remote.liveInterface) {
			// The laboratory network is wired: a Wi-Fi card is never saved.
			lines = append(lines, "",
				fmt.Sprintf("%s is set to use the network card %s, but this PC is connected", remote.host, configured),
				fmt.Sprintf("through the Wi-Fi card %s. The laboratory needs the cable.", remote.liveInterface),
				"",
				remoteInstallField("Computer", remote.host, false, false),
				remoteInstallField("Configured card", configured, false, false),
				remoteInstallField("This PC's card", remote.liveInterface+" (Wi-Fi)", false, false),
				"",
				fmt.Sprintf("Connect %s to the laboratory network with a cable, restart the PC from", configured),
				"the USB stick and start again. No disk has been touched.",
			)
			actions = []tuiAction{{key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
			break
		}
		lines = append(lines, "",
			fmt.Sprintf("%s is set to use the network card %s, but this PC is connected", remote.host, configured),
			fmt.Sprintf("through %s. With the wrong name it would start without its lab address.", remote.liveInterface),
			"",
			remoteInstallField("Computer", remote.host, false, false),
			remoteInstallField("Configured card", configured, false, false),
			remoteInstallField("This PC's card", remote.liveInterface, false, false),
			"",
			fmt.Sprintf("Enter saves %s for %s only, prepares its system again and comes back", remote.liveInterface, remote.host),
			"to step 2. No disk has been touched.",
		)
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: "After saving, type passwd again on the PC", detail: "The connection locked the previous temporary password; the IP address is kept."})
		actions = []tuiAction{{key: "Enter", label: "Use " + remote.liveInterface + " for " + remote.host}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallRotateHostKey:
		lines = append(lines,
			"A different host key is already known for the target static address.",
			"Only the reviewed entry is replaced, and only after post-boot verification succeeds.", "")
		notices = append(notices, tuiNotice{kind: tuiStatusFailure, title: "Host-key rotation requires separate consent", detail: "Type ROTATE HOST KEY to bind this decision to the installation review."})
		actions = []tuiAction{{key: "Enter", label: "Confirm rotation"}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallReview:
		plan := remote.plan
		rotation := "no"
		if plan.HostKeyRotation {
			rotation = "yes"
		}
		lines = append(lines, "")
		lines = append(lines, tuiFields(model.isDark,
			[2]string{"Disk to erase", tuiStatus(fmt.Sprintf("%s · %s", plan.Disk.Path, humanBytes(plan.Disk.SizeBytes)), tuiStatusFailure, model.isDark)},
			[2]string{"Disk serial / WWN", joinNonEmpty(" / ", plan.Disk.Serial, plan.Disk.WWN)},
			[2]string{"Computer", plan.Host.Name},
			[2]string{"Address afterwards", remoteInstallAddressAfterwards(plan.Host)},
			[2]string{"PC on the USB stick", plan.Host.LiveIP},
		)...)
		// Exact identifiers stay available for audit, below the facts to check.
		lines = append(lines, "", tuiMuted("Technical details", model.isDark))
		for _, row := range tuiFields(model.isDark,
			[2]string{"Size", fmt.Sprintf("%d bytes", plan.Disk.SizeBytes)},
			[2]string{"PC fingerprint", remoteInstallPlanFingerprint(remote.response)},
			[2]string{"Revision", plan.Revision},
			[2]string{"System", plan.SystemPath},
			[2]string{"Signed cache", plan.CacheURL},
			[2]string{"Replace known key", rotation},
		) {
			lines = append(lines, tuiMuted(ansi.Strip(row), model.isDark))
		}
		notices = append(notices, tuiNotice{kind: tuiStatusFailure, title: "Everything on this disk will be permanently deleted", detail: "Only this disk is erased. Computer, disk and revision are checked again just before erasing."})
		actions = []tuiAction{{key: "Enter", label: "Erase and install"}, {key: "Esc", label: "Cancel safely"}, {key: "F1", label: "Help"}}
	case remoteInstallConfirmReboot, remoteInstallConfirmClose, remoteInstallConfirmCancel:
		label := "Restart the PC"
		title := "Restart the installed computer?"
		detail := "Keep the USB stick in: the PC restarts once from its new disk, then the controller checks that it came back as installed. Remove the stick after the restart (if the PC starts from the USB stick again, remove it and restart the PC)."
		switch {
		case remote.stage == remoteInstallConfirmCancel:
			label = "Cancel safely"
			title = "Cancel the installation safely?"
			detail = "The controller removes the temporary access from the computer and frees its reservation. The disk was not touched, so Enter is enough."
		case remote.stage == remoteInstallConfirmClose && remoteInstallCloseNeedsWord(remote.response):
			label = "Close this record"
			title = "Close this record without restarting?"
			detail = "CLOSE stops following this installation: the system stays on the disk, but Nixorium does not check that the computer starts correctly."
		case remote.stage == remoteInstallConfirmClose:
			label = "Close this record"
			title = "Close this record?"
			detail = "Nixorium forgets this installation and frees the computer. The disk was not touched; the temporary access on the computer started from the USB stick is not confirmed removed, so restart that computer before using it."
		}
		lines = append(lines, "", tuiSection(title, model.isDark), detail)
		actions = []tuiAction{{key: "Enter", label: label}, {key: "Esc", label: "Back"}, {key: "F1", label: "Help"}}
	case remoteInstallResult:
		lines = append(lines, model.remoteInstallResultLines()...)
		kind := tuiStatusNeutral
		if remoteInstallResponseFailed(remote.response) {
			kind = tuiStatusFailure
		} else if remote.response.State == "verified" || remote.response.State == "cancelled" {
			kind = tuiStatusSuccess
		} else if remote.response.State == "ready-to-reboot" || remote.response.State == "reboot-requested" {
			kind = tuiStatusAttention
		}
		// The headline is the outcome in plain words; the worker's own text
		// stays in the details (d).
		outcome, _ := model.remoteInstallOutcome()
		if remote.response.State == "ready-to-reboot" {
			outcome = "Installation completed. Restart the PC; remove the USB stick after it has restarted."
		}
		notices = append(notices, tuiNotice{kind: kind, title: outcome, plain: true})
		if step, found := remoteInstallSituation(remote.response); found {
			notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: sanitizeRemoteInstallText(remote.response.Message), code: step.Code,
				prefix: "The USB installation cannot continue"})
			jump, detailsKey, details = model.situationScreenAvailable(step), true, remote.details
		}
		actions = model.remoteInstallResultActions()
	}

	closeWord := remote.stage == remoteInstallConfirmClose && remoteInstallCloseNeedsWord(remote.response)
	if remote.stage == remoteInstallFingerprint || remote.stage == remoteInstallRotateHostKey || remote.stage == remoteInstallReview || closeWord {
		expected := remoteInstallCloseWord
		switch remote.stage {
		case remoteInstallFingerprint:
			expected = "MATCH"
		case remoteInstallRotateHostKey:
			expected = "ROTATE HOST KEY"
		case remoteInstallReview:
			expected = "ERASE"
		}
		fixedBody = tuiSection("Type exactly", model.isDark) + "\n  " + expected + "\n> " + remote.confirmation + "_"
	}
	if model.message != "" {
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: sanitizeRemoteInstallText(model.message)})
	}
	if remote.bootstrapError != "" {
		// One line of technical detail keeps the instructions on screen.
		detail := ansi.Truncate(remote.bootstrapError, max(30, model.width-12), "…")
		notices = append(notices, tuiNotice{kind: tuiStatusFailure, title: "Could not connect to the PC: check its IP address and command 2", detail: detail})
	}
	return model.renderShell(tuiShell{path: []string{"Installation", "USB over SSH"}, body: strings.Join(lines, "\n"), fixedBody: fixedBody, notices: notices, actions: actions,
		jump: jump, detailsKey: detailsKey, details: details})
}

func (model dashboardModel) remoteInstallInput(label, value, hint string, secret bool) string {
	display := value
	if secret {
		display = strings.Repeat("•", min(24, utf8.RuneCountInString(value)))
	}
	input := tuiInputField("", display+"█", true, model.isDark)
	if value == "" {
		input += tuiMuted(hint, model.isDark)
	}
	return tuiSection(label, model.isDark) + "\n" + input
}

func remoteInstallField(label, value string, focused, secret bool) string {
	display := value
	if secret {
		display = strings.Repeat("•", min(24, utf8.RuneCountInString(value)))
	}
	prefix := "  "
	if focused {
		prefix = "> "
	}
	return fmt.Sprintf("%s%-22s %s", prefix, label, display)
}

func remoteInstallPlanFingerprint(response domain.RemoteInstallResponse) string {
	if response.Session != nil && response.Session.Preparation != nil {
		return response.Session.Preparation.HostFingerprint
	}
	return "unavailable"
}

func (model dashboardModel) remoteInstallProgressLines() []string {
	remote := model.installation.remote
	lines := []string{""}
	for _, item := range []struct {
		stage remoteInstallationStage
		label string
	}{{remoteInstallPreparing, "Prepare the system for this computer"}, {remoteInstallFingerprint, "Read the PC's fingerprint"}, {remoteInstallBootstrap, "Connect and replace the temporary password"}, {remoteInstallSelectDisk, "Send the installer and list the disks"}, {remoteInstallApplying, "Start the installation"}} {
		switch {
		case remote.stage > item.stage:
			lines = append(lines, tuiStatus(item.label, tuiStatusSuccess, model.isDark))
		case remote.stage == item.stage:
			lines = append(lines, tuiStatus(item.label+" · in progress", tuiStatusNeutral, model.isDark))
		default:
			// Future steps are waiting, not warnings.
			lines = append(lines, tuiMuted("  "+item.label+" · waiting", model.isDark))
		}
	}
	return lines
}

func (model dashboardModel) remoteInstallResultLines() []string {
	_, next := model.remoteInstallOutcome()
	lines := append([]string{""}, model.remoteInstallFindingLines(next)...)
	if !model.installation.remote.details {
		return append(lines, "", tuiMuted("Technical details are hidden; press d to show them.", model.isDark))
	}
	return append(append(lines, "", tuiSection("Technical details", model.isDark)), model.remoteInstallDetailLines()...)
}

func (model dashboardModel) remoteInstallDetailLines() []string {
	response := model.installation.remote.response
	lines := []string{
		fmt.Sprintf("State:               %s", response.State),
		fmt.Sprintf("Operation ID:        %s", response.OperationID),
	}
	if message := sanitizeRemoteInstallText(response.Message); message != "" {
		lines = append(lines, "Message:             "+message)
	}
	if response.Execution != nil {
		lines = append(lines,
			fmt.Sprintf("Phase:               %s", response.Execution.Phase),
			fmt.Sprintf("Disk may be changed: %t", response.Execution.DiskMayBeModified),
			fmt.Sprintf("Installed:           %t", response.Execution.Installed),
			fmt.Sprintf("Reboot requested:    %t", response.Execution.RebootRequested),
			fmt.Sprintf("Boot verified:       %t", response.Execution.BootVerified),
			fmt.Sprintf("Dispatch uncertain:  %t", response.Execution.DispatchUncertain),
			fmt.Sprintf("Cleanup unconfirmed: %t", response.Execution.CleanupUnconfirmed),
		)
		if response.Execution.LogID != "" {
			lines = append(lines, "Operation log:       "+response.Execution.LogID)
		}
	}
	if response.Session != nil && response.Session.Receipt != nil {
		lines = append(lines,
			fmt.Sprintf("Remote phase:        %s", response.Session.Receipt.Phase),
			fmt.Sprintf("Disk may be changed: %t", response.Session.Receipt.DiskMayBeModified),
			fmt.Sprintf("Installed:           %t", response.Session.Receipt.Installed),
		)
	}
	if response.Session != nil && response.Session.LogID != "" && (response.Execution == nil || response.Execution.LogID == "") {
		lines = append(lines, "Operation log:       "+response.Session.LogID)
	}
	if response.Session != nil && response.Session.DispatchUncertain {
		lines = append(lines, "The installation command may have started. Do not start it again; check the existing operation.")
	}
	if response.State == "ready-to-reboot" {
		lines = append(lines, "", "Remove the USB stick after the restart, not before: the system on it is still running.")
	}
	if response.State == "reconciliation-required" {
		lines = append(lines, "", "Do not start another installation. Refresh this operation until its result can be confirmed.")
	}
	return lines
}

func (model dashboardModel) remoteInstallResultActions() []tuiAction {
	response := model.installation.remote.response
	details := "Details"
	if model.installation.remote.details {
		details = "Hide details"
	}
	actions := []tuiAction{}
	if step, found := remoteInstallSituation(response); found && model.situationScreenAvailable(step) {
		actions = append(actions, tuiAction{key: "Enter", label: step.Action})
	}
	actions = append(actions, tuiAction{key: "r", label: "Refresh status"}, tuiAction{key: "d", label: details})
	for _, choice := range remoteInstallChoices(response) {
		actions = append(actions, tuiAction{key: choice.key, label: choice.label})
	}
	back := "Detach"
	if model.installation.remote.returnToDeployment {
		back = "Deployment"
	}
	actions = append(actions, tuiAction{key: "Esc", label: back}, tuiAction{key: "F1", label: "Help"})
	return actions
}

func remoteInstallSafelyCancellable(response domain.RemoteInstallResponse) bool {
	switch response.State {
	case "artifacts-ready", "bootstrapped", "bootstrapped-artifacts", "prepared", "review-ready":
		return true
	}
	if response.State != "failed" || response.Session == nil || response.Session.DispatchUncertain || response.Session.Receipt == nil {
		return false
	}
	receipt := response.Session.Receipt
	return receipt.OperationID == response.OperationID && receipt.State == "failed" &&
		!receipt.MutationStarted && !receipt.DiskMayBeModified && !receipt.Installed
}

func remoteInstallCanConnect(response domain.RemoteInstallResponse) bool {
	session := response.Session
	return response.State == "artifacts-ready" && session != nil &&
		session.OperationID == response.OperationID && session.State == "artifacts-ready" &&
		session.Artifacts != nil && session.Bootstrap == nil &&
		!session.TokenConsumed && !session.DispatchUncertain
}

func remoteInstallResponseFailed(response domain.RemoteInstallResponse) bool {
	return strings.Contains(response.State, "failed") || response.State == "blocked" || response.State == "unavailable" || response.State == "reconciliation-required"
}

func sanitizeRemoteInstallText(value string) string {
	var result strings.Builder
	for _, character := range value {
		if result.Len() >= 4096 {
			break
		}
		if character == '\n' || character == '\t' || (unicode.IsPrint(character) && !unicode.In(character, unicode.Cf)) {
			result.WriteRune(character)
		}
	}
	return strings.TrimSpace(result.String())
}

func (model dashboardModel) updateRemoteInstallKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	remote := &model.installation.remote
	switch remote.stage {
	case remoteInstallSelectHost:
		hosts := model.remoteInstallHosts()
		switch key.String() {
		case "esc", "left":
			model.screen = dashboardInstallationArea
		case "up", "k":
			remote.hostCursor = max(0, remote.hostCursor-1)
		case "down", "j":
			remote.hostCursor = min(max(0, len(hosts)-1), remote.hostCursor+1)
		case "enter":
			if len(hosts) == 0 || model.actions.PrepareRemoteInstall == nil {
				model.message = "Remote installation preparation is not available."
				return model, nil
			}
			remote.host = hosts[remote.hostCursor].Name
			remote.stage = remoteInstallPreparing
			model.busy = "Preparing the system for this computer (can take a few minutes)"
			host := remote.host
			return model, func() tea.Msg {
				response, err := model.actions.PrepareRemoteInstall(host)
				return dashboardRemoteInstallMsg{action: "prepare", response: response, err: err}
			}
		}
	case remoteInstallConsole:
		switch key.String() {
		case "esc":
			remote.password = ""
			if remote.recovery {
				remote.recovery = false
				remote.stage = remoteInstallResult
				return model, nil
			}
			return model.cancelRemoteInstall()
		case "backspace":
			model.remoteInstallRemoveInputRune()
		case "enter":
			if remote.address == "" || model.actions.ObserveRemoteInstall == nil {
				model.message = "Type the IP address shown by command 3 on the PC to install."
				return model, nil
			}
			remote.fingerprint = ""
			remote.confirmation = ""
			remote.stage = remoteInstallFingerprint
			model.busy = "Reading the PC's fingerprint (no password is sent)"
			address := remote.address
			return model.startRead(func(ctx context.Context) tea.Msg {
				fingerprint, err := model.actions.ObserveRemoteInstall(ctx, address)
				return dashboardRemoteFingerprintMsg{fingerprint: fingerprint, err: err}
			})
		default:
			model.remoteInstallAppendInput(key.Text)
		}
	case remoteInstallFingerprint:
		if key.String() == "esc" && remote.recovery {
			remote.recovery = false
			remote.confirmation = ""
			remote.stage = remoteInstallResult
			return model, nil
		}
		return model.updateRemoteInstallConfirmation(key, "MATCH", func(model dashboardModel) (tea.Model, tea.Cmd) {
			remote := &model.installation.remote
			if remote.recovery && remote.response.Session != nil && remote.response.Session.Bootstrap != nil && remote.fingerprint != remote.response.Session.Bootstrap.HostFingerprint {
				model.message = "The observed fingerprint differs from the reserved physical session; recovery remains blocked."
				return model, nil
			}
			remote.stage = remoteInstallPassword
			remote.formField = 2
			return model, nil
		})
	case remoteInstallPassword:
		switch key.String() {
		case "esc":
			remote.password = ""
			if remote.recovery {
				remote.recovery = false
				remote.stage = remoteInstallResult
				return model, nil
			}
			return model.cancelRemoteInstall()
		case "backspace":
			model.remoteInstallRemoveInputRune()
		case "enter":
			if remote.password == "" || remote.fingerprint == "" || model.actions.BootstrapRemoteInstall == nil {
				model.message = "The confirmed fingerprint and temporary password are required."
				return model, nil
			}
			secret := []byte(remote.password)
			remote.password = ""
			remote.stage = remoteInstallBootstrap
			model.busy = "Connecting to the PC and checking its USB system"
			host, address, fingerprint := remote.host, remote.address, remote.fingerprint
			return model, func() tea.Msg {
				response, err := model.actions.BootstrapRemoteInstall(host, address, fingerprint, secret)
				return dashboardRemoteInstallMsg{action: "bootstrap", response: response, err: err}
			}
		default:
			model.remoteInstallAppendInput(key.Text)
		}
	case remoteInstallInterfaceMismatch:
		switch key.String() {
		case "esc":
			return model.cancelRemoteInstall()
		case "enter":
			if domain.WirelessInterfaceName(remote.liveInterface) {
				return model, nil
			}
			return model.saveRemoteLiveInterface()
		}
		return model, nil
	case remoteInstallSelectDisk:
		disks := remote.response.Session.Preparation.Facts.Disks
		switch key.String() {
		case "esc":
			return model.cancelRemoteInstall()
		case "up", "k":
			remote.diskCursor = max(0, remote.diskCursor-1)
		case "down", "j":
			remote.diskCursor = min(max(0, len(disks)-1), remote.diskCursor+1)
		case "enter":
			disk, ok := model.selectedRemoteInstallDisk()
			if !ok || !disk.Eligible {
				model.message = "Select an eligible disk; excluded disks cannot be reviewed."
				return model, nil
			}
			if remote.response.Session.Preparation.KnownHostConflict {
				remote.stage = remoteInstallRotateHostKey
				remote.confirmation = ""
				return model, nil
			}
			return model.planRemoteInstall(disk.Path, false)
		}
	case remoteInstallRotateHostKey:
		return model.updateRemoteInstallConfirmation(key, "ROTATE HOST KEY", func(model dashboardModel) (tea.Model, tea.Cmd) {
			disk, ok := model.selectedRemoteInstallDisk()
			if !ok {
				model.message = "The reviewed disk is no longer available."
				return model, nil
			}
			return model.planRemoteInstall(disk.Path, true)
		})
	case remoteInstallReview:
		return model.updateRemoteInstallConfirmation(key, "ERASE", func(model dashboardModel) (tea.Model, tea.Cmd) {
			remote := &model.installation.remote
			remote.stage = remoteInstallApplying
			model.busy = "Checking everything again and starting the installation"
			// ERASE confirms the disk and computer visible in this review. Keep
			// the worker's original confirmation and content-bound token intact.
			request := domain.RemoteInstallRequest{Operation: domain.RemoteInstallApplyOperation, OperationID: remote.operationID, ReviewToken: remote.plan.ReviewToken, Confirmation: remote.plan.Confirmation}
			return model.remoteInstallCommand("apply", request)
		})
	case remoteInstallConfirmReboot:
		return model.updateRemoteInstallConfirmation(key, "", func(model dashboardModel) (tea.Model, tea.Cmd) {
			model.busy = "Asking the PC to restart"
			return model.remoteInstallCommand("reboot", domain.RemoteInstallRequest{Operation: domain.RemoteInstallRebootOperation, OperationID: model.installation.remote.operationID})
		})
	case remoteInstallConfirmClose:
		// CLOSE is typed only when the disk may have been written.
		word := ""
		if remoteInstallCloseNeedsWord(remote.response) {
			word = remoteInstallCloseWord
		}
		return model.updateRemoteInstallConfirmation(key, word, func(model dashboardModel) (tea.Model, tea.Cmd) {
			model.busy = "Closing the record of this installation"
			return model.remoteInstallCommand("close", domain.RemoteInstallRequest{Operation: domain.RemoteInstallCloseOperation, OperationID: model.installation.remote.operationID})
		})
	case remoteInstallConfirmCancel:
		return model.updateRemoteInstallConfirmation(key, "", func(model dashboardModel) (tea.Model, tea.Cmd) {
			if !remoteInstallSafelyCancellable(model.installation.remote.response) {
				model.installation.remote.stage = remoteInstallResult
				return model, nil
			}
			return model.cancelRemoteInstall()
		})
	case remoteInstallResult:
		switch key.String() {
		case "esc", "left":
			if remote.returnToDeployment && model.deployment.usbRecovery != nil {
				remote.returnToDeployment = false
				return model.checkDeploymentUSB(model.deployment.usbRecovery.requested, false)
			}
			model.screen = dashboardInstallationArea
			model.installation.flow = false
			model.message = "Remote installation remains available by its operation ID."
		case "r":
			model.busy = "Checking the installation"
			return model.remoteInstallCommand("status", domain.RemoteInstallRequest{Operation: domain.RemoteInstallStatusOperation, OperationID: remote.operationID})
		case "d":
			remote.details = !remote.details
			return model, nil
		case "v":
			model.busy = "Checking that the PC started as installed"
			return model.remoteInstallCommand("verify", domain.RemoteInstallRequest{Operation: domain.RemoteInstallVerifyOperation, OperationID: remote.operationID})
		case "n":
			if remote.response.State == "reconciliation-required" {
				model.busy = "Checking how far the interrupted installation reached"
				return model.remoteInstallCommand("reconcile", domain.RemoteInstallRequest{Operation: domain.RemoteInstallReconcileOperation, OperationID: remote.operationID})
			}
		case "a":
			if remoteInstallCanConnect(remote.response) {
				remote.host = remote.response.Session.Artifacts.HostName
				remote.address = ""
				remote.fingerprint = ""
				remote.password = ""
				remote.confirmation = ""
				remote.formField = 0
				remote.recovery = false
				remote.stage = remoteInstallConsole
				model.message = ""
				return model, nil
			}
			if remote.response.State == "reconciliation-required" && remote.response.Session != nil && remote.response.Session.Bootstrap != nil {
				remote.host = remote.response.Session.Bootstrap.Host
				remote.address = ""
				remote.fingerprint = ""
				remote.password = ""
				remote.formField = 0
				remote.recovery = true
				remote.stage = remoteInstallConsole
				model.message = "Read the original address again; the controller will observe the Ed25519 key for physical comparison."
			}
		case "b":
			if remote.response.State == "ready-to-reboot" {
				remote.stage = remoteInstallConfirmReboot
				remote.confirmation = ""
			}
		case "c":
			if remoteInstallOffers(remote.response, "c") {
				remote.stage = remoteInstallConfirmClose
				remote.confirmation = ""
			}
		case "x":
			if remoteInstallSafelyCancellable(remote.response) {
				remote.stage = remoteInstallConfirmCancel
				remote.confirmation = ""
			}
		case "enter":
			if step, found := remoteInstallSituation(remote.response); found && model.situationScreenAvailable(step) {
				if next, command, opened := model.recoveryFlow(domain.BlockingCondition{Kind: step.Screen, Next: step}); opened {
					return next, command
				}
			}
		}
	}
	return model, nil
}

func (model *dashboardModel) remoteInstallAppendInput(text string) {
	if text == "" {
		return
	}
	remote := &model.installation.remote
	target := &remote.address
	limit := 64
	if remote.formField == 1 {
		target, limit = &remote.fingerprint, 128
	} else if remote.formField == 2 {
		target, limit = &remote.password, 1024
	}
	for _, character := range text {
		if utf8.RuneCountInString(*target) >= limit {
			break
		}
		if unicode.IsPrint(character) && !unicode.In(character, unicode.Cf) && character != '\x00' {
			*target += string(character)
		}
	}
}

func (model *dashboardModel) remoteInstallRemoveInputRune() {
	remote := &model.installation.remote
	target := &remote.address
	if remote.formField == 1 {
		target = &remote.fingerprint
	} else if remote.formField == 2 {
		target = &remote.password
	}
	runes := []rune(*target)
	if len(runes) > 0 {
		*target = string(runes[:len(runes)-1])
	}
}

func (model dashboardModel) updateRemoteInstallConfirmation(key tea.KeyPressMsg, expected string, accepted func(dashboardModel) (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	remote := &model.installation.remote
	switch key.String() {
	case "esc":
		if remote.stage == remoteInstallConfirmReboot || remote.stage == remoteInstallConfirmClose || remote.stage == remoteInstallConfirmCancel {
			remote.stage = remoteInstallResult
			remote.confirmation = ""
			return model, nil
		}
		return model.cancelRemoteInstall()
	case "backspace":
		runes := []rune(remote.confirmation)
		if len(runes) > 0 {
			remote.confirmation = string(runes[:len(runes)-1])
		}
	case "space":
		if len(remote.confirmation) < 512 {
			remote.confirmation += " "
		}
	case "enter":
		// An empty expectation is a plain Enter confirmation (no typed word).
		if expected != "" && remote.confirmation != expected {
			remote.confirmation = ""
			model.message = "Confirmation did not match; no action was sent."
			return model, nil
		}
		remote.confirmation = ""
		model.message = ""
		return accepted(model)
	default:
		if expected != "" && key.Text != "" && len(remote.confirmation)+len(key.Text) <= 512 {
			remote.confirmation += key.Text
		}
	}
	return model, nil
}

func (model dashboardModel) planRemoteInstall(disk string, rotation bool) (tea.Model, tea.Cmd) {
	model.busy = "Preparing the review of the chosen disk"
	return model.remoteInstallCommand("plan", domain.RemoteInstallRequest{Operation: domain.RemoteInstallPlanOperation, OperationID: model.installation.remote.operationID, Disk: disk, HostKeyRotation: rotation})
}

func (model dashboardModel) cancelRemoteInstall() (tea.Model, tea.Cmd) {
	model.installation.remote.password = ""
	if model.installation.remote.operationID == "" || model.actions.RemoteInstallRequest == nil {
		model.screen = dashboardInstallationArea
		return model, nil
	}
	model.busy = "Cancelling and cleaning up"
	return model.remoteInstallCommand("cancel", domain.RemoteInstallRequest{Operation: domain.RemoteInstallCancelOperation, OperationID: model.installation.remote.operationID})
}

func (model dashboardModel) remoteInstallCommand(action string, request domain.RemoteInstallRequest) (tea.Model, tea.Cmd) {
	if model.actions.RemoteInstallRequest == nil {
		model.busy = ""
		model.message = "Remote installation control is not available in this session."
		return model, nil
	}
	return model, func() tea.Msg {
		response, err := model.actions.RemoteInstallRequest(request)
		return dashboardRemoteInstallMsg{action: action, response: response, err: err}
	}
}

func (model dashboardModel) handleRemoteFingerprintMessage(message dashboardRemoteFingerprintMsg) (tea.Model, tea.Cmd) {
	model.busy = ""
	remote := &model.installation.remote
	if message.err != nil {
		remote.stage = remoteInstallConsole
		remote.fingerprint = ""
		model.message = "The live Ed25519 host key could not be read: " + sanitizeRemoteInstallText(message.err.Error())
		return model, nil
	}
	if !domain.ValidRemoteFingerprint(message.fingerprint) {
		remote.stage = remoteInstallConsole
		remote.fingerprint = ""
		model.message = "The live client returned an invalid Ed25519 fingerprint."
		return model, nil
	}
	remote.fingerprint = message.fingerprint
	remote.confirmation = ""
	remote.stage = remoteInstallFingerprint
	model.message = ""
	return model, nil
}

func (model dashboardModel) handleRemoteInstallMessage(message dashboardRemoteInstallMsg) (tea.Model, tea.Cmd) {
	model.busy = ""
	remote := &model.installation.remote
	remote.password = ""
	if message.action == "open-usb" {
		if message.err != nil {
			model.message = "Existing USB installation state could not be checked: " + sanitizeRemoteInstallText(message.err.Error())
			return model, nil
		}
		if message.response.OperationID != "" && message.response.Session != nil {
			if remote.operationID != message.response.OperationID {
				remote.bootstrapError = ""
			}
			remote.operationID = message.response.OperationID
			remote.response = message.response
			remote.stage = remoteInstallResult
			remote.reopened = true
		} else {
			*remote = remoteInstallationModel{}
		}
		if remote.operationID != "" {
			model.screen = dashboardUSBInstall
			model.installation.method = domain.RemoteInstallUSBSSH
			model.installation.flow = false
			return model, nil
		}
		return model.beginComputerInstallation(domain.RemoteInstallUSBSSH)
	}
	if message.err != nil {
		if message.action == "bootstrap" {
			remote.bootstrapError = sanitizeRemoteInstallText(message.err.Error())
		}
		remote.stage = remoteInstallResult
		remote.response = domain.RemoteInstallResponse{OperationID: remote.operationID, State: "failed", Message: sanitizeRemoteInstallText(message.err.Error())}
		model.message = ""
		return model, nil
	}
	remote.response = message.response
	if message.response.OperationID != "" {
		if remote.operationID != message.response.OperationID {
			remote.bootstrapError = ""
		}
		remote.operationID = message.response.OperationID
	}
	if message.action == "bootstrap" {
		if message.response.BootstrapVerified() || message.response.State == "recovery-attached" {
			remote.bootstrapError = ""
		} else {
			remote.bootstrapError = sanitizeRemoteInstallText(message.response.Message)
			if remote.bootstrapError == "" {
				remote.bootstrapError = "The worker did not confirm a verified live session."
			}
			remote.stage = remoteInstallResult
			model.message = ""
			// A failed bootstrap leaves the artifacts ready. Return to physical
			// verification directly; do not infer finalization success.
			if message.response.State == "artifacts-ready" {
				remote.stage = remoteInstallConsole
				remote.formField = 0
				remote.fingerprint = ""
				remote.confirmation = ""
			}
			return model, nil
		}
	}
	if remoteInstallResponseFailed(message.response) {
		remote.stage = remoteInstallResult
		model.message = ""
		return model, nil
	}
	switch message.action {
	case "prepare":
		remote.stage = remoteInstallConsole
		remote.formField = 0
	case "bootstrap":
		if message.response.State == "recovery-attached" {
			remote.recovery = false
			model.busy = "Checking the existing installation without starting it again"
			return model.remoteInstallCommand("reconcile", domain.RemoteInstallRequest{Operation: domain.RemoteInstallReconcileOperation, OperationID: remote.operationID})
		}
		remote.stage = remoteInstallBootstrap
		model.busy = "Sending the installer from the signed cache and listing the disks"
		return model.remoteInstallCommand("finalize", domain.RemoteInstallRequest{Operation: domain.RemoteInstallPrepareOperation, OperationID: remote.operationID, Host: remote.host})
	case "finalize":
		if message.response.Session == nil || message.response.Session.Preparation == nil {
			remote.stage = remoteInstallResult
			remote.response.State = "failed"
			remote.response.Message = "The worker did not return a final disk inventory."
			return model, nil
		}
		remote.stage = remoteInstallSelectDisk
		remote.diskCursor = 0
		remote.passwordAgain = false
		preparation := message.response.Session.Preparation
		if live := remoteLiveInterface(preparation.Facts, preparation.Host.LiveIP); live != "" && live != preparation.Host.Interface {
			remote.liveInterface = live
			remote.stage = remoteInstallInterfaceMismatch
		}
	case "plan":
		if message.response.Plan == nil {
			remote.stage = remoteInstallResult
			remote.response.State = "failed"
			remote.response.Message = "The worker did not return a destructive review."
			return model, nil
		}
		remote.plan = *message.response.Plan
		remote.stage = remoteInstallReview
		remote.confirmation = ""
	case "reconcile":
		remote.stage = remoteInstallResult
		// A reopened session that was prepared on another card gets the same
		// card screen as a fresh preparation, instead of a refused plan.
		if session := message.response.Session; message.response.State == "prepared" && session != nil && session.Preparation != nil {
			preparation := session.Preparation
			if live := remoteLiveInterface(preparation.Facts, preparation.Host.LiveIP); live != "" && live != preparation.Host.Interface {
				remote.host = preparation.Host.Name
				remote.liveInterface = live
				remote.stage = remoteInstallInterfaceMismatch
			}
		}
	case "apply", "status", "verify", "reboot", "close":
		remote.stage = remoteInstallResult
	case "cancel":
		remote.stage = remoteInstallResult
		if message.response.State == "cancelled" {
			remote.bootstrapError = ""
			// The result screen reports it as a success; no warning message.
			model.message = ""
		}
	}
	return model, nil
}

// remoteInstallStep places an interactive stage in the six steps shown to
// the operator; progress and result screens have no step number.
func remoteInstallStep(stage remoteInstallationStage) (int, string) {
	switch stage {
	case remoteInstallSelectHost:
		return 1, "Choose the computer"
	case remoteInstallConsole:
		return 2, "Start the PC from USB"
	case remoteInstallFingerprint:
		return 3, "Check the fingerprint"
	case remoteInstallPassword:
		return 4, "Temporary password"
	case remoteInstallSelectDisk:
		return 5, "Choose the disk"
	case remoteInstallInterfaceMismatch:
		return 5, "Check the network card"
	case remoteInstallRotateHostKey, remoteInstallReview:
		return 6, "Check before erasing"
	}
	return 0, ""
}

var remoteDiskExclusionLabels = map[string]string{
	"boot-media":     "the USB stick you started from",
	"live-media":     "the USB stick you started from",
	"mounted":        "in use",
	"holders-active": "in use",
	"swap-active":    "used as swap",
	"read-only":      "read-only",
	"removable":      "removable drive",
	"too-small":      "too small",
	"not-disk":       "not a disk",
}

func remoteDiskExclusions(reasons []string) string {
	labels := []string{}
	for _, reason := range reasons {
		label, known := remoteDiskExclusionLabels[reason]
		if !known {
			label = sanitizeRemoteInstallText(reason)
		}
		if !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	return strings.Join(labels, ", ")
}

// remoteLiveInterface names the network card that carries the live address.
// remoteInstallAddressAfterwards names the card that carries the laboratory
// address after the restart. A PC installed over Wi-Fi uses its wired card
// then, so the cable must be connected before the restart.
func remoteInstallAddressAfterwards(host domain.RemoteInstallHost) string {
	if domain.WirelessInterfaceName(host.Interface) {
		return host.StaticIP + " on the wired card (connect the cable before the restart)"
	}
	return host.StaticIP + " on " + host.Interface
}

func remoteLiveInterface(facts domain.RemoteMachineFacts, address string) string {
	for _, networkInterface := range facts.Interfaces {
		if slices.Contains(networkInterface.Addresses, address) {
			return networkInterface.Name
		}
	}
	return ""
}

type dashboardRemoteInterfaceSavedMsg struct {
	err error
}

// saveRemoteLiveInterface cancels the prepared session, records the observed
// network card for this computer only through the ordinary reviewed settings
// save, and then prepares the computer again. The disk was never touched.
func (model dashboardModel) saveRemoteLiveInterface() (tea.Model, tea.Cmd) {
	remote := model.installation.remote
	if model.actions.RemoteInstallRequest == nil || model.actions.LoadSettings == nil || model.actions.PlanSettings == nil || model.actions.SaveSettings == nil {
		model.message = "Saving the network card is not available in this session."
		return model, nil
	}
	host, live, operationID := remote.host, remote.liveInterface, remote.operationID
	actions := model.actions
	model.busy = "Saving the network card " + live + " for " + host
	return model, func() tea.Msg {
		cancelled, err := actions.RemoteInstallRequest(domain.RemoteInstallRequest{Operation: domain.RemoteInstallCancelOperation, OperationID: operationID})
		if err != nil {
			return dashboardRemoteInterfaceSavedMsg{err: fmt.Errorf("cancel the prepared session: %w", err)}
		}
		if cancelled.State != "cancelled" {
			return dashboardRemoteInterfaceSavedMsg{err: fmt.Errorf("the prepared session was not cancelled (%s)", sanitizeRemoteInstallText(cancelled.State))}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		settings, err := actions.LoadSettings(ctx)
		if err != nil {
			return dashboardRemoteInterfaceSavedMsg{err: fmt.Errorf("read the laboratory settings: %w", err)}
		}
		names := map[string]string{}
		for name, value := range settings.Lab.HostInterfaceNames {
			names[name] = value
		}
		names[host] = live
		settings.Lab.HostInterfaceNames = names
		reviewed := actions.PlanSettings(ctx, settings)
		if reviewed.HasErrors() {
			return dashboardRemoteInterfaceSavedMsg{err: errors.New(remoteSettingsIssues(reviewed.Issues))}
		}
		saved := actions.SaveSettings(settings, reviewed)
		if saved.State != "saved" && saved.State != "unchanged" {
			message := saved.Message
			if len(saved.Issues) > 0 {
				message = remoteSettingsIssues(saved.Issues)
			}
			return dashboardRemoteInterfaceSavedMsg{err: errors.New(message)}
		}
		return dashboardRemoteInterfaceSavedMsg{}
	}
}

func remoteSettingsIssues(issues []domain.ValidationIssue) string {
	parts := []string{}
	for _, issue := range issues {
		parts = append(parts, issue.Field+": "+issue.Message)
	}
	return sanitizeRemoteInstallText(strings.Join(parts, "; "))
}

func (model dashboardModel) handleRemoteInterfaceSaved(message dashboardRemoteInterfaceSavedMsg) (tea.Model, tea.Cmd) {
	model.busy = ""
	remote := &model.installation.remote
	if message.err != nil {
		remote.stage = remoteInstallResult
		remote.response = domain.RemoteInstallResponse{OperationID: remote.operationID, State: "failed", Message: "The network card was not saved: " + sanitizeRemoteInstallText(message.err.Error())}
		return model, nil
	}
	if model.actions.PrepareRemoteInstall == nil {
		model.message = "Remote installation preparation is not available."
		return model, nil
	}
	remote.operationID, remote.fingerprint, remote.confirmation, remote.liveInterface = "", "", "", ""
	remote.bootstrapError = ""
	remote.passwordAgain = true
	remote.stage = remoteInstallPreparing
	model.busy = "Preparing the system for this computer again (can take a few minutes)"
	host := remote.host
	prepare := model.actions.PrepareRemoteInstall
	return model, func() tea.Msg {
		response, err := prepare(host)
		return dashboardRemoteInstallMsg{action: "prepare", response: response, err: err}
	}
}

// unescapeUdev turns the \xNN escapes udev puts in device names ("VBOX\x20HARDDISK")
// back into the characters they stand for, for display only.
func unescapeUdev(value string) string {
	var out strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] == '\\' && index+3 < len(value) && value[index+1] == 'x' {
			if decoded, err := strconv.ParseUint(value[index+2:index+4], 16, 8); err == nil {
				out.WriteByte(byte(decoded))
				index += 3
				continue
			}
		}
		out.WriteByte(value[index])
	}
	return strings.TrimSpace(out.String())
}

// joinNonEmpty joins the values that exist, so an absent one leaves no
// dangling separator.
func joinNonEmpty(separator string, values ...string) string {
	kept := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			kept = append(kept, value)
		}
	}
	return strings.Join(kept, separator)
}
