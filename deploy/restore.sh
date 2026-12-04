#!/usr/bin/env bash
# Restore a database dump (and optionally the object-storage mirror).
#   ./deploy/restore.sh deploy/backups/db-20260101T021500Z.dump [--files]
# The backend is stopped during restore. The target database is REPLACED.
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; . ./.env; set +a

DUMP=${1:?usage: restore.sh <dump-file> [--files]}
[ -f "$DUMP" ] || { echo "dump not found: $DUMP"; exit 1; }
read -r -p "This replaces database '${POSTGRES_DB:-projects}'. Type RESTORE to continue: " ok
[ "$ok" = "RESTORE" ] || { echo "aborted"; exit 1; }

docker compose stop backend
docker compose exec -T postgres pg_restore -U "${POSTGRES_USER:-projects}" -d "${POSTGRES_DB:-projects}" --clean --if-exists --no-owner < "$DUMP"

if [ "${2:-}" = "--files" ]; then
  docker run --rm --network projectsystem_default -v "$(realpath "$(dirname "$DUMP")")":/backup \
    -e MC_HOST_dst="http://${S3_ACCESS_KEY}:${S3_SECRET_KEY}@minio:9000" minio/mc:latest \
    mirror --overwrite "/backup/files" "dst/${S3_BUCKET:-project-files}"
fi

docker compose start backend
echo "restore complete"
