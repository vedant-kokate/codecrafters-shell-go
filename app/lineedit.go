package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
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
	lastWasTab := false     // true when the previous key was also <TAB>
	histPos := len(history) // which history entry is shown; len(history) means the line being typed
	var draft []rune        // the line being typed, kept while browsing history
	showLine := func(line []rune) {
		buf = append([]rune(nil), line...)
		fmt.Print("\r\x1b[K$ " + string(buf)) // back to the line start, clear it, redraw
	}
	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			return string(buf), err
		}
		secondTab := r == '\t' && lastWasTab // the second <TAB> in a row, or later
		lastWasTab = r == '\t'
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
		case r == 0x1b: // Escape: the start of a key sequence such as an arrow key
			switch readEscapeSequence(reader) {
			case 'A': // Up: show the previous history entry
				if histPos > 0 {
					if histPos == len(history) {
						draft = buf
					}
					histPos--
					showLine([]rune(history[histPos]))
				}
			case 'B': // Down: show the next entry, or the line being typed after the last
				if histPos < len(history) {
					histPos++
					if histPos == len(history) {
						showLine(draft)
					} else {
						showLine([]rune(history[histPos]))
					}
				}
			}
		case r >= ' ':
			buf = append(buf, r)
			fmt.Print(string(r))
		}
	}
}

// readEscapeSequence reads the rest of a key sequence that began with Escape
// and returns its final character: 'A' for Up and 'B' for Down, for example
// (sent as ESC [ A or ESC O A). It returns 0 for a lone Escape or anything else.
func readEscapeSequence(reader *bufio.Reader) rune {
	r, _, err := reader.ReadRune()
	if err != nil || (r != '[' && r != 'O') {
		return 0
	}
	for {
		r, _, err = reader.ReadRune()
		if err != nil {
			return 0
		}
		if r >= 0x40 && r <= 0x7e { // the final character ends the sequence
			return r
		}
		// Digits and ';' are parameters, as in ESC [ 3 ~ (Delete): keep reading.
	}
}

// complete handles <TAB> for the word being typed (the text after the last
// space). The first word is completed as a command name (a builtin or a
// program in PATH). Later words use the completer script registered for the
// command with "complete -C", if there is one, and are otherwise completed as
// file names.
//
// With exactly one match, the rest of it is added, followed by a space (or by
// "/" for a directory). If several names match and all of them start with
// more than was typed, that shared part is added. Otherwise, with several
// matches, the first <TAB> rings the terminal bell and each further <TAB>
// lists them all (directories with a trailing "/"), then shows the prompt and
// the line again. With no match, the bell rings.
func complete(buf []rune, secondTab bool) []rune {
	line := string(buf)
	start := strings.LastIndexAny(line, " \t") + 1
	word := line[start:]
	isCommand := start == 0
	isFile := false // true when matches are paths, which get "/" for directories

	var matches []string
	if isCommand {
		matches = commandsWithPrefix(word)
	} else if script, ok := completers[strings.Fields(line)[0]]; ok {
		matches = runCompleter(script, line, word)
	} else {
		matches = filesWithPrefix(word)
		isFile = true
	}

	if len(matches) > 1 {
		// Fill in as much as all the matches share, if that adds anything.
		if prefix := longestCommonPrefix(matches); len(prefix) > len(word) {
			suffix := prefix[len(word):]
			fmt.Print(suffix)
			return append(buf, []rune(suffix)...)
		}
	}
	if len(matches) > 1 && secondTab {
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m
			if isFile {
				names[i] = m[strings.LastIndex(m, "/")+1:] // list names without their folder
				if isDir(m) {
					names[i] += "/"
				}
			}
		}
		fmt.Print("\n" + strings.Join(names, "  ") + "\n$ " + line)
		return buf
	}
	if len(matches) != 1 {
		fmt.Print("\a")
		return buf
	}

	suffix := matches[0][len(word):] + " "
	if isFile && isDir(matches[0]) {
		suffix = matches[0][len(word):] + "/"
	}
	fmt.Print(suffix)
	return append(buf, []rune(suffix)...)
}

// runCompleter runs a completer script registered with "complete -C" and
// returns the lines it prints that start with word, sorted and without
// duplicates. Like bash, it passes the command name, the word being completed
// and the word before it as arguments, and the whole line in COMP_LINE and
// the cursor position in COMP_POINT.
func runCompleter(script, line, word string) []string {
	words := strings.Fields(line)
	prev := words[len(words)-1]
	if word != "" && len(words) > 1 {
		prev = words[len(words)-2] // the last field is the word being completed
	}

	cmd := exec.Command(script, words[0], word, prev)
	cmd.Env = append(os.Environ(), "COMP_LINE="+line, "COMP_POINT="+strconv.Itoa(len(line)))
	out, err := cmd.Output() // waits for the script to finish
	if err != nil && len(out) == 0 {
		return nil
	}

	seen := map[string]bool{}
	var matches []string
	for _, candidate := range strings.Split(string(out), "\n") {
		candidate = strings.TrimRight(candidate, "\r")
		if candidate != "" && strings.HasPrefix(candidate, word) && !seen[candidate] {
			seen[candidate] = true
			matches = append(matches, candidate)
		}
	}
	sort.Strings(matches)
	return matches
}

// isDir reports whether path is a directory (following symbolic links).
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// filesWithPrefix returns, sorted, the paths of files and directories that
// start with word. A word containing "/" is looked up in that folder (for
// example "src/ma" searches src/ for names starting with "ma"); otherwise the
// current directory is searched. Hidden names are only offered when the word's
// last part itself starts with ".".
func filesWithPrefix(word string) []string {
	dir, base := "", word
	if i := strings.LastIndex(word, "/"); i >= 0 {
		dir, base = word[:i+1], word[i+1:]
	}
	readDir := dir
	if readDir == "" {
		readDir = "."
	}
	entries, err := os.ReadDir(readDir)
	if err != nil {
		return nil
	}

	var matches []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		if strings.HasPrefix(name, base) {
			matches = append(matches, dir+name)
		}
	}
	return matches // os.ReadDir already returns names in sorted order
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
