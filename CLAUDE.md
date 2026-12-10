@AGENTS.md

## Pull requests (Claude Code)

Every time you open a pull request for this repository, turn on Auto-fix for it right
away, without asking: bind the PR to the session if `get_status` doesn't report it
(`bind_pr`), then call `mcp__ccd_pr__set_monitor` with `auto_fix: true`,
`address_comments: true` and the PR's URL. The app then wakes the session on review
comments (and on CI failures and merge conflicts): address each comment with a fix
pushed to the PR's branch. Never merge the PR.
