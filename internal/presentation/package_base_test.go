package presentation

import (
	"bytes"
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/giovantenne/nixorium/internal/domain"
)

func TestPackageBaseRenderGallery(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 30}, {180, 45}} {
		for _, dark := range []bool{false, true} {
			for _, state := range []string{"pin", "migration", "review", "error", "recovery"} {
				model := dashboardModel{screen: dashboardUpdate, updates: updateModel{packageBase: true, baseStatus: domain.PackageBaseStatus{Channel: "nixos-26.05", Revision: strings.Repeat("a", 40)}}, width: size[0], height: size[1], isDark: dark}
				required := []string{"Update system and packages", "Esc", "Help"}
				switch state {
				case "pin":
					required = append(required, "Check and build")
				case "migration":
					model.updates.baseStatus.Recommended = "nixos-26.11"
					required = append(required, "NixOS 26.11 is available", "outside lesson time", "Move to NixOS 26.11", "Update packages only")
				case "review":
					model.screen = dashboardUpdateReview
					model.updates.plan = domain.UpdatePlanReport{State: "ready", Kind: "package-base", CurrentRef: "nixos-26.05", Target: "nixos-26.11", Diff: domain.GitDiff{Content: strings.Repeat("+ reviewed change\n", 40)}}
					required = append(required, "unverified", "Enter", "Cancel")
				case "error":
					model.updates.baseStatus.Issues = []domain.ValidationIssue{{Field: "input", Message: "Review the legacy deployment migration"}}
					required = append(required, "legacy", "Refresh")
				case "recovery":
					model.updates.result = domain.UpdateApplyReport{Operation: "update-save", State: "partial", Updated: true, RecoveryRequired: true, Message: "Saving needs recovery"}
					required = []string{"Update system and packages", "recovery", "Complete save", "Esc", "Maintenance", "Help"}
				}
				view := model.View().Content
				if lipgloss.Width(view) > size[0] || lipgloss.Height(view) > size[1] {
					t.Fatalf("%s overflow %dx%d: %s", state, size[0], size[1], view)
				}
				// The channel is never typed: the release to move to is offered.
				if strings.Contains(view, "Change channel") || strings.Contains(view, "Accept unverified") {
					t.Fatalf("%s still offers the typed channel form:\n%s", state, view)
				}
				for _, profile := range []colorprofile.Profile{colorprofile.ASCII, colorprofile.ANSI, colorprofile.ANSI256} {
					var output bytes.Buffer
					writer := colorprofile.Writer{Forward: &output, Profile: profile}
					if _, err := writer.Write([]byte(view)); err != nil {
						t.Fatal(err)
					}
					for _, text := range required {
						if !strings.Contains(output.String(), text) {
							t.Fatalf("%s %dx%d missing %q:\n%s", state, size[0], size[1], text, output.String())
						}
					}
				}
			}
		}
	}
}

