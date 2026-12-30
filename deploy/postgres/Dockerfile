# PostgreSQL 16 with pgBackRest, used by the `postgres`, `backup`, and
# `restore` services. Debian, not Alpine: PGDG packages pgBackRest for it.
FROM postgres:16-bookworm

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl jq pgbackrest \
 && rm -rf /var/lib/apt/lists/*

COPY docker/postgres/init/ /docker-entrypoint-initdb.d/
COPY deploy/postgres/postgresql.conf /etc/postgresql/postgresql.conf
COPY deploy/postgres/pgbackrest.conf /etc/pgbackrest/pgbackrest.conf
COPY --chmod=0755 deploy/postgres/kipu-backup /usr/local/bin/kipu-backup
