package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

var builtins = map[string]bool{
	"cd":       true,
	"complete": true,
	"declare":  true,
	"echo":     true,
	"exit":     true,
	"history":  true,
	"jobs":     true,
	"pwd":      true,
	"type":     true,
}

// parseArgs splits a command line into arguments. Unquoted spaces and tabs
// separate arguments; text inside single or double quotes is taken literally
// (each kind of quote is ordinary text inside the other); quoted and unquoted
// pieces that touch are joined into one argument. Outside quotes, a backslash
// makes the next character literal and is itself dropped. Inside double
// quotes, a backslash escapes only " \ $ ` and newline, and is kept otherwise.
//
// $NAME and ${NAME} are replaced by the variable's value, outside quotes and
// inside double quotes (not inside single quotes). Outside quotes the value is
// split at spaces into separate arguments, and an unset or empty variable
// standing alone adds no argument at all; inside double quotes the value stays
// one piece of text.
func parseArgs(line string) []string {
	var args []string
	var current strings.Builder
	inArg := false     // true once the current argument has begun, even if empty ('')
	inSingle := false  // true between a pair of single quotes
	inDouble := false  // true between a pair of double quotes
	escaped := false   // true right after an unquoted backslash
	dqEscaped := false // true right after a backslash inside double quotes

	endArg := func() {
		if inArg {
			args = append(args, current.String())
			current.Reset()
			inArg = false
		}
	}
	isBlank := func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }

	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case escaped:
			escaped = false
			if r != '\n' && r != '\r' { // a backslash before the line's end adds nothing
				current.WriteRune(r)
				inArg = true
			}
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				current.WriteRune(r)
			}
		case inDouble && dqEscaped:
			dqEscaped = false
			switch r {
			case '"', '\\', '$', '`':
				current.WriteRune(r) // the backslash only escapes these
			case '\n':
				// backslash-newline is removed entirely
			default:
				current.WriteRune('\\') // otherwise the backslash stays
				current.WriteRune(r)
			}
		case inDouble:
			if r == '"' {
				inDouble = false
			} else if r == '\\' {
				dqEscaped = true
			} else if name, end, ok := variableAt(runes, i); r == '$' && ok {
				current.WriteString(lookupVar(name)) // kept as one piece
				i = end - 1
			} else {
				current.WriteRune(r)
			}
		case r == '\'':
			inSingle = true
			inArg = true
		case r == '"':
			inDouble = true
			inArg = true
		case r == '\\':
			escaped = true
		case isBlank(r):
			endArg()
		case r == '$':
			name, end, ok := variableAt(runes, i)
			if !ok {
				current.WriteRune(r) // a "$" not followed by a name is just a "$"
				inArg = true
				continue
			}
			for _, v := range lookupVar(name) { // spaces in the value split arguments
				if isBlank(v) {
					endArg()
				} else {
					current.WriteRune(v)
					inArg = true
				}
			}
			i = end - 1
		default:
			current.WriteRune(r)
			inArg = true
		}
	}
	endArg()
	return args
}

// variableAt looks for a variable reference starting at runes[i], which is
// "$": either $NAME or ${NAME}. It returns the name and the index just past
// the reference; ok is false when no valid name follows the "$".
func variableAt(runes []rune, i int) (name string, end int, ok bool) {
	if runes[i] != '$' || i+1 >= len(runes) {
		return "", 0, false
	}
	if runes[i+1] == '{' {
		for j := i + 2; j < len(runes); j++ {
			if runes[j] == '}' {
				name = string(runes[i+2 : j])
				return name, j + 1, isValidName(name)
			}
		}
		return "", 0, false // no closing "}"
	}
	j := i + 1
	for j < len(runes) && isNameChar(runes[j], j == i+1) {
		j++
	}
	if j == i+1 {
		return "", 0, false
	}
	return string(runes[i+1 : j]), j, true
}

