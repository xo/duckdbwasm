# D8. AGENTS.md holds the rules and the skills are copies

Status: Decided.

`AGENTS.md` holds every rule for a coding agent. `CLAUDE.md` holds one line,
`@AGENTS.md`, so that every agent reads the same rules. The `simple-english`
and `go-pedantry` skills are ordinary folders under `.agents/skills` and
`.claude/skills`, and `skills-lock.json` names their source. Only four
documents are in the root, and every other one is in `docs/`.

`.golangci.yml` is `default: all` with a disable list, and each disabled
linter has its reason beside it.

## Reason

This is the layout of every `xo` repository, so an agent that works in one
works in all of them. A symbolic link becomes a text file in a Windows
checkout, and a copy always works.

The skills, `skills-lock.json` and the tests of the documents were copied from
`sqlite3wasm`, which copied the skills from `odbc`.

`TestClaudeImportsAgents`, `TestTheRootHoldsFourDocuments` and
`TestSkillsAreCopies` hold this.
