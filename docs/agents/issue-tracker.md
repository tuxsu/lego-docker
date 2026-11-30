# Issue tracker: Local Markdown

Issues and specs for this repo live as Markdown files under `.scratch/`. Read and write these files directly.

## File conventions

- One feature per directory: `.scratch/<feature-slug>/`.
- The spec is `.scratch/<feature-slug>/spec.md`.
- Each implementation issue has its own file at `.scratch/<feature-slug>/issues/<NN>-<slug>.md`, numbered from `01`.
- A `Status:` line near the top of each issue records its triage state. See `triage-labels.md` for the role strings.
- Append comments and conversation history at the bottom under a `## Comments` heading.

## Publishing and reading

- When a skill says "publish to the issue tracker", create the spec or individual issue file using the conventions above.
- When a skill says "fetch the relevant ticket", read the path supplied by the user. If only a number is supplied, locate the matching file in the relevant feature directory.

## Wayfinding

Used by `/wayfinder`:

- Map: `.scratch/<effort>/map.md`, containing Notes, Decisions-so-far, and Fog.
- Child ticket: `.scratch/<effort>/issues/NN-<slug>.md`, numbered from `01`, with the question in the body.
- A `Type:` line near the top records `research`, `prototype`, `grilling`, or `task`. Claim and resolution states are `Status: claimed` and `Status: resolved`.
- Record dependencies near the top as `Blocked by: NN, NN`. A ticket is unblocked when every listed dependency is `resolved`.
- Choose the next ticket from those that are open, unblocked, and unclaimed; the lowest number wins.
- Before starting work, set `Status: claimed` and save.
- On resolution, append the answer under `## Answer`, set `Status: resolved`, and append a summary and ticket link to the map's Decisions-so-far.
