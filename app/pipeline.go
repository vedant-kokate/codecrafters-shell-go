package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// splitPipeline splits a command's fields at each "|" into the commands of a
// pipeline. A command with no "|" comes back as a single stage.
func splitPipeline(fields []string) ([][]string, error) {
	var stages [][]string
	var current []string
	for _, field := range fields {
		if field != "|" {
			current = append(current, field)
			continue
		}
		if len(current) == 0 {
			return nil, errors.New("syntax error near unexpected token `|'")
		}
		stages = append(stages, current)
		current = nil
	}
	if len(current) == 0 {
		return nil, errors.New("syntax error near unexpected token `|'")
	}
	return append(stages, current), nil
}

// runPipeline runs the commands of a pipeline at the same time, each one's
// standard output connected to the next one's standard input. The first reads
// from the terminal, the last writes to stdout, and all write errors to
// stderr. Builtins can be part of a pipeline; they ignore their input.
//
// The shell returns once the last command has finished. Any earlier command
// still running then can no longer be read from, so it is sent SIGPIPE, the
// signal it would get on its next write anyway. Without that, a command like
// "tail -f file | head -n 5" could keep the shell waiting after head is done.
func runPipeline(stages [][]string, stdout, stderr io.Writer) {
	var earlierCmds []*exec.Cmd         // external commands before the last
	var earlierBuiltins []chan struct{} // closed when a builtin stage finishes
	var lastCmd *exec.Cmd               // set if the last command is external
	var lastBuiltin chan struct{}       // set if the last command is a builtin
	var input *os.File                  // read end of the previous pipe; nil for the terminal

	for i, args := range stages {
		isLast := i == len(stages)-1

		// Where this command writes: a new pipe to the next command, or stdout.
		var output io.Writer = stdout
		var nextInput, pipeWriter *os.File
		if !isLast {
			r, w, err := os.Pipe()
			if err != nil {
				fmt.Fprintln(stderr, "pipe: "+err.Error())
				break
			}
			nextInput, pipeWriter, output = r, w, w
		}

		switch {
		case builtins[args[0]]:
			done := make(chan struct{})
			go func(args []string, output io.Writer, pipeWriter *os.File) {
				runCommand(args, output, stderr)
				if pipeWriter != nil {
					pipeWriter.Close() // tells the next command there is no more input
				}
				close(done)
			}(args, output, pipeWriter)
			if isLast {
				lastBuiltin = done
			} else {
				earlierBuiltins = append(earlierBuiltins, done)
			}
			pipeWriter = nil // the goroutine closes it

		default:
			path, ok := findExecutable(args[0])
			if !ok {
				fmt.Fprintln(stderr, args[0]+": command not found")
				break
			}
			cmd := &exec.Cmd{Path: path, Args: args, Stdin: os.Stdin, Stdout: output, Stderr: stderr}
			if input != nil {
				cmd.Stdin = input
			}
			if err := cmd.Start(); err != nil {
				fmt.Fprintln(stderr, args[0]+": "+err.Error())
				break
			}
			if isLast {
				lastCmd = cmd
			} else {
				earlierCmds = append(earlierCmds, cmd)
			}
		}

		// The shell keeps no copies of pipe ends a child now holds. This is
		// what lets a reader see the end of its input, and a writer get SIGPIPE
		// when its reader has gone.
		if input != nil {
			input.Close()
		}
		if pipeWriter != nil {
			pipeWriter.Close()
		}
		input = nextInput
	}
	if input != nil {
		input.Close() // left over if setting up a later stage failed
	}

	if lastCmd != nil {
		lastCmd.Wait()
	}
	if lastBuiltin != nil {
		<-lastBuiltin
	}
	for _, cmd := range earlierCmds {
		cmd.Process.Signal(syscall.SIGPIPE) // harmless if it has already exited
		cmd.Wait()
	}
	for _, done := range earlierBuiltins {
		<-done
	}
}
