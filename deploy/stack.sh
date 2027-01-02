#!/bin/sh
set -eu
group=${1:-base}
if [ "$#" -gt 0 ]; then shift; fi
export KF_MONITOR_TARGETS=api
if [ "$group" = full ]; then export KF_MONITOR_TARGETS=full; fi
case "$group" in
  media|full) export KF_MEDIA=minio ;;
  *) export KF_MEDIA= ;;
esac
case "$group" in
  base|media|observe) export KNOWFLOW_EVENT_MODE=inline KNOWFLOW_REACTION_MODE=sync ;;
  events|search|full) export KNOWFLOW_EVENT_MODE=cdc KNOWFLOW_REACTION_MODE=kafka ;;
  *) echo 'Use base, media, events, search, observe or full' >&2; exit 2 ;;
esac
case "$group" in
  search|full) export KNOWFLOW_ES_URL=http://elastic:9200 ;;
  *) export KNOWFLOW_ES_URL= ;;
esac
if command -v docker-compose >/dev/null; then
  exec docker-compose --project-name "${KF_PROJECT:-knowflow}" --env-file .local/compose.env --profile "$group" "$@"
else
  exec docker compose --project-name "${KF_PROJECT:-knowflow}" --env-file .local/compose.env --profile "$group" "$@"
fi
