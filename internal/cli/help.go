package cli

// Help is what finallyshell --help prints. AI agents read it to learn the
// command, so it says everything they need in one page: no command has
// more help of its own.
const Help = `finallyshell runs commands on the servers saved in the Finallyshell app.

USAGE
  finallyshell hosts [--json]
      List the saved connections: ID, name, address, login method.
  finallyshell exec <id or name> "<command>"
      Run a shell command on a connection's server and print its output.
  finallyshell -h, --help
      Show this help.

EXAMPLES
  finallyshell hosts --json
  finallyshell exec web-1 "df -h"
  finallyshell exec web-1 "cd /srv/app && git status --short"
  finallyshell exec web-1 "sudo -n systemctl status nginx --no-pager"
  finallyshell exec web-1 "bash -s" < script.sh            # run a local script
  finallyshell exec web-1 "cat > /tmp/app.conf" < app.conf  # upload a file
  finallyshell exec web-1 "cat /var/log/app.log" > app.log  # download a file

HOW IT WORKS
  - The Finallyshell app must be running on this computer, with the command
    line turned on in Options > Command line. The app makes the connection,
    through the proxy or jump host saved with it.
  - The app keeps the passwords and private keys. This command never shows
    them, and needs none: do not ask the user for them.
  - The first exec on a connection opens a window in the app, where the user
    allows or denies the command. exec waits up to 2 minutes for the answer,
    so give it a timeout of 3 minutes or more.
  - Each exec is a new login and a new shell: the working directory and
    variables do not carry over. Join steps that need them with "&&".
  - There is no terminal (PTY). Programs that need one, such as vim, top or a
    password prompt of sudo, do not work: use their batch options, such as
    "top -b -n 1" and "sudo -n".
  - Stopping exec early closes the connection, but may leave the remote command
    running. Bound a long one with "timeout 60 ...", and do not follow logs
    without an end.
  - exec forwards standard input. Add "< /dev/null" in a loop that reads its
    own standard input.
  - Quote the command, or your local shell expands its $variables, globs and
    pipes. Several arguments are joined with spaces, as ssh does.

OUTPUT AND EXIT STATUS
  The remote command's stdout and stderr are passed on unchanged, and its exit
  status is this command's. Messages of finallyshell itself go to stderr and
  start with "finallyshell:". Its own exit statuses are:
    2    wrong usage
    255  the command did not run or did not finish: the app is not running, the
         user denied it or did not answer, or the connection failed
  After a denial, do not try again: ask the user first.

JSON
  hosts --json prints an array of objects:
    [{"id": "hABC", "name": "web-1", "address": "203.0.113.7", "port": 22,
      "user": "root", "auth": "password"}]
  auth is "password", "key" or "agent". Names may repeat; IDs do not. exec
  refuses a name that several connections have, and lists their IDs.
`

// AgentNotes is the text the options copy, for the user to paste into the
// instructions of an AI tool, as CLAUDE.md or AGENTS.md.
const AgentNotes = `## Servers

Use the ` + "`finallyshell`" + ` command to work on the user's servers. It runs commands over the SSH connections saved in the Finallyshell app, which keeps the passwords and keys: never ask for them.

- Run ` + "`finallyshell --help`" + ` once before using it.
- ` + "`finallyshell hosts --json`" + ` lists the connections.
- ` + "`finallyshell exec <id or name> \"<command>\"`" + ` runs a command. The user may have to allow it in the app first, so use a timeout of at least 3 minutes.
- If the user denies a command, don't try again: ask them.
`