// isNameChar reports whether r can appear in a variable name; a name's first
// character cannot be a digit.
func isNameChar(r rune, first bool) bool {
	if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
		return true
	}
	return !first && r >= '0' && r <= '9'
}

// lookupVar returns a variable's value: one set with declare, or else one
// from the environment (such as HOME). An unset variable gives "".
func lookupVar(name string) string {
	if value, ok := shellVars[name]; ok {
		return value
	}
	return os.Getenv(name)
}

// findExecutable searches the directories in PATH, in order, for an
// executable file called name and returns its full path.
func findExecutable(name string) (string, bool) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path := filepath.Join(dir, name)
		if isExecutable(path) {
			return path, true
		}
	}
	return "", false
}

// isExecutable reports whether path is a regular file with execute permission.
// A missing file, or a file in a missing directory, is simply not executable.
func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// runExternal runs the program at path and waits for it to finish.
// args[0] is passed as the program name, exactly as the user typed it.
func runExternal(path string, args []string, stdout, stderr io.Writer) {
	cmd := &exec.Cmd{
		Path:   path,
		Args:   args,
		Stdin:  os.Stdin,
		Stdout: stdout,
		Stderr: stderr,
	}
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			// The program could not be started at all.
			fmt.Fprintln(stderr, args[0]+": "+err.Error())
		}
		// A non-zero exit status is the program's own business.
	}
}

// redirects holds the files a command's output should go to; "" means the terminal.
type redirects struct {
	stdout       string // from "> file", "1> file", ">> file" or "1>> file"
	stderr       string // from "2> file" or "2>> file"
	stdoutAppend bool   // true for >> and 1>>: add to the file instead of emptying it
	stderrAppend bool   // true for 2>>
}

// extractRedirects removes every redirect operator and its file name from
// args, and returns the remaining args and the redirects found.
func extractRedirects(args []string) ([]string, redirects, error) {
	var rest []string
	var r redirects
	for i := 0; i < len(args); i++ {
		arg := args[i]
		var toStderr, appendMode bool
		switch arg {
		case ">", "1>":
		case ">>", "1>>":
			appendMode = true
		case "2>":
			toStderr = true
		case "2>>":
			toStderr, appendMode = true, true
		default:
			rest = append(rest, arg)
			continue
		}
		if i+1 >= len(args) {
			return nil, r, errors.New("syntax error: no file name after " + arg)
		}
		i++
		if toStderr {
			r.stderr, r.stderrAppend = args[i], appendMode
		} else {
			r.stdout, r.stdoutAppend = args[i], appendMode
		}
	}
	return rest, r, nil
}

// completers maps a command name to the completer script registered for it
// with "complete -C script name".
var completers = map[string]string{}

// runComplete implements the complete builtin:
//
//	complete -C script name...  registers script as the completer for each name
//	complete -p name...         prints how each name's completion is registered
//	complete -r name...         removes each name's completer (silently, even if none)
func runComplete(args []string, stdout, stderr io.Writer) {
	printMode := false
	removeMode := false
	script := ""
	var names []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-p":
			printMode = true
		case "-r":
			removeMode = true
		case "-C":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "complete: -C: option requires an argument")
				return
			}
			i++
			script = args[i]
		default:
			names = append(names, args[i])
		}
	}

	if removeMode {
		for _, name := range names {
			delete(completers, name)
		}
		return
	}
	if printMode {
		for _, name := range names {
			if s, ok := completers[name]; ok {
				fmt.Fprintf(stdout, "complete -C '%s' %s\n", s, name)
			} else {
				fmt.Fprintln(stderr, "complete: "+name+": no completion specification")
			}
		}
		return
	}
	if script != "" {
		for _, name := range names {
			completers[name] = script
		}
	}
}

// history holds every non-blank line the user has entered, oldest first.
var history []string

// historySaved counts the history entries already written to a file by
// "history -a" or "history -w", so that -a adds only newer ones.
var historySaved int

