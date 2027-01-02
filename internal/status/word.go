package status

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/dre4success/handoff/internal/record"
)

// FromOperator lists what the operator sent role that it hasn't been given
// yet, oldest first: entries addressed to it past its cursor, by the rule a
// listener gives them by, so an fyi that names a session goes only to that
// one, or to one that went on from it (rows 93, 125). It doesn't move the
// cursor: the listener still brings each one.
func (s *Status) FromOperator(role string, cursor int64, session string, was []string) []record.Entry {
	var out []record.Entry
	for _, a := range s.addressed[role] {
		if a.id <= cursor || a.entry.From != Operator ||
			a.kind == "fyi" && a.session != "" && a.session != session && !slices.Contains(was, a.session) {
			continue
		}
		out = append(out, *a.entry)
	}
	return out
}

// wholeLimit is the longest fyi delivered whole, in characters. The longest
// in the project the field notes come from was 1,436.
const wholeLimit = 2000

// Given is an entry as a listener gives it, and whether that is all of what
// it says. An fyi is given whole, so that acting on it takes no show: on its
// line when it is one line, else under it, indented, so no line of it can
// pass for an entry. One over wholeLimit is cut to its start, on one line
// ending in "…", however its own lines fall: an fyi never looks whole when it
// isn't (the reviewer, #1012). Any other entry is its Summary.
func Given(e record.Entry) (text string, whole bool) {
	if e.Kind != "fyi" {
		return Summary(e), !partly(e)
	}
	body := strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(e.Body))
	re := ""
	if e.Re != 0 {
		re = fmt.Sprintf(" (re #%d)", e.Re)
	}
	head := fmt.Sprintf("#%d fyi %s %s → %s", e.ID, orDash(e.Item), e.From, e.To)
	if r := []rune(body); len(r) > wholeLimit {
		return head + ": " + OneLine(string(r[:79])) + "…" + re, false
	}
	if !strings.Contains(body, "\n") {
		return head + ": " + OneLine(body) + re, true
	}
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		if l = strings.TrimRightFunc(OneLine(l), unicode.IsSpace); l != "" {
			l = "    " + l
		}
		lines[i] = l
	}
	return head + re + ":\n" + strings.Join(lines, "\n"), true
}

// Glimpse is an entry's Summary on one line, marked "[…]" when that leaves
// out some of what it says.
func Glimpse(e record.Entry) string {
	line := OneLine(Summary(e))
	if partly(e) {
		line += " […]"
	}
	return line
}

// partly says whether an entry's Summary leaves out some of what it says: a
// body under a title, or beside a verdict or a decision, or past its first
// 80 characters.
func partly(e record.Entry) bool {
	body := strings.TrimSpace(e.Body)
	switch e.Kind {
	case "note", "summary", "fyi", "withdraw":
		if e.Kind != "withdraw" && firstLine(e.Title) != "" {
			return body != "" || firstLine(e.Title) != strings.TrimSpace(e.Title)
		}
		return firstLine(body) != body
	}
	return body != ""
}

// OneLine keeps l on one line, with a space for each character that doesn't
// print. handoff writes no line break in a title, but a damaged or edited
// entry can hold one, and what came after it would show with no mark (the
// reviewer, #1000).
func OneLine(l string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, l)
}
