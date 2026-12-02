#!/usr/bin/env bash
# Runs the users API's servers (../README.md) under load/main.go: each
# scenario on each server, interleaved, RUNS times, with the server
# pinned to SERVER_CPUS and the load generator to LOAD_CPUS. One JSON
# line per run on stdout.
#
#   bench/server/run.sh BIN_DIR [label]
#
# BIN_DIR holds roc-server, go-server, zig-server, bun-server, asuka-server
# and load.
set -euo pipefail
bin=${1:?BIN_DIR}
label=${2:-run}
SERVER_CPUS=${SERVER_CPUS:-0-3}
LOAD_CPUS=${LOAD_CPUS:-4-7,12-15}
RUNS=${RUNS:-3}
DUR=${DUR:-5s}
WARM=${WARM:-1s}
CONNS=${CONNS:-64}
SERVERS=${SERVERS:-roc go zig bun asuka}
SCENARIOS=${SCENARIOS:-mix user list create page health}

declare -A port=([roc]=19081 [go]=19082 [asuka]=19083 [zig]=19084 [bun]=19085)
declare -A pid=()
for s in $SERVERS; do
  PORT=${port[$s]} taskset -c "$SERVER_CPUS" "$bin/$s-server" >/dev/null 2>&1 &
  pid[$s]=$!
done
trap 'kill ${pid[*]} 2>/dev/null || true' EXIT
sleep 1

mixOf() {
  case $1 in
    mix) echo "user=35,list=25,create=20,page=20" ;;
    *) echo "$1=1" ;;
  esac
}

for run in $(seq 1 "$RUNS"); do
  for sc in $SCENARIOS; do
    for s in $SERVERS; do
      out=$(taskset -c "$LOAD_CPUS" "$bin/load" -url "http://127.0.0.1:${port[$s]}" -c "$CONNS" -d "$DUR" -warm "$WARM" -mix "$(mixOf "$sc")" -pid "${pid[$s]}")
      echo "{\"label\":\"$label\",\"server\":\"$s\",\"scenario\":\"$sc\",\"run\":$run,\"cpus\":\"$SERVER_CPUS\",\"result\":$out}"
    done
  done
done
