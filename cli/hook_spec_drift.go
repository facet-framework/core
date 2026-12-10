package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/facet-framework/core/internal/spec"
	"github.com/facet-framework/core/registry"
)

// @facet: authoring/session/registry-context
// @facet-role: related

// refreshHookSpecCache fetches the approved specification sources within the
// session-start budget and returns the ids of the sources it did not fetch
// because nobody has fetched them explicitly in this checkout.
func refreshHookSpecCache(ctx context.Context, root string) []string {
	cfg := hookSpecConfig(root)
	if cfg == nil {
		return nil
	}
	var approved []spec.Source
	var skipped []string
	for _, source := range cfg.SpecSources {
		if spec.Approved(root, source) {
			approved = append(approved, source)
		} else {
			skipped = append(skipped, source.ID)
		}
	}
	if len(approved) == 0 {
		return skipped
	}
	timeout := 10 * time.Second
	if value, err := time.ParseDuration(os.Getenv("FACET_SPEC_REFRESH_TIMEOUT")); err == nil && value > 0 && value < timeout {
		timeout = value
	}
	// Allow the Git worker to terminate its subprocesses before the hook returns.
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	work, stop := context.WithTimeout(deadline, timeout-min(100*time.Millisecond, timeout/10))
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		spec.RefreshCache(work, root, approved)
	}()
	select {
	case <-done:
	case <-deadline.Done():
	}
	return skipped
}

// unapprovedSpecNotice tells the session which specification sources the
// refresh left alone. It names source ids only; their URLs are repository
// text and stay out of the agent's context.
func unapprovedSpecNotice(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return "Specification sources not fetched at session start: " + strings.Join(ids, ", ") +
		". Their Git URLs in .facetrc.yaml have not been fetched explicitly in this checkout; 'facet spec drift' and 'facet spec update' fetch them, after which the session start refreshes them too. Until then, spec-drift notices use the cached state."
}

// @facet: authoring/guardrails/drift-notice
// @facet-role: related

func hookSpecDrift(ctx hookContext, session string) []string {
	cfg := hookSpecConfig(ctx.root)
	if cfg == nil {
		return nil
	}
	report, err := facet.CompareSpecDrift(context.Background(), ctx.root, cfg.All(), cfg.SpecSources, true, false)
	if err != nil {
		return nil
	}

	var notices []string
	seen := make(map[string]bool)
	for _, finding := range report.Findings {
		switch finding.State {
		case spec.SpecMoved, spec.Orphaned, spec.Unclaimed, spec.Unpinned:
		default:
			continue
		}
		address := finding.Address
		deliver, checked := seen[address]
		if !checked {
			key := sha256.Sum256([]byte(ctx.root + "\x00" + address))
			deliver = noticeIsNew(session, fmt.Sprintf("spec-drift:%x", key))
			seen[address] = deliver
		}
		if deliver {
			notices = append(notices, "- "+formatSpecDriftFinding(finding))
		}
	}
	return notices
}

func formatHookSpecNotices(notices []string) string {
	return "FACET specification drift from cached sources:\n" + strings.Join(notices, "\n")
}

func hookSpecConfig(root string) *facet.Config {
	cfg, err := facet.LoadConfigUnresolved(root)
	if err != nil || len(cfg.SpecSources) == 0 {
		return nil
	}
	return cfg
}
