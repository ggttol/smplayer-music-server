#!/bin/sh
# Container entrypoint:
#  - optionally schedule daily SQLite backups at 04:17 (TZ controls local time)
#  - run smplayer serve as PID 1 via exec
set -u

CONF="${SMPLAYER_CONFIG:-/config/config.json}"
BACKUP_KEEP="${BACKUP_KEEP:-14}"
BACKUP_DIR="${BACKUP_DIR:-/data/backup}"

if [ ! -f "$CONF" ]; then
	echo "smplayer: config file not found at $CONF" >&2
	echo "smplayer: copy config.example.json to ./config/config.json before starting." >&2
	exit 1
fi

if [ "$BACKUP_KEEP" -gt 0 ] 2>/dev/null; then
	# Catch up shortly after startup if the newest backup is older than 24 hours.
	if [ -z "$(find "$BACKUP_DIR" -name 'smplayer-*.db' -mmin -1440 2>/dev/null | head -1)" ]; then
		(sleep 120; smplayer backup -config "$CONF" -keep "$BACKUP_KEEP" || echo "smplayer: startup backup failed" >&2) &
	fi
	# Daily snapshot at 04:17 local time.
	(while :; do
		now=$(date +%s)
		next=$(date -d "04:17" +%s)
		[ "$next" -le "$now" ] && next=$(date -d "tomorrow 04:17" +%s)
		sleep $((next - now))
		smplayer backup -config "$CONF" -keep "$BACKUP_KEEP" || echo "smplayer: daily backup failed" >&2
	done) &
fi

exec smplayer serve -config "$CONF"
