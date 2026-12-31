# Kipu

Multi-tenant inventory, point of sale (POS), and operational finance platform for retail businesses.

## Tech Stack

- **Backend:** Go (`pgx`, `sqlc`, `goose`, `Huma`, `River`)
- **Database:** PostgreSQL (multi-tenant with `tenant_id` and Row-Level Security)
- **Frontend:** React, Vite, TypeScript (`Refine`, `shadcn/ui`, `TanStack`)

## Documentation

- [Backend](backend/README.md)
- [Receipt printing](docs/receipt-printing.md)
- [Deployment, backups, and recovery](docs/deployment.md)

## Status

Early development.

## License

Kipu is licensed under the [GNU Affero General Public License v3.0](LICENSE).

