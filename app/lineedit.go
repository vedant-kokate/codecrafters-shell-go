package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// rawUnavailable is set once stty fails (stdin is not a terminal, e.g. piped
// input), so later lines are read plainly without trying stty again.
var rawUnavailable bool

// readLine reads one line of input, with the trailing "\n". When stdin is a
// terminal it reads key by key so that <TAB> can complete commands; otherwise
// it falls back to reading a plain line.
func readLine(reader *bufio.Reader) (string, error) {
	restore, ok := enableRawMode()
	if !ok {
		return reader.ReadString('\n')
	}
	defer restore()

	var buf []rune
	lastWasTab := false // true when the previous key was also <TAB>
	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			return string(buf), err
		}
		secondTab := r == '\t' && lastWasTab
		lastWasTab = r == '\t' && !secondTab // a third <TAB> starts over
		switch {
		case r == '\n' || r == '\r':
			fmt.Print("\n")
			return string(buf) + "\n", nil
		case r == 4: // Ctrl-D
			if len(buf) == 0 {
				fmt.Print("\n")
				return "", io.EOF
			}
		case r == 127 || r == '\b': // Backspace
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				fmt.Print("\b \b")
			}
		case r == '\t':
			buf = complete(buf, secondTab)
		case r >= ' ':
			buf = append(buf, r)
			fmt.Print(string(r))
		}
	}
}

// complete handles <TAB>. If the line so far is the start of exactly one
// command's name (a builtin or a program in PATH), the rest of the name and
// a space are added and shown. If several names match and all of them start
// with more than was typed, that shared part is added (without a space).
// Otherwise, with several matches, the first <TAB> rings the terminal bell
// and the second lists them all, then shows the prompt and the line again.
// With no match, the bell rings.
func complete(buf []rune, secondTab bool) []rune {
	line := string(buf)
	var matches []string
	if !strings.ContainsAny(line, " \t") { // only the command name is completed
		matches = commandsWithPrefix(line)
	}

	if len(matches) > 1 {
		// Fill in as much as all the matches share, if that adds anything.
		if prefix := longestCommonPrefix(matches); len(prefix) > len(line) {
			suffix := prefix[len(line):]
			fmt.Print(suffix)
			return append(buf, []rune(suffix)...)
		}
	}
	if len(matches) > 1 && secondTab {
		fmt.Print("\n" + strings.Join(matches, "  ") + "\n$ " + line)
		return buf
	}
	if len(matches) != 1 {
		fmt.Print("\a")
		return buf
	}
	suffix := matches[0][len(line):] + " "
	fmt.Print(suffix)
	return append(buf, []rune(suffix)...)
}

// longestCommonPrefix returns the longest text that every name starts with.
func longestCommonPrefix(names []string) string {
	prefix := names[0]
	for _, name := range names[1:] {
		for !strings.HasPrefix(name, prefix) {
			prefix = prefix[:len(prefix)-1]
		}
	}
	return prefix
}

// commandsWithPrefix returns, sorted and without duplicates, the names of
// builtins and of executable files in PATH that start with prefix.
func commandsWithPrefix(prefix string) []string {
	seen := map[string]bool{}
	for name := range builtins {
		if strings.HasPrefix(name, prefix) {
			seen[name] = true
		}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue // missing or unreadable directory
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, prefix) && !seen[name] && isExecutable(filepath.Join(dir, name)) {
				seen[name] = true
			}
		}
	}

	matches := make([]string, 0, len(seen))
	for name := range seen {
		matches = append(matches, name)
	}
	sort.Strings(matches)
	return matches
}

// enableRawMode switches the terminal to deliver each key press immediately,
// without echoing it, and returns a function that restores the old settings.
// ok is false when stdin is not a terminal.
func enableRawMode() (restore func(), ok bool) {
	if rawUnavailable {
		return nil, false
	}
	saved, err := stty("-g")
	if err == nil {
		_, err = stty("-icanon", "-echo", "min", "1")
	}
	if err != nil {
		rawUnavailable = true
		return nil, false
	}
	return func() { stty(strings.TrimSpace(saved)) }, true
}

// stty runs the stty command on the shell's own terminal.
func stty(args ...string) (string, error) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	return string(out), err
}
