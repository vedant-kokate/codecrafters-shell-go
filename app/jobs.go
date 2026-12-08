package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// job is a command started in the background with "&".
type job struct {
	id      int         // the job number shown as [id]
	process *os.Process // the running program
	command string      // the command line, for listing
	cleanup func()      // closes the job's redirect files once it has exited
}

// jobs holds the background jobs the shell knows about, oldest first.
var jobs []*job

// addJob records a new background job. Like bash, it numbers the job one
// above the highest number in use, starting from 1.
func addJob(process *os.Process, command string, cleanup func()) *job {
	id := 1
	for _, j := range jobs {
		if j.id >= id {
			id = j.id + 1
		}
	}
	j := &job{id: id, process: process, command: command, cleanup: cleanup}
	jobs = append(jobs, j)
	return j
}

// marker returns the mark bash shows after the job number of the job at
// position i out of n: "+" for the most recent job, "-" for the one before
// it, and a space for older ones.
func marker(i, n int) string {
	switch i {
	case n - 1:
		return "+"
	case n - 2:
		return "-"
	}
	return " "
}

// hasExited reports whether the job's program has finished. It checks
// without waiting, and collects the finished process so it does not linger.
func (j *job) hasExited() bool {
	var status syscall.WaitStatus
	pid, err := syscall.Wait4(j.process.Pid, &status, syscall.WNOHANG, nil)
	// pid 0 means still running. An error means the process is already gone.
	return pid == j.process.Pid || err != nil
}

// reapJobs prints a Done line for each background job that has finished,
// then removes those jobs from the table, so each is reported exactly once:
//
//	[1]-  Done                    sleep 5
//
// Markers are worked out over the table as it was before the removal. The
// shell calls this before every prompt and at the start of the jobs builtin.
func reapJobs(w io.Writer) {
	var remaining []*job
	for i, j := range jobs {
		if !j.hasExited() {
			remaining = append(remaining, j)
			continue
		}
		fmt.Fprintf(w, "[%d]%s  %-24s%s\n", j.id, marker(i, len(jobs)), "Done", j.command)
		j.cleanup()
		j.process.Release()
	}
	jobs = remaining
}

// listJobs implements the jobs builtin. After reaping finished jobs, it lists
// the ones still running, oldest first, in bash's format, with the status
// padded to 24 characters:
//
//	[1]-  Running                 sleep 500 &
//	[2]+  Running                 cat /path/to/fifo &
func listJobs(w io.Writer) {
	reapJobs(w)
	for i, j := range jobs {
		fmt.Fprintf(w, "[%d]%s  %-24s%s &\n", j.id, marker(i, len(jobs)), "Running", j.command)
	}
}

// startJob starts a program in the background, prints its job number and
// process ID, and returns without waiting. cleanup runs once the program has
// been seen to finish (it closes any redirect files). Builtins are run in the foreground.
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

	// The shell does not wait here: reapJobs notices when the job has exited.
	j := addJob(cmd.Process, strings.Join(fields, " "), cleanup)
	fmt.Fprintf(os.Stdout, "[%d] %d\n", j.id, cmd.Process.Pid)
}
