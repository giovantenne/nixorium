package deploymigrate

import (
	"os"
	"slices"
	"strings"
)

// nixosMoveWithoutTyping updates the two guides that described the typed
// channel change: UPDATES.md (every release since 3.0.0; the paragraph has a
// form up to 3.16.2 and one in 3.17.x) and TROUBLESHOOTING.md (its
// NIXOS-OUTDATED row exists since 3.17.0). The texts were copied from the
// released templates. A guide edited by hand is left to the administrator.
func nixosMoveWithoutTyping(tree Tree) Outcome {
	updates := guideReplacement{file: "UPDATES.md", edits: []guideEdit{
		{from: []string{
			// 3.0.0 up to 3.16.2.
			"2. **Update system and packages** shows the current channel and revision.\n   Enter resolves/builds a newer revision in that same channel. It does not\n   discover or silently select another NixOS release.\n3. For a channel change, press **m**, edit the target, and press **Space** to\n   accept unverified channel compatibility. Enter validates the proposal.\n   A future channel name is only a requested target, not proof it exists or\n   is supported. Resolution/evaluation/build failures still block.\n",
			// 3.17.0 and 3.17.1.
			"2. **Update system and packages** shows the current channel and revision.\n   Enter resolves/builds a newer revision in that same channel. It does not\n   discover or silently select another NixOS release.\n3. For a channel change, press **m**, edit the target, and press **Space** to\n   accept unverified channel compatibility. Enter validates the proposal.\n   A future channel name is only a requested target, not proof it exists or\n   is supported. Resolution/evaluation/build failures still block.\n   Update Nixorium first: each Nixorium release accepts only the NixOS\n   releases it was tested on (3.17.0: nixos-26.05 and nixos-26.11) and\n   refuses any other target. Nixorium 3.16.2 and older do not work on\n   nixos-26.11.\n",
		}, to: "2. **Update system and packages** shows the current channel and revision.\n   When the laboratory follows the current NixOS release, Enter\n   resolves/builds a newer revision in that same channel.\n3. When the laboratory follows an older NixOS release than the one this\n   Nixorium release recommends (3.18.0: nixos-26.11), the screen says that\n   release is available and Enter starts the move to it: there is nothing to\n   type or acknowledge. **p** updates the packages of the current release\n   instead, without moving. Start the move outside lesson time: it downloads\n   and builds most of the system again. Resolution/evaluation/build failures\n   still block. Update Nixorium first: each Nixorium release accepts only the\n   NixOS releases it was tested on (3.17.0 and later: nixos-26.05 and\n   nixos-26.11) and refuses any other target. Nixorium 3.16.2 and older do\n   not work on nixos-26.11.\n"},
		{from: []string{"nixorium package-base plan --target nixos-26.11 --allow-unverified\nnixorium package-base apply --target nixos-26.11 --allow-unverified --expect <review-token> --yes\n"}, to: "nixorium package-base plan --target nixos-26.11\nnixorium package-base apply --target nixos-26.11 --expect <review-token> --yes\n"},
		{from: []string{"Build success remains explicitly runtime/hardware-unverified. No\n`--allow-unverified` flag bypasses input integrity, clean-state checks,\nreadiness, builds, offline consistency or a stale review token.\n"}, to: "Build success remains explicitly runtime/hardware-unverified. Nothing\nbypasses input integrity, clean-state checks, readiness, builds, offline\nconsistency or a stale review token. `--allow-unverified`, which channel\nchanges needed before 3.18.0, is still accepted and changes nothing.\n"},
	}}
	troubleshooting := guideReplacement{file: "TROUBLESHOOTING.md", optional: true, edits: []guideEdit{
		// 3.17.0 and 3.17.1; older guides have no such row.
		{from: []string{"| `NIXOS-OUTDATED` | The laboratory runs an older NixOS release | Move to the newer release when the laboratory is free: update Nixorium first, then Maintenance \u2192 Update system and packages, press `m`, type the release (for Nixorium 3.17.0, `nixos-26.11`), review, save, Apply to controller and update the computers. The first update downloads most of the system again |\n"}, to: "| `NIXOS-OUTDATED` | The laboratory runs an older NixOS release | Move to the newer release when the laboratory is free: update Nixorium first, then Maintenance \u2192 Update system and packages and press Enter (Move to NixOS 26.11), review and press Enter to save and update the controller, then Update computers. The move downloads most of the system again |\n"},
	}}
	return applyGuides(tree, updates, troubleshooting)
}

// guideEdit replaces one of the released forms of a passage with its new text.
type guideEdit struct {
	from []string
	to   string
}

// guideReplacement is a set of edits made to one guide together: all of them
// or, when a passage is in none of its known forms, none.
type guideReplacement struct {
	file string
	// optional: a guide in which no passage is present at all is done.
	optional bool
	edits    []guideEdit
}

// plan computes the new text of the guide without writing it.
func (replacement guideReplacement) plan(tree Tree) (string, os.FileMode, Outcome) {
	content, mode, found, err := tree.Read(replacement.file)
	if err != nil || !found {
		if replacement.optional && err == nil {
			return "", 0, Outcome{State: Done}
		}
		return "", 0, Outcome{State: Manual, Detail: replacement.file + " is missing or cannot be read"}
	}
	text := string(content)
	changed, absent := false, 0
	for _, edit := range replacement.edits {
		matched := false
		// The longest form first: an earlier form can be the beginning of a
		// later one (3.17.0 added sentences to the 3.16.x paragraph).
		forms := slices.Clone(edit.from)
		slices.SortStableFunc(forms, func(a, b string) int { return len(b) - len(a) })
		for _, form := range forms {
			if strings.Count(text, form) == 1 {
				text, matched, changed = strings.Replace(text, form, edit.to, 1), true, true
				break
			}
		}
		if !matched && !strings.Contains(text, edit.to) {
			absent++
		}
	}
	switch {
	case absent == len(replacement.edits) && replacement.optional:
		return "", 0, Outcome{State: Done}
	case absent > 0:
		return "", 0, Outcome{State: Manual, Detail: replacement.file + " was changed by hand: update its description of the NixOS release change from this release's guide"}
	case !changed:
		return "", 0, Outcome{State: Done}
	}
	return text, mode, Outcome{State: Applied, Files: []string{replacement.file}}
}

// applyGuides changes every guide or, when one of them was edited by hand,
// none: a manual outcome touches nothing.
func applyGuides(tree Tree, replacements ...guideReplacement) Outcome {
	type write struct {
		file string
		text string
		mode os.FileMode
	}
	writes := []write{}
	for _, replacement := range replacements {
		text, mode, outcome := replacement.plan(tree)
		switch outcome.State {
		case Manual:
			return outcome
		case Applied:
			writes = append(writes, write{replacement.file, text, mode})
		}
	}
	if len(writes) == 0 {
		return Outcome{State: Done}
	}
	result := Outcome{State: Applied}
	for _, item := range writes {
		if err := tree.Write(item.file, []byte(item.text), item.mode); err != nil {
			return Outcome{State: Manual, Detail: item.file + " cannot be written"}
		}
		result.Files = append(result.Files, item.file)
	}
	return result
}
