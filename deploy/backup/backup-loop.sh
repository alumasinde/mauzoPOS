#!/usr/bin/env bash
# Container entrypoint: a backup every day at BACKUP_AT (HH:MM, UTC; default
# 23:30 = 02:30 Nairobi), each followed by a restore check. A failure is
# logged and retried at the next run; the loop keeps going.
set -uo pipefail
dir=$(dirname "$0")
: "${BACKUP_AT:=23:30}"

while true; do
	now=$(date -u +%s)
	next=$(date -u -d "today $BACKUP_AT" +%s)
	[ "$next" -le "$now" ] && next=$(date -u -d "tomorrow $BACKUP_AT" +%s)
	echo "next backup at $(date -u -d "@$next" +%Y-%m-%dT%H:%MZ)" >&2
	sleep $((next - now))
	if "$dir/backup.sh" && "$dir/verify-restore.sh"; then
		echo "backup cycle ok" >&2
	else
		echo "BACKUP CYCLE FAILED" >&2
	fi
done
