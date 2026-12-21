## Summary

<!-- What changed and why. Link the issue (`Closes KIP-123` or `Closes #123`; use `Refs` for partial work). -->

## Testing

<!-- Commands run, manual checks, and anything not verified locally (e.g. `go test -race` on Windows or a physical thermal printer). -->

## Screenshots

<!-- UI, POS, or receipt changes: before/after. Receipts: both 58 mm and 80 mm. Delete if not applicable. -->

## Review focus

<!-- Check each area this PR touches and answer its prompt in one line. Delete if none apply. -->

- [ ] **Migration:** <!-- Tested `goose up` -> `down` -> `up`? If down is lossy/irreversible, why? Locks or backfills on large tables? -->
- [ ] **Tenant isolation / auth:** <!-- Name the test proving another tenant cannot read or write this data. -->
- [ ] **Money, stock, or cash register:** <!-- Name the concurrency or idempotency test. -->
- [ ] **API contract:** <!-- Breaking change for cached PWA clients? `frontend/src/api/schema.d.ts` regenerated? -->
