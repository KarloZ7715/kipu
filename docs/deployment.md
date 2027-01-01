# Deployment, backups, and recovery

Production runs on one server with Docker Compose: Caddy (TLS, the app, and `/api`), the Go API, PostgreSQL 16, and a `backup` service. Everything is in [`deploy/`](../deploy). This repository is public: server addresses, accounts, and who holds each secret are documented privately.

Commands run from `deploy/` on the server.

## First deployment

1. Point the domain's `A` record at the server. Do not add an `AAAA` record: Caddy listens on IPv4 only.
2. Allow only ports 22, 80, and 443 in the provider's firewall. Ports that Docker publishes bypass `ufw`.
3. Create a private bucket, a key limited to that bucket, and a check in the monitoring service with a 5-minute period and a 30-minute grace time.
4. Copy `env.example` to `.env`, run `chmod 600 .env`, and fill it in. **Store a copy of every secret outside the server.** Without `BACKUP_CIPHER_PASS`, no backup can be restored.
5. Start it:

   ```sh
   docker compose --profile ops build
   docker compose up -d --wait postgres
   docker compose run --rm migrate
   docker compose up -d --wait
   docker compose exec backup pgbackrest --stanza=kipu info   # the first full backup
   docker compose run --rm business create -app-url https://app.example.com ...
   ```

6. Reboot the server once and check that everything comes back on its own.

Building the images needs more memory than a 2 GB server can spare. Build them elsewhere for `linux/amd64` and load them with `docker save` and `docker load`, or add swap.

Passwords in `.env` only apply when the database is created. To change one later, also run `ALTER ROLE`.

`business create` and `business renew-access` print the owner's email and a one-time link to the terminal. Do not redirect their output to a file or a log collector.

## Deploying a version

```sh
docker compose exec backup kipu-backup backup
date -u '+%Y-%m-%d %H:%M:%S+00'      # note it: the moment to go back to
# set KIPU_VERSION in .env to the new commit, then build or load its images
docker compose run --rm migrate
docker compose up -d --wait
```

The first command after changing `KIPU_VERSION` recreates PostgreSQL, because every image carries the version: the site is down for some seconds, so deploy outside opening hours. Migrations run before the new API starts, so the old API must work with the new schema for a moment. Try each migration on staging first.

### Going back

