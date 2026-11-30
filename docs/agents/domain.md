# Domain Docs

Use a single-context layout: `GLOSSARY.md` at the repo root records domain terms, and `docs/adr/` records architectural decisions.

## Before exploring

- Read `GLOSSARY.md` at the repo root.
- Read ADRs under `docs/adr/` that are relevant to the current work.

If these files do not exist, proceed silently. The `/domain-modeling` skill creates them as needed when terms or decisions are resolved.

## Vocabulary

Use the terms defined in `GLOSSARY.md` when naming domain concepts in issue titles, refactor proposals, hypotheses, and test names.

If a concept is missing, first check whether it matches the project's vocabulary. Record a genuine gap for `/domain-modeling`.

## Decision conflicts

When a proposal conflicts with an existing ADR, identify the ADR, explain the conflict, and give the reason for reopening the decision.
