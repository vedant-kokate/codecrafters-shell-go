package main

import (
	"bufio"
	"errors"
	"fmt"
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
func runExternal(path string, args []string) {
	cmd := &exec.Cmd{
		Path:   path,
		Args:   args,
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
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

func main() {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Print("$ ")

		input, err := reader.ReadString('\n')
		if err != nil && input == "" {
			return
		}

		fields := strings.Fields(input)
		if len(fields) == 0 {
			continue
		}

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
			fmt.Println(strings.Join(fields[1:], " "))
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
				continue
			}
			fmt.Println(dir)
		case "type":
			for _, name := range fields[1:] {
				if builtins[name] {
					fmt.Println(name + " is a shell builtin")
				} else if path, ok := findExecutable(name); ok {
					fmt.Println(name + " is " + path)
				} else {
					fmt.Println(name + ": not found")
				}
			}
		default:
			path, ok := findExecutable(command)
			if !ok {
				fmt.Println(command + ": command not found")
				continue
			}
			runExternal(path, fields)
		}
	}
}
