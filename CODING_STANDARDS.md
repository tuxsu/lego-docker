# Coding Standards

Read this file during review. Formatting, static checks and executable acceptance conditions belong in the existing checks and tests.

## Module design

Prefer deep modules with a small interface that hides implementation details. Follow the surrounding code, inject dependencies at real external boundaries, and introduce interfaces only where behavior actually varies. Review whether an abstraction reduces the caller's knowledge and future maintenance work.

## Evidence and verification

Assess claims against the evidence that supports them. A recorded request, reported handoff, completed task and independently verified result establish different facts. Names, reports and completion statements should preserve those distinctions.

Reusing earlier validation requires evidence that its commands passed on the relevant content and that the environment, dependencies and fixtures remain compatible. Matching Git trees establishes content equality; reviewers must judge whether the earlier result applies to the current work.

## Review coverage

Assess repository standards and specification requirements independently. Keep their findings attributable to their own sources so that conformity to one cannot conceal a gap in the other. The review and handoff procedure is documented in [Agent collaboration](docs/agents/collaboration.md).
