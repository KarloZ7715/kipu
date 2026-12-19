# Contributing to Kipu

Thanks for checking out Kipu. The project is in early development, so the codebase and local setup are still taking shape.

## Before opening a PR

- **Discuss larger changes first.** If you're planning a new feature or a big refactor, open an issue to talk through the approach before writing code.
- **Keep PRs small and focused.** One logical change per pull request makes review much faster.
- **Avoid unnecessary dependencies.** Prefer the Go standard library and existing dependencies unless a new package solves a real problem.
- **AI-assisted contributions.** If you use AI tools, you're still responsible for understanding, testing, and reviewing every line you submit. Don't open unreviewed or speculative AI-generated PRs.

## Pull request workflow

1. Fork the repository and create a branch from `main` (for example, `feat/short-description` or `fix/short-description`).
2. Keep code, comments, commit messages, and PR descriptions in English.
3. Add or update tests for any behavior you change, especially around multi-tenancy, inventory, cash register, or sales logic.
4. Make sure formatting, linting, and tests pass locally before opening the PR.
5. In the PR description, explain what changed, why, and how you tested it.

## Local setup

Development setup and test commands will be documented here once the initial backend and frontend scaffold is in place.

## Code of Conduct

All contributors are expected to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
