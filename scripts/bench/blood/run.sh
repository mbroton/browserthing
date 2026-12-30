set -eu
test -f website/dist/docs/scaling/index.html
export COMPOSE_PROJECT_NAME="bt-measure-$$"
export COMPOSE_FILE=docker-compose.blood.yaml:scripts/bench/blood/local.yaml
case "$*" in
  ""|--matched) ;;
  *) echo "Usage: sh $0 [--matched]" >&2; exit 2 ;;
esac
BLOOD_BINARY=$(mktemp)
export BLOOD_BINARY
trap 'docker compose down -v >&2; rm -f "$BLOOD_BINARY"' EXIT
docker compose build >&2
if [ "${1:-}" = --matched ]; then
  docker compose run --no-deps --rm -T --entrypoint cat worker-blood /usr/local/bin/blood-browser > "$BLOOD_BINARY"
  chmod 755 "$BLOOD_BINARY"
  export COMPOSE_FILE="$COMPOSE_FILE:scripts/bench/blood/matched.yaml"
  docker compose build worker-blood >&2
fi
failed=0
for run in 1 2 3; do
  docker compose up -d --wait >&2
  node scripts/bench/blood.js "$run" || failed=1
  for service in worker worker-blood; do
    id=$(docker compose ps -q "$service")
    restarts=$(docker inspect -f '{{.RestartCount}}' "$id")
    test "$restarts" = 0 || failed=1
    docker compose exec -T "$service" sh -ec '
      cd /sys/fs/cgroup
      kills=$(grep "^oom_kill " memory.events | cut -d" " -f2)
      printf "{\"run\":%s,\"service\":\"%s\",\"restarts\":%s,\"peakBytes\":%s,\"cpuUs\":%s,\"oomKills\":%s}\n" \
        "$1" "$2" "$3" "$(cat memory.peak)" "$(grep "^usage_usec " cpu.stat | cut -d" " -f2)" "$kills"
      test "$kills" = 0
    ' sh "$run" "$service" "$restarts" || failed=1
  done
  docker compose down -v >&2
done
exit "$failed"
