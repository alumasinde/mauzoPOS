#!/usr/bin/env bash
# Shared helpers for the backup scripts. Credentials go through a private
# option file, never the command line (where `ps` would show them).
set -euo pipefail

: "${DB_HOST:=127.0.0.1}"
: "${DB_PORT:=3306}"
: "${DB_USER:?DB_USER is required}"
: "${DB_PASSWORD:?DB_PASSWORD is required}"
: "${DB_NAME:?DB_NAME is required}"
: "${BACKUP_DIR:=/backups}"

log() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" >&2; }
die() { log "ERROR: $*"; exit 1; }

# Client binaries: MariaDB names first, MySQL fallbacks.
DUMP=$(command -v mariadb-dump || command -v mysqldump || true)
CLIENT=$(command -v mariadb || command -v mysql || true)
[ -n "$DUMP" ] || die "mariadb-dump / mysqldump not found"
[ -n "$CLIENT" ] || die "mariadb / mysql client not found"

DEFAULTS=$(mktemp)
chmod 600 "$DEFAULTS"
trap 'rm -f "$DEFAULTS"' EXIT
cat >"$DEFAULTS" <<CNF
[client]
host=$DB_HOST
port=$DB_PORT
user=$DB_USER
password=$DB_PASSWORD
default-character-set=utf8mb4
CNF

sql() { "$CLIENT" --defaults-extra-file="$DEFAULTS" --batch --skip-column-names "$@"; }

# Tables a restore must bring back. They only grow in normal use, so a
# good restore holds at least the rows counted before the dump started and
# at most those counted after it finished (the dump's snapshot lies between).
KEY_TABLES="tenants users products sales sale_items sale_payments stock_movements pos_terminals schema_migrations"
counts() {
	local db=$1 t
	for t in $KEY_TABLES; do
		printf '%s %s\n' "$t" "$(sql -e "SELECT COUNT(*) FROM \`$db\`.\`$t\`" 2>/dev/null || echo missing)"
	done
}
table_count() {
	sql -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = '$1' AND table_type = 'BASE TABLE'"
}
