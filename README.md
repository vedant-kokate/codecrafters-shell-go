[![progress-banner](https://backend.codecrafters.io/progress/shell/5aae68bc-c418-435a-992f-cb52cf1a03e1)](https://app.codecrafters.io/users/vedant-kokate?r=2qF)

# Shell in Go

A small POSIX-style shell written from scratch in Go, in about 1,150 lines, using only the standard library. It runs programs from `PATH`, and it has bash-style quoting, variables, redirection, pipelines and background jobs. It also has a line editor of its own, with tab completion and history.

It was built for the CodeCrafters [Build Your Own Shell](https://codecrafters.io/challenges/shell) challenge.

```console
$ echo 'hello    world' "it's" \$HOME
hello    world it's $HOME
$ declare name=Go
$ echo "hello, $name" > greeting.txt
$ cat greeting.txt
hello, Go
$ echo hello | tr a-z A-Z
HELLO
$ type cd
cd is a shell builtin
$ sleep 30 &
[1] 4821
$ jobs
[1]+  Running                 sleep 30 &
```

## Features

| Area | What's supported |
| --- | --- |
| Builtins | `cd`, `pwd`, `echo`, `exit [code]`, `type`, `history`, `jobs`, `declare`, `complete` |
| Programs | Anything in `PATH`, found with the same search `type` uses |
| Quoting | Single quotes, double quotes, and backslash escapes, with bash's rules for each |
| Variables | `declare name=value`, `declare -p`, and `$name` / `${name}` expansion (environment variables too) |
| Redirection | `>`, `1>`, `2>`, `>>`, `1>>`, `2>>` |
| Pipelines | `a \| b \| c`, with builtins allowed anywhere in the pipeline |
| Jobs | `cmd &`, `jobs`, and a `Done` report before the next prompt |
| Line editing | Tab completion for commands and file names, Up/Down history, Backspace, Ctrl-D to exit |
| Completion scripts | `complete -C script cmd`, `complete -p`, `complete -r` |
| History | `history [n]`, `history -r/-w/-a file`, loaded from and saved to `$HISTFILE` |

## Code layout

| File | What's in it |
| --- | --- |
| [`app/main.go`](app/main.go) | The read-eval loop, the command-line parser, redirects, the builtins, history and variables |
| [`app/lineedit.go`](app/lineedit.go) | The line editor: key handling, tab completion and history browsing |
| [`app/pipeline.go`](app/pipeline.go) | Splitting a line at `\|` and running the commands connected by pipes |
| [`app/jobs.go`](app/jobs.go) | The job table, starting background jobs, and reaping finished ones |

## How it works

**Parsing.** `parseArgs` walks the line one character at a time and tracks whether it's inside single quotes, inside double quotes, or just after a backslash. Each of those states has its own rules, the same as bash's:
- Inside single quotes, everything is literal.
- Inside double quotes, a backslash only escapes `"`, `\`, `$` and `` ` ``.
- Outside quotes, a backslash makes any character literal.

Pieces that touch, like `'a'"b"c`, join into one argument. Variables are expanded during the same pass. Outside quotes, a value is split at spaces into separate arguments. Inside double quotes, it stays one argument.

**Running a command.** After parsing, redirect operators and their file names are removed from the argument list, and a final `&` is noted. Then the line is split at `|`. Builtins write to an `io.Writer` instead of straight to the terminal. That's what lets the same code send its output to the terminal, a file or a pipe. External programs are started with `os/exec`, with `argv[0]` set to the name as typed, not the full path.

**Pipelines.** Every command in a pipeline starts at once, connected by `os.Pipe`. The shell closes its own copies of the pipe ends straight away. Otherwise a reader like `wc` would never see the end of its input. Once the last command exits, any earlier command still running is sent `SIGPIPE`. That's the signal it would get on its next write anyway. Without it, `tail -f file | head -n 5` would keep the shell waiting after `head` has finished.

**Background jobs.** `cmd &` starts the program and returns at once. The shell doesn't run a goroutine that waits for each job. Instead, before every prompt, it asks the kernel about each job with a non-blocking `wait4(WNOHANG)`. Finished jobs are reported as `Done` once and removed. Asking at the moment the prompt is printed means a job that has just exited is always reported before that prompt, never one prompt late. Job numbers and the `+`/`-` markers follow bash.

**The line editor.** There's no readline library. At the prompt, the shell runs `stty -icanon -echo` to read one key at a time, then restores the terminal before running the command. If input isn't a terminal, it reads plain lines instead. Arrow keys arrive as escape sequences (`ESC [ A` for Up), which are decoded by hand.

**Tab completion.** The first word completes against the builtins and every executable in `PATH`. Later words complete against file names, including paths like `src/ma`, or come from a script registered with `complete -C`. The rules follow bash:
- With one match, the rest of it is added, followed by a space (or `/` for a directory).
- With several matches, the part they all share is filled in.
- If nothing can be filled in, the first Tab rings the bell and the second lists the matches.

Completion scripts get the same arguments and `COMP_LINE`/`COMP_POINT` variables as in bash.

## Limitations

- **No globbing.** `*`, `?` and `[...]` are passed through literally.
- **Missing shell syntax:**
  - no `;`, `&&` or `||`;
  - no `$(...)` or backticks;
  - no special variables like `$?` or `$1`.
- **Operators must stand alone.** `>`, `|` and `&` have to be separate words, so `echo hi>out.txt` doesn't redirect. Even when quoted, `'>'` is still treated as an operator, because the parser doesn't record which words were quoted.
- **Pipelines and builtins share the shell.** Builtins inside a pipeline run in the shell's own process, so `cd` in a pipeline changes the shell's directory, and `exit` exits it.
- **Background limits.** `&` after a pipeline runs it in the foreground, and so does `&` after a builtin.
- **Pipelines end early.** Because of the `SIGPIPE` rule, `sleep 10 | echo hi` returns at once, where bash waits the full 10 seconds.
- **Line editing is basic.** There's no cursor movement with Left/Right and no Ctrl-R. Ctrl-C quits the shell instead of cancelling the current line.
- **Needs `stty`.** The line editor depends on the `stty` command, which every Linux and macOS system has.

## Running it

Requires Go 1.27 or newer. `your_program.sh` builds the shell into `/tmp/codecrafters-build-shell-go` and starts it.

```sh
./your_program.sh
HISTFILE=~/.myshell_history ./your_program.sh   # keep history between runs
```

There's no local test suite. The shell was tested against CodeCrafters' tester with `codecrafters submit`.