// printHistory implements the history builtin:
//
//	history          lists the entered lines, numbered from 1, in bash's format
//	history n        lists only the last n
//	history -r file  adds the file's lines (blank ones skipped) to the history
//	history -w file  writes the whole history to the file, one line each
//	history -a file  adds the lines entered since the last -a or -w to the file
func printHistory(args []string, stdout, stderr io.Writer) {
	if len(args) > 0 && (args[0] == "-r" || args[0] == "-w" || args[0] == "-a") {
		if len(args) < 2 {
			fmt.Fprintln(stderr, "history: "+args[0]+": file name required")
			return
		}
		var err error
		switch args[0] {
		case "-r":
			err = readHistoryFile(args[1])
		case "-w":
			err = writeHistoryFile(args[1], history, os.O_TRUNC)
			historySaved = len(history)
		case "-a":
			err = writeHistoryFile(args[1], history[min(historySaved, len(history)):], os.O_APPEND)
			historySaved = len(history)
		}
		if err != nil {
			fmt.Fprintln(stderr, "history: "+args[1]+": "+err.Error())
		}
		return
	}

	start := 0
	if len(args) > 0 {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 0 {
			fmt.Fprintln(stderr, "history: "+args[0]+": numeric argument required")
			return
		}
		start = max(len(history)-n, 0)
	}
	for i := start; i < len(history); i++ {
		fmt.Fprintf(stdout, "%5d  %s\n", i+1, history[i])
	}
}

// readHistoryFile adds each non-blank line of the file to the history.
func readHistoryFile(name string) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) != "" {
			history = append(history, line)
		}
	}
	return nil
}

// writeHistoryFile writes lines to the file, each followed by a newline,
// creating the file if needed. mode is os.O_TRUNC to replace the file's
// contents or os.O_APPEND to add to them.
func writeHistoryFile(name string, lines []string, mode int) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|mode, 0o644)
	if err != nil {
		return err
	}
	for _, line := range lines {
		fmt.Fprintln(f, line)
	}
	return f.Close()
}

// saveHistoryOnExit writes the whole history (including what was loaded at
// startup) to $HISTFILE, if it is set, as bash does when the shell exits.
func saveHistoryOnExit() {
	name := os.Getenv("HISTFILE")
	if name == "" {
		return
	}
	if err := writeHistoryFile(name, history, os.O_TRUNC); err != nil {
		fmt.Fprintln(os.Stderr, "history: "+name+": "+err.Error())
	}
}

// shellVars holds the variables set with declare.
var shellVars = map[string]string{}

// runDeclare implements the declare builtin:
//
//	declare name=value...  sets each variable ("declare name" sets it to "")
//	declare -p name...     prints each variable as declare -- name="value"
func runDeclare(args []string, stdout, stderr io.Writer) {
	if len(args) > 0 && args[0] == "-p" {
		for _, name := range args[1:] {
			value, ok := shellVars[name]
			if !ok {
				fmt.Fprintln(stderr, "declare: "+name+": not found")
				continue
			}
			// Inside double quotes, " \ $ and ` need a backslash, as bash prints them.
			escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(value)
			fmt.Fprintf(stdout, "declare -- %s=\"%s\"\n", name, escaped)
		}
		return
	}
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		if !isValidName(name) {
			fmt.Fprintln(stderr, "declare: `"+arg+"': not a valid identifier")
			continue
		}
		shellVars[name] = value
	}
}

// isValidName reports whether name can be a variable name: letters, digits
// and underscores, not starting with a digit.
func isValidName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if !isNameChar(r, i == 0) {
			return false
		}
	}
	return true
}

