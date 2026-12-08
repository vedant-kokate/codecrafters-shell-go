package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			return string(buf), err
		}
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
			buf = complete(buf)
		case r >= ' ':
			buf = append(buf, r)
			fmt.Print(string(r))
		}
	}
}

// complete handles <TAB>. If the line so far is the start of exactly one
// builtin's name, the rest of the name and a space are added and shown;
// otherwise the terminal bell rings and the line is unchanged.
func complete(buf []rune) []rune {
	line := string(buf)
	var matches []string
	if !strings.ContainsAny(line, " \t") { // only the command name is completed
		for name := range builtins {
			if strings.HasPrefix(name, line) {
				matches = append(matches, name)
			}
		}
	}
	sort.Strings(matches)

	if len(matches) != 1 {
		fmt.Print("\a")
		return buf
	}
	suffix := matches[0][len(line):] + " "
	fmt.Print(suffix)
	return append(buf, []rune(suffix)...)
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
