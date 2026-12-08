package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var builtins = map[string]bool{
	"echo": true,
	"exit": true,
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
			fmt.Println(command + ": command not found")
		}
	}
}
