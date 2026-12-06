# AGENTS.md

## Shell Utility Rules
- Use `jq` directly for reading, filtering, and transforming JSON files.
- Use the `sqlite3` CLI for database queries and schema inspection.
- Do not run inline `python3 -c` commands for operations solvable by `jq`, `sqlite3`, `rg`, `awk` or `sed`.
- When you are creating inline Python with a heredoc, think about whether that should be saved as a repeatable test for future. If it should be, please do so.
