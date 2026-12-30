# Deployment, backups, and recovery

Production runs on one server with Docker Compose: Caddy (TLS, the app, and `/api`), the Go API, PostgreSQL 16, and a `backup` service. Everything is in [`deploy/`](../deploy). This repository is public: server addresses, accounts, and who holds each secret are documented in Linear.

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

## Deploying a version

```sh
docker compose exec backup kipu-backup backup
date -u                              # note it: the moment to go back to
# set KIPU_VERSION in .env to the new commit, then build or load its images
docker compose run --rm migrate
docker compose up -d --wait
```

The first command after changing `KIPU_VERSION` recreates PostgreSQL, because every image carries the version: the site is down for some seconds, so deploy outside opening hours. Migrations run before the new API starts, so the old API must work with the new schema for a moment. Try each migration on staging first.

### Going back

- **The schema did not change, or the previous version works with it:** set `KIPU_VERSION` back and run `docker compose up -d --wait`.
- **A migration damaged data:** restore to the moment noted before it, as below. Everything recorded since then is lost, so prefer a corrective migration when sales have continued.

Do not run `goose down` in production: it drops columns and tables with their data.

## Staging

Staging uses the same files with its own `.env`: another `COMPOSE_PROJECT_NAME`, domain, passwords, **bucket**, encryption key, and check. On the same server it also needs other ports and another `KIPU_WEB_NET`.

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

| Objective | Proposed target |
| --- | --- |
| Maximum data loss (RPO) | 5 minutes |
| Maximum recovery time (RTO) | 2 hours, including getting a new server |

The key on the server can also delete the bucket's contents. Keep the provider's own backup active, at least until a restore on a clean server has succeeded.

### Alerts

Every 5 minutes the `backup` service pings `ALERT_PING_URL` when all is well, or `ALERT_PING_URL/fail` with the reason when:

- a backup failed, found damaged database pages, or the bucket cannot be read;
- a change has waited over 10 minutes to be archived, or archiving is off;
- the disk is at `DISK_ALERT_PERCENT` (80%) or more.

If the server or the service stops, the pings stop and the monitoring service alerts. An invalid setting stops the service for the same reason. No ping is sent during a backup, so raise the grace time if a full one ever approaches 30 minutes. Run the checks by hand, which also takes any overdue backup, with `docker compose exec backup kipu-backup check`.

If the disk fills up because WAL cannot be archived, fix the bucket or its credentials. Never delete files from `pg_wal`.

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

Then compare the latest sales with a printed receipt, log in, and point the domain at the new server.

To go back in time on the same server, run `docker compose stop` first; the restore then replaces the database files. If PostgreSQL did not stop cleanly, pgBackRest refuses because of `postmaster.pid`: start it and stop it again.

If PostgreSQL stops with `recovery ended before configured recovery target was reached`, the target is later than the last archived change: restore to the latest change instead.

### Rehearsing

Always add `--archive-mode=off` when the original server is still running, so that the copy never writes into its archive, and start only `postgres api caddy`, without `backup`:

```sh
docker compose run --rm restore --archive-mode=off
docker compose up -d --wait postgres api caddy
```

`deploy/drill/run.sh` rehearses a whole loss on one machine, with a local S3 server and throwaway data. It checks a restore to a moment and to the latest change, row counts, login, encryption, and alerts. It needs Docker, Bash, and curl, and ports 18080 and 18443. Run it after changing anything in `deploy/` or `docker/postgres/init`.