func TestSystemUpdateJourneyRequiresReviewAndUsesSeparateSave(t *testing.T) {
	planned, saved, activated := 0, 0, 0
	model := dashboardModel{screen: dashboardAdministration, width: 80, height: 24,
		actions: DashboardActions{
			LoadPackageBase: func(ctx context.Context) domain.PackageBaseStatus {
				return domain.PackageBaseStatus{Channel: "nixos-26.05", Revision: strings.Repeat("a", 40), Recommended: "nixos-26.11"}
			},
			PlanPackageBase: func(ctx context.Context, target string, progress func(domain.UpdatePlanProgress)) domain.UpdatePlanReport {
				planned++
				if target != "nixos-26.11" {
					t.Fatalf("target=%s", target)
				}
				progress(domain.UpdatePlanProgress{Phase: domain.UpdatePlanPhaseBuild, Detail: "Building the controller", Current: 1, Total: 2})
				return domain.UpdatePlanReport{Kind: "package-base", State: "ready", Target: target, Diff: domain.GitDiff{Content: "+ reviewed base\n"}, PackageBase: &domain.PackageBaseChange{CurrentChannel: "nixos-26.05", TargetChannel: target}}
			},
			SavePackageBase: func(plan domain.UpdatePlanReport) domain.UpdateApplyReport {
				saved++
				return domain.UpdateApplyReport{State: "saved", Updated: true}
			},
			SaveUpdate: func(domain.UpdatePlanReport) domain.UpdateApplyReport {
				t.Fatal("used framework save")
				return domain.UpdateApplyReport{}
			},
			PlanController: func(ctx context.Context) domain.ControllerRebuildPlanReport {
				return domain.ControllerRebuildPlanReport{State: "ready"}
			},
			ApplyController: func(domain.ControllerRebuildPlanReport) domain.ControllerRebuildExecutionReport {
				activated++
				return domain.ControllerRebuildExecutionReport{State: "completed", Applied: true, Verified: true}
			},
		},
	}
	next, command := model.Update(tea.KeyPressMsg{Text: "b"})
	model = next.(dashboardModel)
	if command == nil || !model.updates.packageBase {
		t.Fatal("maintenance task unreachable")
	}
	next, _ = model.Update(command())
	model = next.(dashboardModel)
	if !strings.Contains(model.View().Content, "nixos-26.05") || !strings.Contains(model.View().Content, "Move to NixOS 26.11") {
		t.Fatal(model.View().Content)
	}
	// One key starts the move: nothing to type, nothing to tick.
	next, command = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model = next.(dashboardModel)
	for command != nil && model.screen != dashboardUpdateReview {
		next, command = model.Update(command())
		model = next.(dashboardModel)
	}
	if planned != 1 || saved != 0 || activated != 0 || model.screen != dashboardUpdateReview {
		t.Fatalf("plan=%d save=%d activation=%d screen=%d", planned, saved, activated, model.screen)
	}
	if !strings.Contains(model.View().Content, "unverified") {
		t.Fatal("review hides runtime limits")
	}
	next, command = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model = next.(dashboardModel)
	for command != nil {
		next, command = model.Update(command())
		model = next.(dashboardModel)
	}
	if saved != 1 || activated != 1 || !model.controller.result.Verified {
		t.Fatalf("save=%d activation=%d", saved, activated)
	}
}

func TestSystemUpdatePackagesOnlyStaysOnTheChannel(t *testing.T) {
	for _, test := range []struct {
		recommended, key, target string
	}{
		{"nixos-26.11", "p", "current"},
		{"", "enter", "current"},
		{"", "p", ""},
		{"nixos-26.11", "m", ""},
		{"", "m", ""},
	} {
		targets := []string{}
		model := dashboardModel{screen: dashboardUpdate, width: 80, height: 24, updates: updateModel{packageBase: true, baseStatus: domain.PackageBaseStatus{Channel: "nixos-26.05", Recommended: test.recommended}},
			actions: DashboardActions{PlanPackageBase: func(ctx context.Context, target string, _ func(domain.UpdatePlanProgress)) domain.UpdatePlanReport {
				targets = append(targets, target)
				return domain.UpdatePlanReport{Kind: "package-base", State: "ready", Target: target}
			}}}
		key := tea.KeyPressMsg{Text: test.key}
		if test.key == "enter" {
			key = tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		next, command := model.Update(key)
		model = next.(dashboardModel)
		if test.target == "" {
			if command != nil || model.updates.planning {
				t.Fatalf("%s with recommendation %q started a plan", test.key, test.recommended)
			}
			continue
		}
		if command == nil || model.updates.target != test.target {
			t.Fatalf("%s with recommendation %q: target %q, want %q", test.key, test.recommended, model.updates.target, test.target)
		}
	}
}

func TestSystemPartialSaveDoesNotOfferOrStartControllerActivation(t *testing.T) {
	model := dashboardModel{screen: dashboardUpdate, updates: updateModel{packageBase: true, result: domain.UpdateApplyReport{Operation: "update-save", State: "partial", Updated: true, RecoveryRequired: true}}}
	if strings.Contains(model.View().Content, "Retry controller") || strings.Contains(model.View().Content, "saved safely") {
		t.Fatal("partial save presented as complete")
	}
	_, command := model.Update(tea.KeyPressMsg{Text: "a"})
	if command != nil {
		t.Fatal("partial save started activation")
	}
}
