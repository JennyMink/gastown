package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/steveyegge/gastown/internal/beads"
)

// deliveredSliceBytes is how much of gt prime's stdout the SessionStart hook
// actually pushes into an agent's context. Beyond it the harness writes the
// output to a file and offers a path — which is pull, not push.
//
// Measured at 2048 on a real crew session (payload 100,921 bytes on disk;
// "Output too large (98KB) … Preview (first 2KB)"). The exact threshold is
// imposed by the harness, not by gt, and may differ per agent runtime — which
// is why the load-bearing assertion below is the ORDERING one ("above the push
// instruction"), with this byte budget as the corroborating check.
const deliveredSliceBytes = 2048

// pinnedStubBeads is the fixture population. Assertions derive their expected
// IDs from this slice rather than restating them, so adding a directive here
// extends the check instead of silently going unasserted.
var pinnedStubBeads = []*beads.Issue{
	{
		ID:       "si-gpco",
		Title:    "DIRECTIVE: MERGE DRAIN PROTOCOL - serial drain, rebase immediately before EACH merge (never batch-rebase); ALL CREW hold direct pushes until refinery announces DRAIN COMPLETE",
		Status:   beads.StatusPinned,
		Priority: 1,
	},
	{
		ID:       "si-gzif",
		Title:    "DIRECTIVE: polecat/* merge rule - reject on the REPLAY TEST (merge-base == a root commit), NOT on being a polecat branch",
		Status:   beads.StatusPinned,
		Priority: 1,
	},
}

// primeTestCtxWithPinned stands up a town whose bd reports pinnedStubBeads for
// an unassigned pinned list, and returns a crew RoleContext pointed at it.
func primeTestCtxWithPinned(t *testing.T, issues []*beads.Issue) RoleContext {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX bd stub")
	}

	townRoot := t.TempDir()
	binDir := filepath.Join(townRoot, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}

	payload, err := json.Marshal(issues)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	if strings.ContainsAny(string(payload), "'\\") {
		t.Fatalf("fixture would break the single-quoted shell stub: %s", payload)
	}

	// Only the unassigned pinned list gets the directives. The assignee-scoped
	// pinned query (attachment status) must stay empty or it changes what else
	// lands in the delivered slice.
	bdScript := fmt.Sprintf(`#!/bin/sh
for a in "$@"; do
  case "$a" in
    --assignee=*) echo '[]'; exit 0 ;;
  esac
done
for a in "$@"; do
  case "$a" in
    --status=pinned) echo '%s'; exit 0 ;;
  esac
done
echo '[]'
exit 0
`, payload)
	writeBDStub(t, binDir, bdScript, "")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return RoleContext{
		Role:     RoleCrew,
		Rig:      "silicon",
		Polecat:  "Frank",
		TownRoot: townRoot,
		WorkDir:  townRoot,
	}
}

// TestPinnedDirectivesReachTheDeliveredSlice is the acceptance test for
// si-8rgr, and its whole point is WHERE it looks. Grepping the full payload
// passes on a fix appended at byte 40,000 — a fix that makes
// `gt prime | grep si-gpco` return a hit and changes nothing for any agent.
// So this asserts on offsets, against the real composed output of
// outputRoleContext rather than a re-assembled copy of it.
func TestPinnedDirectivesReachTheDeliveredSlice(t *testing.T) {
	ctx := primeTestCtxWithPinned(t, pinnedStubBeads)

	out := captureStdout(t, func() {
		if _, err := outputRoleContext(ctx); err != nil {
			t.Errorf("outputRoleContext: %v", err)
		}
	})

	// The two markers this bead exists because of: the formula heading, and the
	// push instruction inside it that a hold contradicts.
	fallacyAt := strings.Index(out, "Approval Fallacy")
	if fallacyAt < 0 {
		t.Fatalf("crew formula did not render; nothing to be positioned against:\n%s", out)
	}
	pushAt := strings.Index(out, "Push your commits")
	if pushAt < 0 {
		t.Fatalf("push instruction not found; the ordering assertion would be vacuous:\n%s", out)
	}

	// Every assertion below is inside this loop, so an empty candidate set makes
	// the test PASS while asserting nothing — and a self-disable that does not
	// SKIP is invisible to skip censuses, to the run banner, and to any
	// marker-based gate, because those turn a skip into a failure and there is
	// no skip to turn. Assert the denominator first (jwe, si-64fu).
	if len(pinnedStubBeads) == 0 {
		t.Fatal("fixture population is empty; every assertion below would be skipped silently")
	}

	for _, want := range pinnedStubBeads {
		at := strings.Index(out, want.ID)
		switch {
		case at < 0:
			t.Errorf("%s absent from gt prime output entirely", want.ID)
		case at > fallacyAt:
			t.Errorf("%s at byte %d, BELOW the Approval Fallacy heading at %d — it renders as applied and delivers nothing",
				want.ID, at, fallacyAt)
		case at > pushAt:
			t.Errorf("%s at byte %d, below the push instruction at %d", want.ID, at, pushAt)
		case at >= deliveredSliceBytes:
			t.Errorf("%s at byte %d, past the %d-byte delivered slice", want.ID, at, deliveredSliceBytes)
		}
	}

	// The block must not be so large that it evicts what it was inserted above.
	if fallacyAt >= deliveredSliceBytes {
		t.Errorf("directive block pushed the Approval Fallacy to byte %d, past the %d-byte slice",
			fallacyAt, deliveredSliceBytes)
	}
}

