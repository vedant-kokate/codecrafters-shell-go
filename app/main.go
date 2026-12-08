package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

var builtins = map[string]bool{
	"echo": true,
	"exit": true,
	"type": true,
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
				} else {
					fmt.Println(name + ": not found")
				}
			}
		default:
			fmt.Println(command + ": command not found")
		}
	}
}
