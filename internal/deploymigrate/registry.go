package deploymigrate

import "strings"

// Registry is the list of migrations of this release, in the order they
// run. Append new migrations at the end; never remove a released one or change
// what it writes (widening the forms it recognises is allowed).
var Registry = []Migration{
	{
		ID:          "2026-10-workstation-is-controller",
		Description: "The workstation profile finds the controller with isController: computers that share a configuration have no single name (ADR 0033).",
		Apply: func(tree Tree) Outcome {
			return ReplaceExact(tree, "modules/workstation.nix",
				"  isController = args ? hostName && args.hostName == (labSettings.masterHostName or null);\n",
				"  isController = args.isController or false;\n")
		},
	},
	{
		ID:          "2026-10-jq-in-every-laboratory",
		Description: "jq joins the software every laboratory starts with, on the controller and all clients.",
		Apply: func(tree Tree) Outcome {
			return AddSharedPackage(tree, "jq")
		},
	},
	{
		ID:          "2026-10-ttfx-screensaver",
		Description: "The lab screensaver uses ttfx, the faster Rust version of its text effects, at 30 frames per second, and stops when the screen goes blank after 30 idle minutes.",
		Apply: func(tree Tree) Outcome {
			if screensaverInCore(tree) {
				return Outcome{State: Done}
			}
			// Released forms: 2.0.0-beta.4 up to 3.5.0 (the tte screensaver that
			// locked the session), 3.6.0, and 3.6.1 up to 3.10.0-beta.3. The
			// forms before 3.6.0 were added after release: they only widen which
			// files are replaced, the new content is unchanged.
			const id = "2026-10-ttfx-screensaver"
			return ReplaceWholeFiles(tree, []WholeFile{
				{Path: "modules/screensaver.nix", Content: frozen(id, "screensaver.nix"), Released: []string{
					"57b3b2f31d51ac0fed7e4875effff51484a0c7b3efbb543cda920a87c2a77086",
					"5080f60ffc5dfe4244ea197886b6b0dab8d3199957d475d5b131c2ced14ba9ca",
					"a65abcd56b3624cd8159bad89c99bc9bd993e9f7e350d818e95281efc8cf3b4c",
				}},
				{Path: "scripts/cmd-screensaver.sh", Content: frozen(id, "cmd-screensaver.sh"), Released: []string{
					"e91fe6ce438d4f8589cea1da3b41162333824c48c480917275d415a191296310",
					"c4bc7fb93494dd55f2e4a1209032abb2783d8d69764a83d4697f5c52da5dcc8d",
				}, Later: []string{
					// 2026-10-screensaver-60-fps applied, as released in 3.10.0.
					"29f1b0ff986cc02d91db8f39dc48531b1d48c08ef5788548be7d19d352b395f6",
				}},
				{Path: "scripts/screensaver-monitor.sh", Content: frozen(id, "screensaver-monitor.sh"), Released: []string{
					"102183eaefdd54f35799f4ec0c5be605a54de6e35347fbec9de3a5212084d0c8",
					"1ca0eda66faa35f0cc974da0bc92b97d1a4cd9d1081901905b1a0f3a0a3ac128",
					"9a8d5fd89b6ddd475d6f0bfb5b767cee9fd7ba67b1ab6d0b92b58d09ea954359",
				}, Later: []string{
					// 2026-10-screensaver-idle-inhibitors applied.
					"ecbe4e02fed27c4eb7e5bfa67c470dd15705410435d062e63babeb715ed27b86",
				}},
			})
		},
	},
	{
		ID:          "2026-10-screensaver-60-fps",
		Description: "The lab screensaver draws 60 frames per second instead of 30: its effects advance once per frame, so at 30 they ran at half speed.",
		Apply: func(tree Tree) Outcome {
			if screensaverInCore(tree) {
				return Outcome{State: Done}
			}
			return ReplaceExact(tree, "scripts/cmd-screensaver.sh",
				"  # 30 frames per second look the same here and cost the terminal a quarter of\n  # the drawing that 120 would.\n  ttfx -i \"$SCREENSAVER_TEXT\" \\\n    --frame-rate 30 \\\n",
				"  # Effects advance once per frame, so the frame rate is also their speed: 60\n  # keeps them lively for half the drawing that 120 cost the terminal.\n  ttfx -i \"$SCREENSAVER_TEXT\" \\\n    --frame-rate 60 \\\n")
		},
	},
	{
		ID:          "2026-10-teacher-dock-classroom-launcher",
		Description: "The teacher's dock icon is always the classroom launcher, which opens the Nixorium menu when the classroom view is off.",
		Apply: func(tree Tree) Outcome {
			return ReplaceExact(tree, "modules/workstation.nix",
				"  teacherFavorites = lib.optionals isController\n    [ (if labSettings.classroomView or true then \"nixorium-classroom.desktop\" else \"nixorium.desktop\") ]\n",
				"  teacherFavorites = lib.optionals isController\n    [ \"nixorium-classroom.desktop\" ]\n")
		},
	},
	{
		ID:          "2026-10-screensaver-idle-inhibitors",
		Description: "The lab screensaver does not start while an application or the Caffeine toggle keeps the screen on.",
		Apply: func(tree Tree) Outcome {
			if screensaverInCore(tree) {
				return Outcome{State: Done}
			}
			return ReplaceExact(tree, "scripts/screensaver-monitor.sh",
				"while true; do\n  IDLE_MS=$(get_idle_ms)\n\n  if [[ \"$IDLE_MS\" -ge \"$IDLE_BLANK_MS\" ]]; then\n",
				"# An application or the Caffeine toggle that keeps the screen on (a session\n# idle inhibitor) keeps the screensaver away too.\nidle_inhibited() {\n  gdbus call --session \\\n    --dest org.gnome.SessionManager \\\n    --object-path /org/gnome/SessionManager \\\n    --method org.gnome.SessionManager.IsInhibited 8 2>/dev/null |\n  grep -q true\n}\n\nwhile true; do\n  IDLE_MS=$(get_idle_ms)\n  if idle_inhibited; then\n    IDLE_MS=0\n  fi\n\n  if [[ \"$IDLE_MS\" -ge \"$IDLE_BLANK_MS\" ]]; then\n")
		},
	},
	{
		ID:          "2026-10-staff-home-writes-as-owner",
		Description: "Editor and browser defaults in the administrator's and teacher's homes are written as those users, so a link left in a home cannot redirect a write to a system file.",
		Apply: func(tree Tree) Outcome {
			// Released form: 3.0.0 up to 3.11.0.
			const id = "2026-10-staff-home-writes-as-owner"
			return ReplaceWholeFiles(tree, []WholeFile{
				{Path: "modules/home-profile.nix", Content: frozen(id, "home-profile.nix"), Released: []string{
					"e93dd4f571ba6e88ce940d0ee31c7ede1e1f3fd1dfa59784d3a3e0258f4325ea",
				}},
			})
		},
	},
	{
		ID:          "2026-11-screensaver-in-core",
		Description: "The lab screensaver is now part of Nixorium: its module and scripts leave the deployment, which keeps only the logo it animates (assets/logo.txt).",
		Apply: func(tree Tree) Outcome {
			// Every form the earlier screensaver migrations leave, as released
			// in 3.10.0 up to 3.12.0, and the leftover of 3.5.0 and older.
			return RemoveFiles(tree, "modules/shared.nix", "    ./screensaver.nix\n", []RemovedFile{
				{Path: "modules/screensaver.nix", Released: []string{
					"d7365b1cad8afa7cf9506409bf56f06282094d5f4ab5dc5c034df4b0708fe1c6",
				}},
				{Path: "scripts/cmd-screensaver.sh", Released: []string{
					"29f1b0ff986cc02d91db8f39dc48531b1d48c08ef5788548be7d19d352b395f6",
					"f9a9e775670838a6d5d2a435f682f9598ee6422f13a2dca91dc936b7f2d82e21",
				}},
				{Path: "scripts/screensaver-monitor.sh", Released: []string{
					"ecbe4e02fed27c4eb7e5bfa67c470dd15705410435d062e63babeb715ed27b86",
					"7d58036ffee944f02da816c04e9354beb93658c1c351413ec3cd01a8183ed5eb",
				}},
				{Path: "scripts/launch-screensaver.sh", Optional: true, Released: []string{
					"00a2f868c00e3760fd5940bd72b9527ac7219090663714bfd21f9c82ffa0e682",
				}},
			})
		},
	},
	{
		ID:          "2026-11-profile-helper-in-core",
		Description: "The software profile menu of the controller installation comes from Nixorium itself: its unused copy, scripts/configure-software-profile.sh, leaves the deployment.",
		Apply: func(tree Tree) Outcome {
			// Released forms: 2.0.0, 2.1.0 up to 3.5.0, 3.6.0 up to 3.12.0.
			return RemoveLeftovers(tree, []RemovedFile{
				{Path: "scripts/configure-software-profile.sh", Released: []string{
					"a5c1246c68d48ee0e1bcead5f8134ef6051405b9bb56bf310971181ef85e5db8",
					"93ae918bb5208378c00b2a6d4c7c0b131e5cd1c5c16b2b3c4cd982f4bc8457ae",
					"d26ad56ecec8a00c854d0fe671a4025c178be04b0a17a0bba547b27580849993",
				}},
			})
		},
	}, {
		ID:          "2026-11-administrator-guides",
		Description: "The administrator guide (README.md) becomes a short index, with separate guides for the classroom, installation, software and maintenance beside it.",
		Apply:       administratorGuides,
	},
	{
		ID:          "2026-12-java-25",
		Description: "Java 21 becomes Java 25, which the Java extension of Visual Studio Code now requires, wherever the laboratory names it.",
		Apply:       javaTwentyFive,
	},
	{
		ID:          "2026-12-nixos-move-without-typing",
		Description: "The update and troubleshooting guides describe the move to a newer NixOS release as Update system and packages now offers it: one Enter, nothing to type or tick.",
		Apply:       nixosMoveWithoutTyping,
	},
}

