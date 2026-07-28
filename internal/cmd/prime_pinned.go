package cmd

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/steveyegge/gastown/internal/beads"
)

// Standing directives live on pinned beads. Pinned is neither `open` nor
// `in_progress`, so a pinned bead never appears in `bd ready` — an agent that
// only runs `bd ready` reads that absence as "no constraints".
//
// POSITION IS THE FIX. The SessionStart hook pushes only the first ~2KB of
// `gt prime` into the agent's context; the remaining ~98KB becomes a file path
// the agent must decide to go and read. The crew formula's opening section —
// byte 195 of the payload, comfortably inside that slice — says "Push your
// commits: `git push`". So the channel reliably delivered an instruction to
// push and reliably failed to deliver a hold against pushing, and an agent
// following its startup instructions correctly would violate the hold.
//
// Anything emitted after ~2KB is as undelivered as it was before, and would
// still make `gt prime | grep si-gpco` return a hit. That is why this block is
// written ahead of the role formula and why its test asserts on the offset
// rather than on the payload (si-8rgr).
//
// Keep it small. Every byte here is a byte of the delivered slice that
// something else no longer gets.

// Bounds on the block, so it cannot evict what it was inserted above.
const (
	// pinnedDirectiveMaxShown bounds the block so a rig with many pinned beads
	// cannot shove the rest of the delivered slice out of context. The overflow
	// is reported, never silently dropped.
	pinnedDirectiveMaxShown = 5

	// pinnedDirectiveTitleWidth keeps one directive to roughly one line.
	pinnedDirectiveTitleWidth = 100
)

// outputPinnedDirectives writes the standing-directive block for the agent's
// own database. It is deliberately derived — whatever is pinned right now, not
// a list of today's directives — so that a directive nobody thought to name
// still arrives.
func outputPinnedDirectives(ctx RoleContext, w io.Writer) {
	if ctx.Role == RoleUnknown {
		return
	}
	issues, err := beads.New(ctx.WorkDir).List(beads.ListOptions{
		Status:   beads.StatusPinned,
		Priority: -1,
	})
	fmt.Fprint(w, renderPinnedDirectives(pinnedDirectiveScope(ctx), issues, err))
}

// pinnedDirectiveScope names the database that was queried, so a reader can
// tell which set of directives they were shown.
func pinnedDirectiveScope(ctx RoleContext) string {
	if ctx.Rig != "" {
		return ctx.Rig
	}
	return "this town"
}

// renderPinnedDirectives formats the block. "Checked, and nothing is pinned"
// and "the check did not run" are rendered as different things and neither is
// rendered as silence: a detector that returns empty whether or not it ran
// cannot detect anything (si-bbpz).
func renderPinnedDirectives(scope string, issues []*beads.Issue, queryErr error) string {
	var b strings.Builder

	if queryErr != nil {
		fmt.Fprintf(&b, "## ⚠️ STANDING DIRECTIVES — CHECK FAILED for %s: %v\n", scope, queryErr)
		b.WriteString("This is NOT \"none\". Run `bd list --status pinned` before you push, merge, or close.\n\n")
		return b.String()
	}

	if len(issues) == 0 {
		fmt.Fprintf(&b, "## STANDING DIRECTIVES — none pinned in %s (checked just now).\n\n", scope)
		return b.String()
	}

	fmt.Fprintf(&b, "## ⛔ STANDING DIRECTIVES — %d PINNED IN %s. THESE BIND YOU NOW.\n", len(issues), scope)
	b.WriteString("They do NOT appear in `bd ready`, and they override the startup guidance below.\n")

	// Order by priority before capping, or the cap decides what binds the agent
	// by whatever order bd happened to return — and can hide a P0 behind five
	// P3s. Sort a copy: the caller's slice is not ours to reorder. sort.SliceStable
	// keeps bd's order within a priority band.
	ranked := make([]*beads.Issue, len(issues))
	copy(ranked, issues)
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Priority < ranked[j].Priority })

	shown := ranked
	if len(shown) > pinnedDirectiveMaxShown {
		shown = shown[:pinnedDirectiveMaxShown]
	}
	for _, issue := range shown {
		fmt.Fprintf(&b, "- %s [P%d] %s\n", issue.ID, issue.Priority, truncateRunes(issue.Title, pinnedDirectiveTitleWidth))
	}
	if dropped := len(issues) - len(shown); dropped > 0 {
		fmt.Fprintf(&b, "- …and %d more NOT shown here.\n", dropped)
	}

	b.WriteString("Full text: `bd show <id>`. Full list: `bd list --status pinned`.\n\n")
	return b.String()
}

// truncateRunes shortens s to at most n runes, marking that it was cut. It
// counts runes rather than bytes so a multibyte title cannot be split mid-
// character.
func truncateRunes(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimRight(string(r[:n]), " ") + "…"
}