// runCommand runs one command, sending its standard output to stdout and
// its error messages to stderr.
func runCommand(fields []string, stdout, stderr io.Writer) {
	command := fields[0]
	switch command {
	case "exit":
		code := 0
		if len(fields) > 1 {
			if n, err := strconv.Atoi(fields[1]); err == nil {
				code = n
			}
		}
		saveHistoryOnExit()
		os.Exit(code)
	case "complete":
		runComplete(fields[1:], stdout, stderr)
	case "declare":
		runDeclare(fields[1:], stdout, stderr)
	case "echo":
		fmt.Fprintln(stdout, strings.Join(fields[1:], " "))
	case "cd":
		dir := "~"
		if len(fields) > 1 {
			dir = fields[1]
		}
		target := dir
		if dir == "~" {
			target = os.Getenv("HOME")
		} else if strings.HasPrefix(dir, "~/") {
			target = filepath.Join(os.Getenv("HOME"), dir[2:])
		}
		if err := os.Chdir(target); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintln(stderr, "cd: "+dir+": No such file or directory")
			} else {
				fmt.Fprintln(stderr, "cd: "+dir+": "+err.Error())
			}
		}
	case "history":
		printHistory(fields[1:], stdout, stderr)
	case "jobs":
		reapJobs(stdout, true)
	case "pwd":
		dir, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(stderr, "pwd: "+err.Error())
			return
		}
		fmt.Fprintln(stdout, dir)
	case "type":
		for _, name := range fields[1:] {
			if builtins[name] {
				fmt.Fprintln(stdout, name+" is a shell builtin")
			} else if path, ok := findExecutable(name); ok {
				fmt.Fprintln(stdout, name+" is "+path)
			} else {
				fmt.Fprintln(stderr, name+": not found")
			}
		}
	default:
		path, ok := findExecutable(command)
		if !ok {
			fmt.Fprintln(stderr, command+": command not found")
			return
		}
		runExternal(path, fields, stdout, stderr)
	}
}

func main() {
	reader := bufio.NewReader(os.Stdin)

	// Start with the history saved in $HISTFILE, if it is set and readable.
	if name := os.Getenv("HISTFILE"); name != "" {
		if readHistoryFile(name) == nil {
			historySaved = len(history) // already in the file, so -a skips them
		}
	}

	for {
		reapJobs(os.Stdout, false) // report background jobs that finished since the last prompt
		fmt.Print("$ ")

		input, err := readLine(reader)
		if err != nil && input == "" {
			saveHistoryOnExit() // end of input (Ctrl-D) also exits the shell
			return
		}
		if line := strings.TrimRight(input, "\r\n"); strings.TrimSpace(line) != "" {
			history = append(history, line)
		}

		fields, redir, err := extractRedirects(parseArgs(input))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		background := false // a final "&" runs the command without waiting for it
		if n := len(fields); n > 0 && fields[n-1] == "&" {
			background = true
			fields = fields[:n-1]
		}
		if len(fields) == 0 {
			continue
		}

		stdout, closeOut, ok := openOutput(redir.stdout, redir.stdoutAppend, os.Stdout)
		if !ok {
			continue
		}
		stderr, closeErr, ok := openOutput(redir.stderr, redir.stderrAppend, os.Stderr)
		if !ok {
			closeOut()
			continue
		}
		closeFiles := func() {
			closeOut()
			closeErr()
		}
		stages, err := splitPipeline(fields)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			closeFiles()
			continue
		}
		switch {
		case len(stages) > 1:
			runPipeline(stages, stdout, stderr) // "&" is not supported for pipelines yet
		case background:
			startJob(fields, stdout, stderr, closeFiles)
			continue // the job closes the files when it finishes
		default:
			runCommand(fields, stdout, stderr)
		}
		closeFiles()
	}
}

// openOutput returns the writer a command should use: the terminal stream
// when name is "", otherwise the file name, created if missing and then
// either emptied or, with appendMode, added to at the end. The returned
// function closes the file. ok is false if the file could not be opened.
func openOutput(name string, appendMode bool, terminal *os.File) (io.Writer, func(), bool) {
	if name == "" {
		return terminal, func() {}, true
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if appendMode {
		flags = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	}
	f, err := os.OpenFile(name, flags, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, name+": "+err.Error())
		return nil, nil, false
	}
	return f, func() { f.Close() }, true
}