// TestPinnedDirectivesReadAsConstraint guards the second property si-8rgr asks
// for: the delivered text has to bind the reader, not read as one more line of
// a status dump. "Pinned" was already named in the delivered 2KB before this
// change — as terminology, with no instruction to check it.
func TestPinnedDirectivesReadAsConstraint(t *testing.T) {
	got := renderPinnedDirectives("silicon", pinnedStubBeads, nil)

	for _, want := range []string{
		"BIND YOU NOW",                // it is a constraint
		"do NOT appear in `bd ready`", // and why the reader has not already seen it
		"bd list --status pinned",     // the command that returns the rest
	} {
		if !strings.Contains(got, want) {
			t.Errorf("directive block missing %q:\n%s", want, got)
		}
	}
}

// TestPinnedDirectivesBudget bounds the block. It is spending the scarcest
// space in the system, and a rig that pins twenty beads must not be able to
// consume the delivered slice.
func TestPinnedDirectivesBudget(t *testing.T) {
	many := make([]*beads.Issue, 20)
	for i := range many {
		many[i] = &beads.Issue{
			ID:       fmt.Sprintf("si-x%02d", i),
			Title:    strings.Repeat("very long directive title ", 20),
			Priority: 1,
		}
	}

	got := renderPinnedDirectives("silicon", many, nil)
	if len(got) > 900 {
		t.Errorf("directive block is %d bytes of a %d-byte slice; cap or shorten it", len(got), deliveredSliceBytes)
	}

	// No silent caps: the overflow has to be reported, or the block reads as
	// "these are the directives" while withholding fifteen of them.
	if !strings.Contains(got, "15 more NOT shown") {
		t.Errorf("overflow not reported — the cap is silent:\n%s", got)
	}
}

// TestPinnedDirectivesCapKeepsTheSharpest — a cap that drops by arrival order
// can hide a P0 behind five P3s, which makes the block worse than useless: it
// reads as "here are your directives" while withholding the one that binds
// hardest. The severe ones survive the cut; bd's order is preserved within a
// band.
func TestPinnedDirectivesCapKeepsTheSharpest(t *testing.T) {
	issues := []*beads.Issue{
		{ID: "si-low1", Title: "low", Priority: 3},
		{ID: "si-low2", Title: "low", Priority: 3},
		{ID: "si-low3", Title: "low", Priority: 3},
		{ID: "si-low4", Title: "low", Priority: 3},
		{ID: "si-low5", Title: "low", Priority: 3},
		{ID: "si-zero", Title: "the one that actually stops you", Priority: 0},
		{ID: "si-one", Title: "and the next one", Priority: 1},
	}

	got := renderPinnedDirectives("silicon", issues, nil)

	if !strings.Contains(got, "si-zero") {
		t.Errorf("P0 dropped by the cap — it arrived sixth:\n%s", got)
	}
	if !strings.Contains(got, "si-one") {
		t.Errorf("P1 dropped by the cap:\n%s", got)
	}
	if at, low := strings.Index(got, "si-zero"), strings.Index(got, "si-low1"); at > low {
		t.Errorf("P0 rendered below a P3 (byte %d vs %d):\n%s", at, low, got)
	}
	// Stable within a band: bd's order among the P3s is not reshuffled.
	if a, b := strings.Index(got, "si-low1"), strings.Index(got, "si-low2"); a > b {
		t.Errorf("same-priority order was reshuffled:\n%s", got)
	}
	// The count in the header is the true total, not the shown count.
	if !strings.Contains(got, "7 PINNED") {
		t.Errorf("header reports the shown count rather than the real total:\n%s", got)
	}
}

// TestRenderPinnedDirectivesDoesNotReorderCaller — the sort works on a copy.
func TestRenderPinnedDirectivesDoesNotReorderCaller(t *testing.T) {
	issues := []*beads.Issue{
		{ID: "si-b", Priority: 3},
		{ID: "si-a", Priority: 0},
	}
	_ = renderPinnedDirectives("silicon", issues, nil)

	if issues[0].ID != "si-b" || issues[1].ID != "si-a" {
		t.Errorf("caller's slice was reordered: %s, %s", issues[0].ID, issues[1].ID)
	}
}

// TestPinnedDirectivesEmptyAndErrorAreDistinct is the si-bbpz lesson applied to
// this block: a detector that renders the same thing whether or not it ran
// cannot detect anything. "None pinned" and "the query failed" must not both
// look like "you are unconstrained", and neither may be silence.
func TestPinnedDirectivesEmptyAndErrorAreDistinct(t *testing.T) {
	none := renderPinnedDirectives("silicon", nil, nil)
	failed := renderPinnedDirectives("silicon", nil, errors.New("dial tcp 127.0.0.1:3307: connection refused"))

	if strings.TrimSpace(none) == "" {
		t.Error("empty result renders as silence — indistinguishable from the check never running")
	}
	if strings.TrimSpace(failed) == "" {
		t.Error("failed query renders as silence")
	}
	if none == failed {
		t.Errorf("failed query is indistinguishable from none pinned:\n%s", none)
	}
	if !strings.Contains(failed, "connection refused") {
		t.Errorf("failure does not name its cause:\n%s", failed)
	}
	if !strings.Contains(failed, "bd list --status pinned") {
		t.Errorf("failure does not tell the reader how to check by hand:\n%s", failed)
	}
}

// TestTruncateRunesDoesNotSplitMultibyte — titles carry em-dashes and emoji.
func TestTruncateRunesDoesNotSplitMultibyte(t *testing.T) {
	got := truncateRunes(strings.Repeat("—", 50), 10)
	if !strings.HasSuffix(got, "…") {
		t.Errorf("truncation not marked: %q", got)
	}
	if strings.Count(got, "\uFFFD") > 0 {
		t.Errorf("truncation split a multibyte rune: %q", got)
	}
	if r := []rune(got); len(r) != 11 {
		t.Errorf("truncated to %d runes, want 10 plus the ellipsis", len(r))
	}
}
