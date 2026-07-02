#!/bin/sh
# Start MinIO, wait until ready, create the buckets CARE needs, then keep running.
set -e

minio server /data --console-address ":9001" &
MINIO_PID=$!

echo "[minio] waiting for server..."
until curl -sf http://localhost:9000/minio/health/ready >/dev/null 2>&1; do
	sleep 2
done

# Root credentials come from backend.env (MINIO_ROOT_USER/PASSWORD), randomised
# at setup. Fall back to the S3 key/secret, then to a dev default, so a local
# `docker compose up` without setup still works.
KEY="${MINIO_ROOT_USER:-${BUCKET_KEY:-minioadmin}}"
SECRET="${MINIO_ROOT_PASSWORD:-${BUCKET_SECRET:-minioadmin}}"

mc alias set local http://localhost:9000 "$KEY" "$SECRET"
mc mb -p local/patient-bucket || true
mc mb -p local/facility-bucket || true
# facility-bucket holds non-sensitive public assets (logos). READ-ONLY for
# anonymous clients — `public` would also allow unauthenticated UPLOADS, letting
# any device on the WiFi fill the disk or stage content in the clinic's store.
mc anonymous set download local/facility-bucket || true
echo "[minio] buckets ready"

wait "$MINIO_PID"
