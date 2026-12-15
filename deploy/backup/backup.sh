#!/usr/bin/env bash
# Consistent online backup of the Mauzo database (+ uploaded images).
#
#   DB_HOST DB_PORT DB_USER DB_PASSWORD DB_NAME   connection (required)
#   BACKUP_DIR=/backups        where dumps go
#   BACKUP_KEEP_DAYS=14        older dumps are deleted after a good backup
#   UPLOAD_DIR=/data/uploads   product images to archive with the dump (optional)
#   BACKUP_COPY_CMD            optional off-site copy, run with the file path
#                              as $1 (e.g. rclone copy "$1" remote:mauzo)
#
# Writes <name>.sql.gz, its .sha256 and a .manifest (table count and key-table
# row counts, what verify-restore.sh checks). A dump is only kept if complete.
set -euo pipefail
. "$(dirname "$0")/lib.sh"

: "${BACKUP_KEEP_DAYS:=14}"
mkdir -p "$BACKUP_DIR"
stamp=$(date -u +%Y%m%dT%H%M%SZ)
base="$BACKUP_DIR/${DB_NAME}-${stamp}"
tmp="$base.sql.gz.partial"

log "backing up $DB_NAME@$DB_HOST to $base.sql.gz"
counts "$DB_NAME" >"$base.before"
# --single-transaction: a consistent snapshot of InnoDB without locking tills out.
"$DUMP" --defaults-extra-file="$DEFAULTS" --single-transaction --quick --routines --triggers \
	--events --hex-blob --no-tablespaces --databases "$DB_NAME" | gzip -6 >"$tmp"
gzip -t "$tmp" || die "dump is not a valid gzip"
zcat "$tmp" | tail -n 1 | grep -q "Dump completed" || die "dump did not complete"
mv "$tmp" "$base.sql.gz"
# Manifest: table count, then "table rows_before rows_after" per key table.
{
	echo "tables $(table_count "$DB_NAME")"
	join <(sort "$base.before") <(counts "$DB_NAME" | sort)
} >"$base.manifest"
rm -f "$base.before"
(cd "$BACKUP_DIR" && sha256sum "$(basename "$base.sql.gz")" >"$(basename "$base.sql.gz").sha256")

if [ -n "${UPLOAD_DIR:-}" ] && [ -d "$UPLOAD_DIR" ]; then
	tar -czf "$base.uploads.tar.gz.partial" -C "$UPLOAD_DIR" .
	mv "$base.uploads.tar.gz.partial" "$base.uploads.tar.gz"
fi

if [ -n "${BACKUP_COPY_CMD:-}" ]; then
	for f in "$base".*; do
		bash -c "$BACKUP_COPY_CMD" _ "$f" || die "off-site copy failed for $f"
	done
fi

# Retention: only after this backup succeeded.
find "$BACKUP_DIR" -maxdepth 1 -name "${DB_NAME}-*" -type f -mtime +"$BACKUP_KEEP_DAYS" -print -delete |
	sed 's/^/pruned /' >&2 || true
log "backup ok: $(du -h "$base.sql.gz" | cut -f1)"
echo "$base.sql.gz"