- **The schema did not change, or the previous version works with it:** set `KIPU_VERSION` back and run `docker compose up -d --wait`.
- **A migration damaged data:** set `KIPU_VERSION` back to the previous commit and check that commit out. Only then restore to the moment noted before the migration, [as below](#restoring): otherwise `docker compose up -d --wait` starts the new API against the old schema. Everything recorded since that moment is lost, so prefer a corrective migration when sales have continued.

Do not run `goose down` in production: it drops columns and tables with their data.

## Staging

Staging uses the same files on a separate server, with its own `.env`: another domain, passwords, **bucket**, encryption key, and check. It cannot share the production server: Let's Encrypt needs ports 80 and 443 to issue the certificate that the `Secure` session cookie depends on, and two copies risk running out of its 2 GB of memory.

To try a migration on real data, restore a production backup elsewhere with `--archive-mode=off`, as in [rehearsing](#rehearsing). That copy holds customers' personal data: protect it like production and delete it afterwards.

## Backups

pgBackRest encrypts everything (AES-256) before it leaves the server.

| What | When |
| --- | --- |
| Changes (WAL) | Continuously, at most a minute after they happen |
| Differential backup | Daily, at `BACKUP_HOUR_UTC` (08:00 UTC, 3 a.m. in Colombia) |
| Full backup | Weekly, in place of the differential |
| Retention | Any moment of the last 30 days |

A server that was off at backup time takes the backup when it returns.

Backups hold personal data after it is suppressed in the database. The window of 30 days starts from a full backup that can be a week older, so the data leaves the bucket only after about five weeks. Restoring to an earlier moment [brings it back](#restoring): keep a record, outside the database, of each suppression request and its date.

| Objective | Proposed target |
| --- | --- |
| Maximum data loss (RPO) | 5 minutes |
| Maximum recovery time (RTO) | 2 hours, including getting a new server |

The key on the server can also delete the bucket's contents. Keep the provider's own backup active, at least until a restore on a clean server has succeeded.

### Alerts

Every 5 minutes the `backup` service pings `ALERT_PING_URL` when all is well, or `ALERT_PING_URL/fail` with the reason when:

- a backup failed, found [damaged database pages](#damaged-pages), or the bucket cannot be read;
- a change has waited over 10 minutes to be archived, or archiving is off;
- the disk is at `DISK_ALERT_PERCENT` (80%) or more.

If the server or the service stops, the pings stop and the monitoring service alerts. An invalid setting stops the service for the same reason. No ping is sent during a backup, so raise the grace time if a full one ever approaches 30 minutes. Run the checks by hand, which also takes any overdue backup, with `docker compose exec backup kipu-backup check`.

If the disk fills up because WAL cannot be archived, fix the bucket or its credentials. Never delete files from `pg_wal`.

### Logs

Server logs keep personal data and purchased products out:

- Caddy keeps no access log. When a request fails it logs it without the query string or any header.
- PostgreSQL logs the message of an error, without its `DETAIL`, `CONTEXT`, statement, or parameters. Some messages still quote a rejected value.
- The API replaces its HTTP server's errors and its session failures with fixed messages, keeping the stack trace of a panic.

To see more while investigating, reproduce the problem on staging rather than changing these settings in production.

### Damaged pages

A backup that finds damaged pages still completes, but `restore` stops on it and leaves a database that cannot start. Act while a clean backup is still retained:

1. Run `docker compose exec backup pgbackrest --stanza=kipu info`. Affected backups show `error(s) detected during backup`, and adding `--set=<label>` lists their damaged files. Note the label of the last backup without errors.
2. Run `docker compose stop`, then `docker compose run --rm restore --set=<label>`. It starts from that backup and replays the archived changes up to the latest one. Finish as in [restoring](#restoring).
3. Take a new full backup: `docker compose exec backup pgbackrest --stanza=kipu --type=full backup`.

With no clean backup left, add `--no-checksum-page-error` to the restore. It warns instead of stopping and recovers what it can, but the damaged pages stay damaged.

## Restoring

On a clean server, install Docker, get this repository at the deployed commit, and put the saved `.env` in `deploy/`. The passwords must be the original ones, since roles are part of the backup. **Make sure the old server is off and stays off:** two servers must never archive to the same bucket.

```sh
docker compose --profile ops build   # or load the images

# To the latest change:
docker compose run --rm restore

# Or to a moment, for example just before a mistake. Always write the offset:
docker compose run --rm restore --type=time --target="2026-12-29 10:00:00-05" --target-action=promote

docker compose up -d --wait
docker compose logs postgres
docker compose exec backup kipu-backup check
```

A large database can take longer to recover than `up --wait` allows. If it gives up, follow the PostgreSQL logs until `database system is ready to accept connections` and run it again.

After a restore with `--type=time`, take a backup right away, once recovery has ended and the first command prints `f`:

```sh
docker compose exec postgres psql -U postgres -Atc 'SELECT pg_is_in_recovery()'
docker compose exec backup kipu-backup backup
```

The restored database continues on a new timeline, and the service takes no backup of its own if today's already ran. Until the new timeline has one, a restore to the latest change can pick a backup made after the target on the old timeline, and stop with `forked from backup timeline`. If that happens, add `--set=<a backup that finished before the target>`. Do not use `--target-timeline=current`: it follows the old timeline, which brings the mistake back and drops everything recorded since the restore.

Before pointing the domain at the new server:

1. Log in, and compare the latest sales with a printed receipt.
2. Revoke again the trusted devices revoked after the restore point, since a restore undoes it. Revoke a shop computer before selling or retiring it, rather than counting on a later revocation.
3. Suppress again the personal data suppressed after the restore point, such as requests under Ley 1581, which the restore brought back.

To go back in time on the same server, run `docker compose stop` first; the restore then replaces the database files. If PostgreSQL did not stop cleanly, pgBackRest refuses because of `postmaster.pid`: start it and stop it again.

If PostgreSQL stops with `recovery ended before configured recovery target was reached`, the target is later than the last archived change: restore to the latest change instead.

### Rehearsing

Always add `--archive-mode=off` when the original server is still running, so that the copy never writes into its archive, and start only `postgres api caddy`, without `backup`:

```sh
docker compose run --rm restore --archive-mode=off
docker compose up -d --wait postgres api caddy
```

`deploy/drill/run.sh` rehearses a whole loss on one machine, with a local S3 server and throwaway data. It checks a restore to a moment and to the latest change, row counts, login, encryption, alerts, and that a failed request or statement leaves none of its data in the logs. It needs Docker, Bash, and curl, and ports 18080 and 18443. Run it after changing anything in `deploy/` or `docker/postgres/init`.
