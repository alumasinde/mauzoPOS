#!/usr/bin/env bash
# Upgrades a running Mauzo server, safely:
#   1. backs the database up (and checks the backup restores),
#   2. builds — or pulls, with IMAGE_PREFIX set — the new images,
#   3. applies migrations, restarts the services, waits for the API.
# If the API does not come back healthy, the previous images are still
# tagged and the pre-update backup is named in the output.
#
#   cd deploy && ./update.sh            (uses .env.production)
set -euo pipefail
cd "$(dirname "$0")"
ENV_FILE=${ENV_FILE:-.env.production}
[ -f "$ENV_FILE" ] || { echo "missing $ENV_FILE (copy env.production.example)"; exit 1; }
dc() { docker compose --env-file "$ENV_FILE" "$@"; }

echo "== 1/4 backup before the upgrade"
backup=$(dc run --rm -T --entrypoint /backup/backup.sh backup | tail -n 1)
dc run --rm -T --entrypoint /backup/verify-restore.sh backup "$backup"
echo "   pre-update backup: $backup"

echo "== 2/4 images"
if grep -q '^IMAGE_PREFIX=..*' "$ENV_FILE"; then
	dc pull migrate api worker web
else
	dc build migrate api worker web
fi

echo "== 3/4 migrate + restart"
dc up -d --remove-orphans

echo "== 4/4 waiting for the API"
for _ in $(seq 1 60); do
	state=$(docker inspect -f '{{.State.Health.Status}}' "$(dc ps -q api)" 2>/dev/null || echo starting)
	if [ "$state" = "healthy" ]; then
		echo "API healthy — update complete."
		exit 0
	fi
	sleep 2
done
echo "API did not become healthy. Logs: docker compose logs api migrate"
echo "To roll back the data (stop api + worker first):"
echo "  docker compose --env-file $ENV_FILE run --rm -e RESTORE_FORCE=1 --entrypoint /backup/restore.sh backup $backup"
exit 1
