//go:build unix

package facet

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The manifest is committed, so 'facet docs check' must not use its paths to
// look outside the repository (an existence and digest oracle) or to open a
// FIFO or device that never answers.
func TestCheckManifestStaysInsideTheRepository(t *testing.T) {
	reg := newProject(t)
	m := recordArtifact(t, reg)
	outside := filepath.Join(filepath.Dir(reg.Root), "outside-"+filepath.Base(reg.Root)+".md")
	mustWrite(t, outside, "secret\n")
	t.Cleanup(func() { os.Remove(outside) })
	sum, err := HashFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(reg.Root, "docs/help/pipe.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(reg.Root, "docs/help/link.md")); err != nil {
		t.Fatal(err)
	}

	base := m.Artifacts[0]
	escape := "../" + filepath.Base(outside)
	subjects := []string{escape, outside, "docs/help/link.md", "docs/help/pipe.md"}
	for _, subject := range subjects {
		a := base
		a.Subject = Subject{Path: subject}
		m.Artifacts = append(m.Artifacts, a)
	}
	withInputs := base
	withInputs.Subject = Subject{Path: "docs/help/pay.md"}
	withInputs.Inputs = append(append([]Input(nil), base.Inputs...),
		Input{Role: "record", URI: escape, Digest: Digest{SHA256: sum}},
		Input{Role: "record", URI: "docs/help/link.md", Digest: Digest{SHA256: sum}},
		Input{Role: "record", URI: "docs/help/pipe.md", Digest: Digest{SHA256: sum}},
	)
	m.Artifacts = append(m.Artifacts, withInputs)
	badFeature := base
	badFeature.Feature = "../../../" + strings.TrimSuffix(filepath.Base(outside), ".md")
	m.Artifacts = append(m.Artifacts, badFeature)

	anchors, err := ScanAnchors(reg.Root, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []Status, 1)
	go func() { done <- CheckManifest(reg, m, anchors) }()
	var statuses []Status
	select {
	case statuses = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("CheckManifest blocked on a manifest path")
	}

	for i, subject := range subjects {
		if st := statuses[1+i]; st.State != StateMissing {
			t.Errorf("subject %q must count as missing, got %s", subject, st.State)
		}
	}
	reasons := strings.Join(statuses[1+len(subjects)].Reasons, "\n")
	for _, uri := range []string{escape, "docs/help/link.md", "docs/help/pipe.md"} {
		if !strings.Contains(reasons, "input "+uri+" can no longer be read") {
			t.Errorf("input %q must be unreadable, got:\n%s", uri, reasons)
		}
	}
	if st := statuses[len(statuses)-1]; st.State != StateOrphaned {
		t.Errorf("a feature id that is not canonical must not name a record, got %s", st.State)
	}
}
