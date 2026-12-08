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
	"cd":   true,
	"echo": true,
	"exit": true,
	"pwd":  true,
	"type": true,
}

// parseArgs splits a command line into arguments. Unquoted spaces and tabs
// separate arguments; text inside single or double quotes is taken literally
// (each kind of quote is ordinary text inside the other); quoted and unquoted
// pieces that touch are joined into one argument. Outside quotes, a backslash
// makes the next character literal and is itself dropped. Inside double
// quotes, a backslash escapes only " \ $ ` and newline, and is kept otherwise.
func parseArgs(line string) []string {
	var args []string
	var current strings.Builder
	inArg := false     // true once the current argument has begun, even if empty ('')
	inSingle := false  // true between a pair of single quotes
	inDouble := false  // true between a pair of double quotes
	escaped := false   // true right after an unquoted backslash
	dqEscaped := false // true right after a backslash inside double quotes

	for _, r := range line {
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
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inArg {
				args = append(args, current.String())
				current.Reset()
				inArg = false
			}
		default:
			current.WriteRune(r)
			inArg = true
		}
	}
	if inArg {
		args = append(args, current.String())
	}
	return args
}

// findExecutable searches the directories in PATH, in order, for an
// executable file called name and returns its full path.
func findExecutable(name string) (string, bool) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			continue // missing file or missing directory
		}
		if info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return path, true
		}
	}
	return "", false
}

// runExternal runs the program at path and waits for it to finish.
// args[0] is passed as the program name, exactly as the user typed it.
func runExternal(path string, args []string, stdout io.Writer) {
	cmd := &exec.Cmd{
		Path:   path,
		Args:   args,
		Stdin:  os.Stdin,
		Stdout: stdout,
		Stderr: os.Stderr,
	}
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			// The program could not be started at all.
			fmt.Fprintln(os.Stderr, args[0]+": "+err.Error())
		}
		// A non-zero exit status is the program's own business.
	}
}

// extractRedirect removes a "> file" or "1> file" from args and returns the
// remaining args and the file name ("" when there is no redirect).
func extractRedirect(args []string) ([]string, string, error) {
	for i, arg := range args {
		if arg != ">" && arg != "1>" {
			continue
		}
		if i+1 >= len(args) {
			return nil, "", errors.New("syntax error: no file name after " + arg)
		}
		rest := append(append([]string{}, args[:i]...), args[i+2:]...)
		return rest, args[i+1], nil
	}
	return args, "", nil
}

// runCommand runs one command, sending its standard output to stdout.
// Error messages always go to the terminal (os.Stderr).
func runCommand(fields []string, stdout io.Writer) {
	command := fields[0]
	switch command {
	case "exit":
		code := 0
		if len(fields) > 1 {
			if n, err := strconv.Atoi(fields[1]); err == nil {
				code = n
			}
		}
		os.Exit(code)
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
				fmt.Fprintln(os.Stderr, "cd: "+dir+": No such file or directory")
			} else {
				fmt.Fprintln(os.Stderr, "cd: "+dir+": "+err.Error())
			}
		}
	case "pwd":
		dir, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(os.Stderr, "pwd: "+err.Error())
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
				fmt.Fprintln(os.Stderr, name+": not found")
			}
		}
	default:
		path, ok := findExecutable(command)
		if !ok {
			fmt.Fprintln(os.Stderr, command+": command not found")
			return
		}
		runExternal(path, fields, stdout)
	}
}

func main() {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Print("$ ")

		input, err := reader.ReadString('\n')
		if err != nil && input == "" {
			return
		}

		fields, outFile, err := extractRedirect(parseArgs(input))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		if len(fields) == 0 {
			continue
		}

		if outFile == "" {
			runCommand(fields, os.Stdout)
			continue
		}

		// Create the file, or empty it if it already exists.
		f, err := os.Create(outFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, outFile+": "+err.Error())
			continue
		}
		runCommand(fields, f)
		f.Close()
	}
}
