#!/bin/sh
# Daily backup sidecar: dump the database + snapshot the uploaded files into
# /backups (mounted to your chosen folder), then prune old DAILY backups.
#
# Data-safety rules this script follows:
#  - Write to *.partial and rename only after the artifact is proven good, so a
#    failed/interrupted run can never masquerade as a restorable backup.
#  - Prune old backups ONLY after a new one succeeds — otherwise weeks of silent
#    failures + time-based retention would delete the last good backup.
#  - Never prune manual "Backup now" dumps (care-manual-*) — those are keep-forever.
#  - Write a machine-readable status.json the desktop app reads to show backup
#    health (so a stuck backup is visible, not buried in container logs).
set -u

BACKUP_DIR=/backups
MINIO_DIR=/minio-data
STATUS="$BACKUP_DIR/status.json"
RET="${DB_BACKUP_RETENTION_PERIOD:-14}"
DB_HOST="${POSTGRES_HOST:-db}"
DB_PORT="${POSTGRES_PORT:-5432}"
DB_USER="${POSTGRES_USER:-postgres}"
DB_NAME="${POSTGRES_DB:-care}"
export PGPASSWORD="${POSTGRES_PASSWORD:-postgres}"

# write_status <ok|fail> <message>
write_status() {
	printf '{"last_run":"%s","status":"%s","message":"%s","retention_days":%s}\n' \
		"$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" "$2" "$RET" > "$STATUS" 2>/dev/null || true
}

run_backup() {
	ts=$(date +%Y%m%d-%H%M%S)
	dump="$BACKUP_DIR/care-$ts.dump"
	files="$BACKUP_DIR/files-$ts.tar.gz"

	echo "[backup] $ts pg_dump $DB_NAME"
	if ! pg_dump -h "$DB_HOST" -p "$DB_PORT" -U "$DB_USER" -d "$DB_NAME" -Fc -f "$dump.partial"; then
		echo "[backup] pg_dump FAILED"
		rm -f "$dump.partial"
		return 1
	fi
	# Prove the dump is readable before we trust it (catches truncation/corruption).
	if ! pg_restore --list "$dump.partial" >/dev/null 2>&1; then
		echo "[backup] dump failed verification (pg_restore --list)"
		rm -f "$dump.partial"
		return 1
	fi
	mv "$dump.partial" "$dump"

	if [ -d "$MINIO_DIR" ]; then
		echo "[backup] $ts snapshot uploaded files"
		# The live MinIO dir may change mid-read; capture warnings instead of
		# discarding them, and only publish the archive if tar exits clean.
		if tar -czf "$files.partial" -C "$MINIO_DIR" . 2>/tmp/tar.err; then
			mv "$files.partial" "$files"
		else
			echo "[backup] files archive FAILED (see below); DB dump kept"
			cat /tmp/tar.err 2>/dev/null || true
			rm -f "$files.partial"
		fi
	fi

	# Prune ONLY daily dumps/archives older than the window — never care-manual-*.
	find "$BACKUP_DIR" -maxdepth 1 -name 'care-2*.dump' -mtime +"$RET" -delete 2>/dev/null || true
	find "$BACKUP_DIR" -maxdepth 1 -name 'files-2*.tar.gz' -mtime +"$RET" -delete 2>/dev/null || true
	echo "[backup] done (daily retention ${RET}d; manual dumps kept)"
	return 0
}

echo "[backup] sidecar started; backups → $BACKUP_DIR (retention ${RET}d)"
while true; do
	if run_backup; then
		write_status ok "backup completed"
	else
		write_status fail "backup failed — will retry next cycle"
		echo "[backup] FAILED — will retry next cycle"
	fi
	sleep 86400
done
