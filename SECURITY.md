# Security

Report a vulnerability with GitHub private vulnerability reporting (Security tab,
Report a vulnerability). Please do not open a public issue.

What matters most here: untrusted text reaching the screen, commands the program
runs (rex, git, lsof, ps, sqlite3), and files it reads or writes. The log is
treated as untrusted on read as well as on write: any same-user process can
append to it, so `agent-status logs`, `--follow` and doctor strip control
sequences before printing. A symlinked, hardlinked, FIFO or foreign-owned log
path is refused rather than followed.
