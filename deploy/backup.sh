#!/usr/bin/env bash
# Nightly backup: PostgreSQL (custom-format dump) + object storage (MinIO mirror).
# Install via cron:  15 2 * * * /opt/projectsystem/deploy/backup.sh >> /var/log/projectsystem-backup.log 2>&1
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; . ./.env; set +a

STAMP=$(date -u +%Y%m%dT%H%M%SZ)
DEST=${BACKUP_DIR:-./deploy/backups}
KEEP_DAYS=${BACKUP_KEEP_DAYS:-14}
mkdir -p "$DEST"

echo "[$STAMP] dumping database"
docker compose exec -T postgres pg_dump -U "${POSTGRES_USER:-projects}" -d "${POSTGRES_DB:-projects}" --format=custom --no-owner \
  > "$DEST/db-$STAMP.dump"

echo "[$STAMP] mirroring object storage"
docker run --rm --network projectsystem_default -v "$(realpath "$DEST")":/backup \
  -e MC_HOST_src="http://${S3_ACCESS_KEY}:${S3_SECRET_KEY}@minio:9000" minio/mc:latest \
  mirror --overwrite --remove "src/${S3_BUCKET:-project-files}" "/backup/files"

echo "[$STAMP] pruning dumps older than ${KEEP_DAYS} days"
find "$DEST" -maxdepth 1 -name 'db-*.dump' -mtime +"$KEEP_DAYS" -print -delete

echo "[$STAMP] done. Copy $DEST off-site (e.g. rclone/restic to another provider)."
