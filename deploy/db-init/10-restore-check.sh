#!/bin/bash
# Runs once, when the database volume is first created: lets the app user
# create the scratch database the nightly restore check loads backups into.
set -euo pipefail
mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" <<SQL
GRANT ALL ON \`${MARIADB_DATABASE}_restore_check\`.* TO '${MARIADB_USER}'@'%';
FLUSH PRIVILEGES;
SQL
