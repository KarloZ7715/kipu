#!/usr/bin/env bash
# Rehearses losing the production server, on this machine only:
#
#   1. Starts the production services against a local S3 server.
#   2. Opens a business, loads products, and takes a backup.
#   3. Records the time and row counts, then makes a "mistake".
#   4. Deletes the server and restores into empty volumes: first to the moment
#      before the mistake, then to the latest change.
#   5. Compares row counts, logs in, and checks encryption and alerts.
#
# Usage: deploy/drill/run.sh   (KEEP=1 leaves everything running)
set -euo pipefail
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1 # Git Bash would rewrite container paths.

readonly products="${PRODUCTS:-20000}"
readonly site=https://localhost:18443
readonly email=drill@example.com password='drill-password-1'

storage() { docker compose --env-file drill/drill.env -f drill/compose.storage.yml "$@"; }
kipu() { docker compose -p kipu-drill --env-file drill/drill.env -f compose.yml -f drill/compose.override.yml "$@"; }
sql() { kipu exec -T -u postgres postgres psql -XAtq -v ON_ERROR_STOP=1 -d kipu "$@"; }
step() { printf '\n== %s\n' "$*"; }
fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

cleanup() {
  if [[ "${KEEP:-}" != 1 ]]; then
    kipu --profile ops --profile restore down -v --remove-orphans >/dev/null 2>&1 || true
    storage down -v --remove-orphans >/dev/null 2>&1 || true
  fi
}

wait_for() { # $1: seconds, $2: what, rest: command
  local deadline=$((SECONDS + $1)) what=$2
  shift 2
  until "$@" >/dev/null 2>&1; do
    ((SECONDS < deadline)) || fail "timed out waiting for $what"
    sleep 1
  done
}

# Exact rows of every table, as the superuser so RLS hides nothing.
row_counts() {
  sql <<'SQL'
SELECT format('SELECT %L, count(*) FROM %I.%I', tablename, schemaname, tablename)
FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'sessions'
ORDER BY tablename \gexec
SQL
}

pings() { storage logs --no-log-prefix monitor 2>&1 | grep -c "\"uri\":\"$1\"" || true; }
more_pings() { (($(pings "$1") > $2)); }
login() {
  curl -fsSk -m 20 -H 'Content-Type: application/json' \
    -d "{\"email\":\"$email\",\"password\":\"$password\"}" "$site/api/auth/login" >/dev/null
}

add_products() { # $1: how many, $2: name prefix
  sql -v n="$1" -v prefix="$2" <<'SQL'
INSERT INTO products (tenant_id, name, base_unit)
SELECT t.id, :'prefix' || ' ' || i, 'unit' FROM tenants t, generate_series(1, :n) i;
SQL
}

# Killed, not stopped: a clean shutdown would archive the last changes.
lose_server() {
  kipu kill >/dev/null 2>&1
  kipu --profile ops --profile restore down -v --remove-orphans >/dev/null 2>&1
}

restore() { # $1: label, rest: pgBackRest options
  local label=$1 started=$SECONDS
  shift
  kipu run --rm -T restore "$@"
  kipu up -d --wait postgres api caddy
  wait_for 120 "recovery to finish" recovered
  echo "$label: serving again after $((SECONDS - started)) s"
}
recovered() { [[ $(sql -c 'SELECT pg_is_in_recovery()') == f ]]; }

trap cleanup EXIT
KEEP='' cleanup

step "Build images and start the server"
kipu --profile ops build --quiet
storage up -d
kipu up -d --wait postgres
kipu run --rm -T migrate
kipu up -d --wait

step "Open a business and load $products products"
link=$(kipu run --rm -T business create -app-url "$site" -legal-name "Drill SAS" \
  -document 900123456 -dv 8 -tax-regime no_responsable -owner-name Drill -owner-email "$email" |
  grep -o "$site/crear-clave[^[:space:]]*")
token=$(sed -n 's/.*#\([^&]*\).*/\1/p' <<<"$link")
curl -fsSk -H 'Content-Type: application/json' \
  -d "{\"email\":\"$email\",\"token\":\"$token\",\"password\":\"$password\"}" "$site/api/auth/password-setup"
login || fail "cannot log in"
add_products "$products" Product

step "Check the site"
[[ $(curl -sk "$site/vender") == *'<div id="root">'* ]] || fail "the app does not load at a deep link"
[[ $(curl -sk -w '%{http_code}' "$site/assets/missing.js") == *404 ]] || fail "a missing asset is not a 404"
cookie=$(curl -fsSki -H 'Content-Type: application/json' -d "{\"email\":\"$email\",\"password\":\"$password\"}" \
  "$site/api/auth/login" | sed -n 's/^[Ss]et-[Cc]ookie: \([^;]*\).*/\1/p')
# Larger than what the API keeps in memory, so it needs a writable /tmp. The
# template has no products: that answer means the file was received and read.
upload=$(curl -fsSk -H "Cookie: $cookie" "$site/api/catalog/import/template?format=xlsx" |
  curl -sk -H "Cookie: $cookie" -F 'file=@-;filename=catalog.xlsx' "$site/api/catalog/import/validate")
