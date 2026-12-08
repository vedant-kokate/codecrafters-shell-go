package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Print("$ ")

		input, err := reader.ReadString('\n')
		if err != nil && input == "" {
			return
		}

		command := strings.TrimSpace(input)
		if command == "" {
			continue
		}

		fmt.Println(command + ": command not found")
	}
}
