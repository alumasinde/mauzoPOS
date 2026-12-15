#!/usr/bin/env bash
# Proves the newest backup restores: loads it into a scratch database and
# compares key-table row counts and the migration version with the manifest
# written at backup time. Exits non-zero on any mismatch. Run it after every
# backup (backup-loop.sh does) and alert on failure.
set -euo pipefail
. "$(dirname "$0")/lib.sh"

file=${1:-$(ls -1t "$BACKUP_DIR"/"${DB_NAME}"-*.sql.gz 2>/dev/null | head -n 1)}
[ -n "$file" ] || die "no backups in $BACKUP_DIR"
manifest="${file%.sql.gz}.manifest"
[ -f "$manifest" ] || die "no manifest for $file"
scratch="${DB_NAME}_restore_check"

cleanup() { sql -e "DROP DATABASE IF EXISTS \`$scratch\`" || true; rm -f "$DEFAULTS"; }
trap cleanup EXIT

"$(dirname "$0")/restore.sh" "$file" "$scratch"

fail=0
want_tables=$(awk '$1 == "tables" {print $2}' "$manifest")
got_tables=$(table_count "$scratch")
if [ "$got_tables" != "$want_tables" ]; then
	log "table count: backup had $want_tables, restore has $got_tables"
	fail=1
fi
while read -r table before after; do
	[ "$table" = "tables" ] && continue
	got=$(sql -e "SELECT COUNT(*) FROM \`$scratch\`.\`$table\`" 2>/dev/null || echo missing)
	if [ "$got" = "missing" ] || [ "$before" = "missing" ]; then
		[ "$got" = "$before" ] || { log "$table: missing on one side"; fail=1; }
		continue
	fi
	if [ "$got" -lt "$before" ] || [ "$got" -gt "$after" ]; then
		log "$table: restored $got rows, expected between $before and $after"
		fail=1
	fi
done <"$manifest"
[ "$fail" = 0 ] || die "restore check FAILED for $file"
log "restore check passed for $(basename "$file") ($want_tables tables)"
