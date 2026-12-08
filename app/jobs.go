package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// job is a command started in the background with "&".
type job struct {
	id      int    // the job number shown as [id]
	pid     int    // the operating system's process ID
	command string // the command line, for listing
	done    bool   // set once the process has exited; guarded by jobsMu
}

var (
	jobsMu sync.Mutex
	jobs   []*job // background jobs the shell knows about, oldest first
)

// addJob records a new background job. Like bash, it numbers the job one
// above the highest number in use, starting from 1.
func addJob(pid int, command string) *job {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	id := 1
	for _, j := range jobs {
		if j.id >= id {
			id = j.id + 1
		}
	}
	j := &job{id: id, pid: pid, command: command}
	jobs = append(jobs, j)
	return j
}

// listJobs implements the jobs builtin, printing one line per job, oldest
// first, in bash's format:
//
//	[1]-  Running                 sleep 10 &
//	[2]+  Done                    sleep 1
//
// "+" marks the most recent job and "-" the one before it. The status is
// padded to 24 characters. Finished jobs are shown once as Done (without the
// "&", like bash) and then forgotten.
func listJobs(w io.Writer) {
	jobsMu.Lock()
	defer jobsMu.Unlock()

	var remaining []*job
	for i, j := range jobs {
		marker := " "
		switch i {
		case len(jobs) - 1:
			marker = "+"
		case len(jobs) - 2:
			marker = "-"
		}
		if j.done {
			fmt.Fprintf(w, "[%d]%s  %-24s%s\n", j.id, marker, "Done", j.command)
		} else {
			fmt.Fprintf(w, "[%d]%s  %-24s%s &\n", j.id, marker, "Running", j.command)
			remaining = append(remaining, j)
		}
	}
	jobs = remaining
}

// startJob starts a program in the background, prints its job number and
// process ID, and returns without waiting. cleanup runs once the program has
// finished (it closes any redirect files). Builtins are run in the foreground.
func startJob(fields []string, stdout, stderr io.Writer, cleanup func()) {
	if builtins[fields[0]] {
		runCommand(fields, stdout, stderr)
		cleanup()
		return
	}
	path, ok := findExecutable(fields[0])
	if !ok {
		fmt.Fprintln(stderr, fields[0]+": command not found")
		cleanup()
		return
	}

	cmd := &exec.Cmd{
		Path:   path,
		Args:   fields,
		Stdout: stdout,
		Stderr: stderr,
		// Stdin is left unset (empty input) so the job cannot take keys
		// meant for the shell.
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(stderr, fields[0]+": "+err.Error())
		cleanup()
		return
	}

	j := addJob(cmd.Process.Pid, strings.Join(fields, " "))
	fmt.Fprintf(os.Stdout, "[%d] %d\n", j.id, j.pid)

	go func() {
		cmd.Wait()
		cleanup()
		jobsMu.Lock()
		j.done = true
		jobsMu.Unlock()
	}()
}
