package deploymigrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func releasedGuides(t *testing.T, tag string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"UPDATES.md", "TROUBLESHOOTING.md"} {
		content, err := exec.Command("git", "-C", filepath.Join("..", ".."), "show", tag+":templates/site/"+name).Output()
		if err != nil {
			if name == "TROUBLESHOOTING.md" {
				continue
			}
			missingMigrationFixture(t, "no release "+tag+" in the Git history")
		}
		if err := os.WriteFile(filepath.Join(root, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestNixOSMoveGuidesFromEachReleasedForm(t *testing.T) {
	template := filepath.Join("..", "..", "templates", "site")
	for _, tag := range []string{"v3.0.0", "v3.16.2", "v3.17.1"} {
		t.Run(tag, func(t *testing.T) {
			root := releasedGuides(t, tag)
			outcome := nixosMoveWithoutTyping(Tree{Root: root})
			if outcome.State != Applied || len(outcome.Files) == 0 || outcome.Files[0] != "UPDATES.md" {
				t.Fatalf("%+v", outcome)
			}
			updates, _ := os.ReadFile(filepath.Join(root, "UPDATES.md"))
			current, err := os.ReadFile(filepath.Join(template, "UPDATES.md"))
			if err != nil {
				missingMigrationFixture(t, "the template is not in this source tree")
			}
			for _, text := range []string{"press **m**", "--allow-unverified --expect", "No\n`--allow-unverified` flag"} {
				if strings.Contains(string(updates), text) {
					t.Fatalf("%q left in UPDATES.md", text)
				}
			}
			// 3.17.x guides are this release's guide once migrated.
			if tag == "v3.17.1" {
				if string(updates) != string(current) {
					t.Fatal("UPDATES.md differs from this release's guide after migrating")
				}
				row, _ := os.ReadFile(filepath.Join(root, "TROUBLESHOOTING.md"))
				if strings.Contains(string(row), "press `m`") || len(outcome.Files) != 2 {
					t.Fatalf("troubleshooting row not migrated: %+v", outcome)
				}
			}
			if again := nixosMoveWithoutTyping(Tree{Root: root}); again.State != Done {
				t.Fatalf("second run: %+v", again)
			}
		})
	}
}

func TestNixOSMoveGuideEditedByHandIsLeftAlone(t *testing.T) {
	root := releasedGuides(t, "v3.17.1")
	path := filepath.Join(root, "UPDATES.md")
	content, _ := os.ReadFile(path)
	edited := strings.Replace(string(content), "press **m**, edit the target", "press **m**, write the target", 1)
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	troubleshooting, _ := os.ReadFile(filepath.Join(root, "TROUBLESHOOTING.md"))
	outcome := nixosMoveWithoutTyping(Tree{Root: root})
	if outcome.State != Manual {
		t.Fatalf("%+v", outcome)
	}
	after, _ := os.ReadFile(path)
	afterTroubleshooting, _ := os.ReadFile(filepath.Join(root, "TROUBLESHOOTING.md"))
	if string(after) != edited || string(afterTroubleshooting) != string(troubleshooting) {
		t.Fatal("a manual outcome changed a guide")
	}
}
