#!/usr/bin/env bash
# Restores a backup into a database.
#
#   restore.sh <file.sql.gz> [target_db]      target defaults to DB_NAME
#
# Restoring over the live database needs RESTORE_FORCE=1 (stop the API and
# worker first). The checksum is verified before anything is touched.
set -euo pipefail
. "$(dirname "$0")/lib.sh"

file=${1:?usage: restore.sh <file.sql.gz> [target_db]}
target=${2:-$DB_NAME}
[ -f "$file" ] || die "no such file: $file"
if [ -f "$file.sha256" ]; then
	(cd "$(dirname "$file")" && sha256sum -c --quiet "$(basename "$file").sha256") || die "checksum mismatch: $file"
fi
if [ "$target" = "$DB_NAME" ] && [ "${RESTORE_FORCE:-}" != "1" ]; then
	die "refusing to overwrite the live database $DB_NAME — set RESTORE_FORCE=1 (with the API stopped)"
fi
case "$target" in *[!A-Za-z0-9_]*) die "invalid database name: $target" ;; esac

log "restoring $file into $target"
sql -e "DROP DATABASE IF EXISTS \`$target\`; CREATE DATABASE \`$target\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
# The dump names its own database (USE `db`): point it at the target.
zcat "$file" | sed -e "s/^USE \`$DB_NAME\`;/USE \`$target\`;/" \
	-e "/^CREATE DATABASE /d" | sql "$target"
log "restore ok"
