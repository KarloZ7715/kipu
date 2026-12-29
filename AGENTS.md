# AGENTS.md

## Verification

- Before opening a PR, run the checks in `.github/workflows/ci.yml` for each area you touched (`backend/`, `frontend/`, `docker/`).
- `go test -race` requires cgo; on Windows without a C toolchain, run `go test ./...` locally and let Linux CI cover `-race`.
- CI pins `golangci-lint` v2 (see `.github/workflows/ci.yml`); a different local version may report different issues.
- After changing Huma operations, start the API, run `pnpm --dir frontend api:types`, and commit `frontend/src/api/schema.d.ts`; CI does not catch a stale schema.

## Database

- Run `goose` as `kipu_migrator` (`MIGRATOR_DATABASE_URL`): default privileges grant `kipu_app` access only to objects that role creates. Run the API and RLS tests as `kipu_app` (`DATABASE_URL`); superusers bypass RLS, so tests run as them prove nothing.
- `docker/postgres/init` runs only on an empty volume; after editing it, run `docker compose down -v` and keep `docker/postgres/verify-roles.sql` in sync.
- Business tables carry `tenant_id UUID NOT NULL`, `UNIQUE (tenant_id, id)` as the composite-FK target, indexes leading with `tenant_id`, and `ENABLE` + `FORCE ROW LEVEL SECURITY` on `tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid`.
- Route tenant-scoped business queries through `database.WithTenant` (`set_config('app.current_tenant_id', $1, true)` so pooled connections cannot leak tenant state) plus explicit `WHERE tenant_id = $n`. Before the tenant is known (login), resolve it only with `auth_lookup(email)`: a `SECURITY DEFINER` function over `auth_identities`, the one table with RLS enabled but not forced, which returns a single email's tenant and user and never lists identities. Emails live only in `auth_identities`, not in `users`. The `sessions` table (`scs/pgxstore`) stores opaque pre-auth tokens and carries no `tenant_id` or RLS.
- Store transactional money in `BIGINT` minor units, average unit costs in `NUMERIC(18,6)`, and quantities/rates in `NUMERIC(14,3)`; never map money or `NUMERIC` columns to `float32`/`float64`.
- `product_presentations` and `purchase_items` check `tax_type`/`tax_rate` with the same rules as `ValidateTax` in `internal/pos/pricing.go`; change both together. `sale_items.tax_type` keeps a line's treatment, so `exento` and `excluido` are never merged; the taxes actually charged are rows of `sale_item_taxes`: `exento` has an IVA row at 0%, `excluido` has none, and no line of a `no_responsable` tenant has an IVA row.
- Change a user's role or `is_active` only through `internal/users`: it holds `LockTenant` to keep an active owner and `tenants.admin_user_limit`.
- `sales`, `sale_items`, `sale_item_taxes`, `sale_item_allocations`, and `sale_payments` are append-only: `kipu_app` has no `UPDATE` or `DELETE` on any of their columns, so fiscal document state (status, CUDE, QR) must live in its own table, never in `sales`. Every sale resolves its `tenant_fiscal_profiles` revision inside the sale's transaction with `fiscal.ProfileOn` for the operation date, computes tax from that row's `tax_regime`, and stores it in `sales.fiscal_profile_id`. A receipt prints only what the sale stored: `CreateSale` copies `cashier_name` and `register_code`, because users and registers can be renamed. `GET /sales` and `GET /sales/{id}` give a `cashier` only the sales they recorded (`created_by`; another user's sale is `404`), and the list omits `total_cents`, so a cashier cannot read other users' sales or buyers, nor sum shift totals at a glance. Their own sales keep their totals for reprinting. Record returns and voids in their own tables.
- Insert a whole sale in one transaction: deferred triggers check at commit that its lines (exactly `sales.line_count`), taxes, allocations, movements with `source_type = 'sale'`, payments, and cash rounding (the rule of `pos.RoundCash50Delta`; change both together) add up. Tests that roll back must run `SET CONSTRAINTS ALL IMMEDIATE` to exercise them.
- Take `sales.sale_number` only from `NextSaleNumber`, in the sale's transaction, and roll back if the sale is not created: its row lock on `sale_counters` is what prevents repeats and gaps. It is an internal number, not the DIAN one.
- `customers` rows are suppressed (identity columns set to `NULL` with `suppressed_at`), never deleted; a suppressed row never changes again. Attach one to a sale only after `LockCustomerForSale`.
- A tenant's document, legal name, and tax regime live only in `tenant_fiscal_profiles`, which is append-only. Resolve them with `fiscal.ProfileOn` for the operation's date, and open businesses only with `signup.CreateBusiness`, which creates the first profile in the tenant's transaction. A correction is a new `revision` of the same `valid_from`, written while holding `LockTenant`; the highest revision is the one in force.
- A migration that reads or changes rows must lift `FORCE ROW LEVEL SECURITY` on that table and restore it in the same transaction: `FORCE` also hides every row from `kipu_migrator`, without an error.
- A closed `cash_register_sessions` row never changes, enforced by a trigger. Anything that adds cash to a session must lock its row (`FOR SHARE` or stronger) and check that it is open in the same transaction, as the `cash_movements` trigger does. Closing a session must lock its row (`LockCashSession`, `FOR UPDATE`) first and compute `expected_cash_cents` in a subsequent statement so concurrent movements are never missed. Close only through `cash.Close`. Never return `expected_cash_cents` to a `cashier`, nor what reveals it: the discrepancy, the cash total, or the sales total of a session. A new source of cash in or out must enter `SumSessionCash`.
- `inventory_movements` is append-only: its migration must `REVOKE UPDATE, DELETE ON inventory_movements FROM kipu_app`, since default privileges grant both. Order kardex reads by `seq DESC` (not `created_at`, which is transaction start time), never expose `seq` in the API, and pass an explicit `inventory.Source` on every stock write.
- Lock stock in this order to avoid deadlocks: `products` (`FOR SHARE`, ascending `id`), then create `inventory_batches` by ascending `(product_id, lot_code)`, then `stock_balances` with `FOR UPDATE OF sb` ordered by `(product_id, batch_id NULLS FIRST, location_id)`. Switching lot tracking locks the product `FOR UPDATE` instead.
- Move stock by hand only through `inventory.AdjustStock`, `inventory.CountStock`, and `inventory.DisposeBatch`. None of them lets an adjustment take a balance below zero, whatever `allow_negative_stock` says. `inventory_movements_reason_code_valid` and `checkReasonCode` hold the same `reason_code` rules; change both together.
- `stock_counts` is append-only. A balance's `stock_version` is the ID of its latest movement other than `cost_adjustment`: `ListProductBatches` reads it in the same statement as the quantity, and `CountStock` compares it in a statement after locking the balance.
- Do not index `stock_balances.quantity`: updates of it must stay HOT for sales.
- Correct costs only through `inventory.AdjustCost` and `purchasing.ReversePurchase`; never edit a purchase. Outbound movements take their cost from the locked balance, so never pass one. A reversal inserts its `purchase_reversals` row before locking stock, and reads later movements in a statement after the locks. Every movement records `avg_cost_before` and `avg_cost_after`.
- Sell only through `inventory.SellStock` with every line of the sale in one call, and take expired stock out only through `inventory.DisposeBatch`. Triggers are only a backstop: they reject movements without a lot on `requires_lot` products, outbound movements of an expired lot other than a `writeoff` or `supplier_return` whose `authorized_by` is an owner or admin, and switching `requires_lot` while stock remains without a lot (turning on) or in lots (turning off). `inventory_batches` is immutable for `kipu_app`.
- Decide whether a lot expired in SQL with `business_date(now())`, never with Go's clock.

## Code

- Share transactions across Go domain packages by passing `pgx.Tx`; add an interface only when a second implementation exists.
- Fill `created_by` (sales, cash register, movements) from `auth.PrincipalFromContext(ctx).UserID`, never from the request: after a PIN switch (`POST /auth/pin-switch`) the session user is the active cashier.
- For an operation a supervisor must approve, call `auth.ApproveByPIN` before opening its transaction (a rollback would undo the count of wrong PINs), then `Approval.Confirm(ctx, tx)` inside it, and record the returned ID as `authorized_by`.
- End-user UI copy is Spanish; code, comments, migrations, docs, commits, and PRs are English. This repo is public: no local paths or internal notes.
- Keep `typescript` on `^5` (`openapi-typescript` uses its compiler API) and `react-router` on `^7` (peer dependency of `@refinedev/react-router`).

## Pointers

- When adding migrations or `sqlc` queries, read `backend/README.md`.
