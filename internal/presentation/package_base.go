package presentation

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/giovantenne/nixorium/internal/domain"
)

type dashboardPackageBaseMsg struct{ report domain.PackageBaseStatus }

func (model dashboardModel) updateTitle() string {
	if model.updates.packageBase {
		return "Update system and packages"
	}
	return "Update Nixorium"
}

func (model dashboardModel) saveReviewedUpdate(plan domain.UpdatePlanReport) domain.UpdateApplyReport {
	if plan.Kind == "package-base" {
		return model.actions.SavePackageBase(plan)
	}
	return model.actions.SaveUpdate(plan)
}

func (model dashboardModel) openPackageBase() (tea.Model, tea.Cmd) {
	model.updates.packageBase = true
	model.screen = dashboardUpdate
	model.updates.plan, model.updates.result = domain.UpdatePlanReport{}, domain.UpdateApplyReport{}
	model.controller.plan, model.controller.result = domain.ControllerRebuildPlanReport{}, domain.ControllerRebuildExecutionReport{}
	model.message = ""
	model.updates.baseStatus = domain.PackageBaseStatus{}
	if model.actions.LoadPackageBase == nil || model.actions.PlanPackageBase == nil || model.actions.SavePackageBase == nil {
		model.updates.baseStatus.Issues = []domain.ValidationIssue{{Field: "capability", Message: "System updates are unavailable in this session"}}
		return model, nil
	}
	model.busy = "Reading the system and package pin"
	return model.startRead(func(ctx context.Context) tea.Msg {
		return dashboardPackageBaseMsg{report: model.actions.LoadPackageBase(ctx)}
	})
}

// nixosRelease turns a channel name (nixos-26.11) into the release people
// know (NixOS 26.11).
func nixosRelease(channel string) string {
	return "NixOS " + strings.TrimPrefix(channel, "nixos-")
}

func (model dashboardModel) packageBaseView() string {
	status := model.updates.baseStatus
	lines := []string{tuiTitle(model.updateTitle(), model.isDark), "", "Channel: " + status.Channel,
		"Revision: " + shortRevision(status.Revision), ""}
	var actions []tuiAction
	if status.Recommended != "" && len(status.Issues) == 0 {
		// The move is the action the laboratory needs; staying on the older
		// release with fresh packages is the secondary one.
		lines = append(lines,
			tuiSection(nixosRelease(status.Recommended)+" is available", model.isDark),
			"This Nixorium release was tested on it. The move downloads and builds",
			"almost the whole system: start it outside lesson time.",
			"The review lists the applications that change version before anything is saved.",
			"", tuiMuted("p updates the packages of "+nixosRelease(status.Channel)+" without moving.", model.isDark))
		actions = []tuiAction{{key: "Enter", label: "Move to " + nixosRelease(status.Recommended)}, {key: "p", label: "Update packages only"}, {key: "r", label: "Refresh"}, {key: "Esc", label: "Maintenance"}, {key: "F1", label: "Help"}}
	} else {
		lines = append(lines, "Updates can change kernel, desktop, services and applications.",
			"Nixorium and other input sources keep their existing revisions.",
			"", "Enter checks for a newer revision of the current channel.", "Review comes before saving and controller activation.")
		actions = []tuiAction{{key: "Enter", label: "Check and build"}, {key: "r", label: "Refresh"}, {key: "Esc", label: "Maintenance"}, {key: "F1", label: "Help"}}
	}
	notices := []tuiNotice{}
	if model.message != "" {
		notices = append(notices, tuiNotice{kind: tuiStatusAttention, title: model.message})
	}
	if len(status.Issues) > 0 {
		lines = append(lines, "", operationLogIssues(status.Issues))
		actions = []tuiAction{{key: "r", label: "Refresh"}, {key: "Esc", label: "Maintenance"}, {key: "F1", label: "Help"}}
	}
	return model.renderShell(tuiShell{path: []string{"Maintenance", model.updateTitle()}, body: strings.Join(lines, "\n"), notices: notices, actions: actions})
}

func (model dashboardModel) updatePackageBaseKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if key.String() == "esc" {
		model.screen = dashboardAdministration
		return model, nil
	}
	status := model.updates.baseStatus
	if len(status.Issues) > 0 {
		if key.String() == "r" {
			return model.openPackageBase()
		}
		return model, nil
	}
	switch key.String() {
	case "r":
		return model.openPackageBase()
	case "p":
		if status.Recommended != "" {
			return model.startPackageBasePlan("current")
		}
	case "enter":
		if status.Recommended != "" {
			return model.startPackageBasePlan(status.Recommended)
		}
		return model.startPackageBasePlan("current")
	}
	return model, nil
}

func (model dashboardModel) startPackageBasePlan(target string) (tea.Model, tea.Cmd) {
	model.updates.target, model.message = target, ""
	model.busy, model.updates.planning = "Validating system and package update", true
	model.updates.planProgress = domain.UpdatePlanProgress{}
	model.updates.planStarted = time.Now().UTC()
	action := func(ctx context.Context, target string, _, _ bool, progress func(domain.UpdatePlanProgress)) domain.UpdatePlanReport {
		return model.actions.PlanPackageBase(ctx, target, progress)
	}
	return model.startUpdatePlan(action, target, false, false)
}

func shortRevision(revision string) string {
	if len(revision) > 12 {
		return revision[:12]
	}
	return revision
}