// javaTwentyFive renames the package jdk21 to jdk25 wherever a deployment
// names it as a quoted package name: the software declaration, the editor
// catalog and the software presets. Files that do not name jdk21 are left
// alone; a file that names both is left for the administrator.
func javaTwentyFive(tree Tree) Outcome {
	var changed []string
	for _, file := range []string{SoftwareFile, "workspace-catalog.nix", "software-presets.json"} {
		content, mode, found, err := tree.Read(file)
		if err != nil {
			return Outcome{State: Manual, Detail: file + " cannot be read"}
		}
		if !found || !strings.Contains(string(content), `"jdk21"`) {
			continue
		}
		if strings.Contains(string(content), `"jdk25"`) {
			return Outcome{State: Manual, Detail: file + " names both jdk21 and jdk25: keep one"}
		}
		if err := tree.Write(file, []byte(strings.ReplaceAll(string(content), `"jdk21"`, `"jdk25"`)), mode); err != nil {
			return Outcome{State: Manual, Detail: file + " cannot be written"}
		}
		changed = append(changed, file)
	}
	if len(changed) == 0 {
		return Outcome{State: Done}
	}
	return Outcome{State: Applied, Files: changed}
}

// screensaverInCore reports whether the deployment no longer carries the lab
// screensaver (2026-11-screensaver-in-core): the earlier migrations of its
// files then have nothing left to change.
func screensaverInCore(tree Tree) bool {
	for _, name := range []string{"modules/screensaver.nix", "scripts/cmd-screensaver.sh", "scripts/screensaver-monitor.sh"} {
		if _, _, found, err := tree.Read(name); found || err != nil {
			return false
		}
	}
	return true
}
