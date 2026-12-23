---
name: wstg-checklist
description: Track the coverage of a web application test with the OWASP WSTG checklist (tested, not tested, not applicable). Use it when the task asks for a complete web application test, a checklist, OWASP or WSTG coverage.
---

# OWASP WSTG checklist

One checklist per task, shared by all of its agents, with the 97 tests of the OWASP Web Security Testing Guide v4.2. It shows what was covered; it does not replace findings, and it does not widen the scope.

`SKILL` below is the folder of this file. Run the script from your working directory: it finds the folder of the task by itself.

```bash
python3 SKILL/scripts/checklist.py list                       # everything, with the status
python3 SKILL/scripts/checklist.py list INPV --status not-tested
python3 SKILL/scripts/checklist.py show WSTG-INPV-05          # name and page of the guide
python3 SKILL/scripts/checklist.py mark WSTG-INPV-05 tested --note "sqlmap level 1 on /search?q= and /login; no injection"
python3 SKILL/scripts/checklist.py mark WSTG-INPV-06 not-applicable --note "No LDAP: accounts are in PostgreSQL"
python3 SKILL/scripts/checklist.py report                     # writes wstg-checklist.md
```

## Status

| Status | When | The note says |
|---|---|---|
| `tested` | The test was really carried out on the target | What was tested, how and the result |
| `not-tested` | The default. Mark it when the test was tried and could not be done | What prevented it |
| `not-applicable` | The target does not have what the test needs | The evidence that it does not have it |

- Never mark `tested` by assumption, or because a scanner ran in general. If only part was covered, say in the note what is missing.
- `tested` does not mean safe. When there is a vulnerability, record the finding as usual and pass its identifier in `--finding`.
- Not finding something is not proof that it does not exist: without evidence, leave `not-tested`.
- A test that the scope or the constraints of the task forbid stays `not-tested`, with that reason. Do not run it to complete the list.

## Who does what

- **Planner**: look at `list --status not-tested` to choose directions that matter for this target. Do not create one intent per test, and do not keep the task open only to fill the list.
- **Worker**: mark the tests that your intent covered, before you finish.
- **Whoever writes the summary**: run `report` and state how many tests were not carried out.
