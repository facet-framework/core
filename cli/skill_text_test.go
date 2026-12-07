package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func skillText(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cliModuleRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// An agent that cannot name the owner must be told how to say so: a vague
// "leave it unknown" leads to a failing lint or an invented team.
func TestTheAuthoringTextsSayHowToLeaveAnOwnerUnknown(t *testing.T) {
	for _, rel := range []string{"skills/authoring/SKILL.md", "agents/record-writer.md", "docs/AUTHORING.md", "skills/setup/SKILL.md"} {
		text := skillText(t, rel)
		if !strings.Contains(text, "team: null") {
			t.Errorf("%s does not say that an unknown owner is written `team: null`", rel)
		}
		for _, vague := range []string{"leave it unknown", "leave it unresolved", "blocks validation", "cannot yet validate"} {
			if strings.Contains(text, vague) {
				t.Errorf("%s still says %q", rel, vague)
			}
		}
	}
}

// Updating one scenario of an existing record must not send the agent through
// the long guide.
func TestTheAuthoringSkillKeepsTheLongGuideForNewRecords(t *testing.T) {
	text := skillText(t, "skills/authoring/SKILL.md")
	for _, want := range []string{"Updating an existing record: do not read the long guide", "scenario_upsert", "new record or a new record type"} {
		if !strings.Contains(text, want) {
			t.Errorf("the authoring skill lacks %q", want)
		}
	}
	if strings.Contains(text, "Read it before\nwriting anything") {
		t.Error("the authoring skill still tells every agent to read the long guide first")
	}
	front := text[:strings.Index(text[3:], "---")+3]
	if len(front) > 1400 {
		t.Errorf("the skill's description trigger grew to %d characters; keep it narrow", len(front))
	}
}

// The branch-baseline workflow needs a state an agent can call done.
func TestTheBeforePRSkillNamesTheDoneState(t *testing.T) {
	text := skillText(t, "skills/before-pr/SKILL.md")
	for _, want := range []string{"followed:", "recordChanged", "Clean: no drift is open", "Done state"} {
		if !strings.Contains(text, want) {
			t.Errorf("the before-pr skill lacks %q", want)
		}
	}
}

// A behaviour change that makes a Knowledge answer wrong must correct that
// fact in the same change; an agent that only reports the stale answer leaves
// a record whose scenario and Knowledge answer name different limits.
func TestStaleKnowledgeIsCorrectedNotOnlyFlagged(t *testing.T) {
	for _, rel := range []string{"skills/authoring/SKILL.md", "agents/record-writer.md", "skills/knowledge/SKILL.md"} {
		text := strings.Join(strings.Fields(skillText(t, rel)), " ")
		if !strings.Contains(text, "correct") || !strings.Contains(text, "Knowledge answer") {
			t.Errorf("%s does not say to correct a Knowledge answer the change made wrong", rel)
		}
		for _, old := range []string{"do not silently rewrite", "Flag it; do not rewrite it", "owner must revise it"} {
			if strings.Contains(text, old) {
				t.Errorf("%s still says %q", rel, old)
			}
		}
	}
}
