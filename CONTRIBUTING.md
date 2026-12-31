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

Requirements: Docker, Go 1.26+, Node.js 24, and pnpm 11. See [`backend/README.md`](backend/README.md) for backend tools (`goose`, `sqlc`).

```sh
# Optional: override local defaults (empty values keep the defaults)
cp .env.example .env

# Start Postgres 16 with the kipu_migrator and kipu_app roles
docker compose up -d --wait

# Backend
cd backend
go test ./...
DATABASE_URL="postgres://kipu_app:kipu_app@localhost:5432/kipu?sslmode=disable" go run ./cmd/api

# Frontend
cd frontend
pnpm install
pnpm dev
```

The default local credentials live in `docker-compose.yml`; override them in `.env`. Role passwords only apply when the database volume is first created. `docker compose down -v` resets the database, and the role setup in `docker/postgres/init` runs again on the next start.

CI runs lint, typecheck, and tests for the backend and frontend, and verifies the database roles, on every pull request. Run the same checks locally before opening a PR:

```sh
cd backend && golangci-lint run && go test ./...
cd frontend && pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

The end-to-end tests sell, return, and close a shift in a browser, against the real API. They need Go, the local database running with its migrations applied, and a browser the first time. Each test opens a business of its own and leaves it in the database:

```sh
cd frontend
pnpm exec playwright install chromium
pnpm test:e2e
```

## Code of Conduct

All contributors are expected to follow the [Code of Conduct](CODE_OF_CONDUCT.md).
