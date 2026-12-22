package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// commands are all there are, read from main.go, so a new one isn't missed.
func commands(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	var cmds []string
	for _, m := range regexp.MustCompile(`"([a-z]+)": +a\.cmd[A-Z]`).FindAllStringSubmatch(string(src), -1) {
		cmds = append(cmds, m[1])
	}
	if len(cmds) < 20 {
		t.Fatalf("only found %v", cmds)
	}
	return append(cmds, "version", "help")
}

// Every command there is has its line in the help, once, the operator's
// first; the README's list has them too (H50).
func TestH50HelpPutsTheOperatorFirst(t *testing.T) {
	t.Parallel()
	you, agents, ok := strings.Cut(usage, "\nFor agents:\n")
	if !ok || !strings.HasPrefix(you, "usage: handoff [command] [flags]\n\nFor you, the operator:\n\n  (none) ") {
		t.Fatalf("the help:\n%s", usage)
	}
	cmds := commands(t)
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(readme), "\n## Commands\n")
	operators := []string{"decide", "fyi", "away", "back", "log", "show", "init", "roles", "settings", "repair", "version", "help"}
	for _, c := range cmds {
		line := regexp.MustCompile(`(?m)^  ` + c + `( |$)`)
		yours, theirs := len(line.FindAllString(you, -1)), len(line.FindAllString(agents, -1))
		if want := slices.Contains(operators, c); yours+theirs != 1 || (yours == 1) != want {
			t.Errorf("%s: %d lines for the operator, %d for agents; the operator's: %v", c, yours, theirs, want)
		}
		if c != "hook" && !regexp.MustCompile("`(handoff )?"+c+"[ `]").MatchString(list) {
			t.Errorf("the README's list lacks %s", c)
		}
	}
}

func TestH50HelpAskedForGoesToStdout(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	asks := [][]string{{"help"}, {"-h"}, {"-help"}, {"--help"}, {"post", "--item", "W1", "--help"}}
	for _, c := range commands(t) {
		asks = append(asks, []string{c, "-h"}, []string{c, "-help"}, []string{c, "--help"})
	}
	for _, args := range asks {
		if res := r.h(t, "", args...); res.code != 0 || res.out != usage || res.err != "" {
			t.Errorf("%v: exit %d, %d bytes on stdout, stderr %q", args, res.code, len(res.out), res.err)
		}
	}
	// A command there isn't is a mistake, with a help flag or not (the
	// reviewer, #1108).
	for _, args := range [][]string{{"nonsense"}, {"nonsense", "--help"}, {"decied", "-h"}, {"decied", "-help"}} {
		if res := r.h(t, "", args...); res.code != 2 || res.out != "" || res.err != fmt.Sprintf("handoff: unknown command %q\n\n%s", args[0], usage) {
			t.Errorf("%v: exit %d, stdout %q, stderr %.80q", args, res.code, res.out, res.err)
		}
	}
	// So is a help flag with more after it, to a command that takes a message
	// or nothing: it is refused, not taken as asking for help (reviewer-2, #1109).
	for _, args := range [][]string{{"fyi", "-h", "is a flag"}, {"away", "--help", "please"}, {"back", "--help", "extra"}} {
		if res := r.h(t, "", args...); res.code != 2 || res.out != "" || !strings.HasPrefix(res.err, "handoff "+args[0]+": ") {
			t.Errorf("%v: exit %d, stdout %.80q, stderr %.80q", args, res.code, res.out, res.err)
		}
	}
}