[[ $upload == *no_data_rows* ]] || fail "cannot upload a catalog: $upload"
[[ -z $(docker port "$(kipu ps -q postgres)") ]] || fail "PostgreSQL publishes a port"

step "Errors carry no request or statement data into the logs"
marker=drill-pii-marker
# Caddy logs a request only when it fails, so the API has to be down.
kipu stop api >/dev/null 2>&1
[[ $(curl -sk -w '%{http_code}' -H "Referer: $site/?q=$marker" -H "Cookie: other=$marker" \
  "$site/api/suppliers?q=$marker") == *502 ]] || fail "a stopped API is not a 502"
kipu up -d --wait api
# By default PostgreSQL would log the value and the statement with this error.
if sql -c "CREATE TEMP TABLE log_check (v text PRIMARY KEY); INSERT INTO log_check VALUES ('$marker'), ('$marker')" \
  >/dev/null 2>&1; then fail "a duplicate key was accepted"; fi
logs=$(kipu logs --no-log-prefix caddy api postgres 2>&1)
[[ $logs == *'/api/suppliers?REDACTED'* ]] || fail "Caddy did not log the failed request without its query"
[[ $logs == *'duplicate key value'* ]] || fail "PostgreSQL did not log the error"
[[ $logs != *"$marker"* ]] || fail "the logs hold data of a request or a statement"
echo OK

step "Wait for the first full backup and a healthy ping"
wait_for 180 "a healthy ping" more_pings /ping 0
kipu exec -T backup pgbackrest --stanza=kipu info

step "Change data after the backup, then make a mistake"
add_products 500 "After backup"
row_counts >/tmp/kipu-drill-before.$$
sleep 2
target=$(sql -c "SELECT now()")
sleep 2
sql -c "DELETE FROM products WHERE name LIKE 'Product %'"
add_products 7 "After mistake"
row_counts >/tmp/kipu-drill-after.$$
last_change=$(sql -c "SELECT pg_current_wal_lsn()")
archived_last() {
  [[ $(sql -c "SELECT last_archived_wal >= pg_walfile_name('$last_change') FROM pg_stat_archiver") == t ]]
}
started=$SECONDS
wait_for 150 "archive_timeout to ship the last change" archived_last
echo "last change archived after $((SECONDS - started)) s, without a backup or a shutdown"

step "The bucket holds no readable data"
if storage exec -T s3 grep -rqaE 'After backup|Drill SAS|drill@example' /data; then
  fail "found plain text in the bucket"
fi
read_archive() { # $1: encryption key
  kipu run --rm -T -e PGBACKREST_REPO1_CIPHER_PASS="$1" --entrypoint pgbackrest restore \
    --stanza=kipu repo-get archive/kipu/archive.info >/dev/null 2>&1
}
read_archive drill-cipher-pass || fail "the archive does not open with its key"
if read_archive wrong; then fail "the archive opens with the wrong key"; fi
echo OK

step "Alerts"
failures=$(pings /ping/fail)
storage stop s3 >/dev/null 2>&1
wait_for 240 "an alert when the bucket is unreachable" more_pings /ping/fail "$failures"
echo "unreachable bucket: alert sent"
storage start s3 >/dev/null 2>&1
healthy=$(pings /ping)
wait_for 240 "a healthy ping after the bucket is back" more_pings /ping "$healthy"
problems=$(kipu run --rm -T -e DISK_ALERT_PERCENT=0 backup check 2>/dev/null || true)
[[ $problems =~ ^disk\ is\ [0-9]+%\ full$ ]] || fail "a full disk is not the one problem reported: $problems"
echo "disk over its limit: reported"
kipu stop backup >/dev/null 2>&1
healthy=$(pings /ping)
sleep 15
[[ $(pings /ping) == "$healthy" ]] || fail "pings continue with backups off"
echo "backups off: pings stop, so the monitoring service alerts"

step "Lose the server; restore to $target, before the mistake"
lose_server
# archive-mode=off: a rehearsal must never write into the real archive.
restore "Point in time" --archive-mode=off --type=time "--target=$target" --target-action=promote
row_counts | diff /tmp/kipu-drill-before.$$ - || fail "row counts differ from before the mistake"
login || fail "cannot log in after the restore"
echo "row counts match, login works"
problems=$(kipu run --rm -T backup check 2>/dev/null || true)
[[ $problems == *"archive_mode is off"* ]] || fail "a copy that does not archive raises no alert: $problems"

step "Lose the server again; restore to the latest change, as in a real recovery"
lose_server
restore "Latest"
row_counts | diff /tmp/kipu-drill-after.$$ - || fail "row counts differ from the last change"
login || fail "cannot log in after the restore"
echo "row counts match, login works"
cat /tmp/kipu-drill-after.$$ | awk -F'|' '$2 > 0'

step "The recovered server keeps backing up"
healthy=$(pings /ping)
kipu up -d --wait
wait_for 180 "a healthy ping after the recovery" more_pings /ping "$healthy"
kipu exec -T backup kipu-backup backup
kipu exec -T backup pgbackrest --stanza=kipu info

rm -f /tmp/kipu-drill-*.$$
step "Drill passed"
