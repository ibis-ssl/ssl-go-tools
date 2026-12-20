#!/usr/bin/env bash
# Exercise the shipped entrypoint, UID and /data without host networking or GHCR.
set -euo pipefail
shopt -s nullglob
image=${1:?usage: check-recorder-image.sh IMAGE}
work=$(mktemp -d)
id=
cleanup() {
  if [[ -n "$id" ]]; then docker rm -f "$id" >/dev/null; fi
  rm -rf "$work"
}
trap cleanup EXIT

for mode in official feedback; do
  args=()
  mount=()
  count=1
  if [[ $mode == feedback ]]; then
    mount=(--mount "type=bind,src=$PWD/cmd/ssl-log-recorder/feedback.example.json,dst=/feedback.json,readonly")
    args=(-feedback-config /feedback.json)
    count=2
  fi
  id=$(docker run -d "${mount[@]}" "$image" "${args[@]}")
  ready=false
  for ((n=0; n<60; n++)); do
    if [[ $(docker logs "$id" 2>&1) == *"Recording "* ]]; then ready=true; break; fi
    if [[ $(docker inspect -f '{{.State.Running}}' "$id") != true ]]; then break; fi
    sleep 0.5
  done
  if [[ $ready != true ]]; then docker logs "$id"; exit 1; fi
  docker stop --time 15 "$id" >/dev/null
  [[ $(docker inspect -f '{{.State.ExitCode}}' "$id") == 0 ]]
  mkdir "$work/$mode"
  docker cp "$id:/data/." "$work/$mode/"
  files=("$work/$mode/"*)
  logs=("$work/$mode/"*.log.gz)
  [[ ${#files[@]} == "$count" && ${#logs[@]} == 1 ]]
  gzip -t "${logs[0]}"
  if [[ $mode == feedback ]]; then test -s "${logs[0]%.log.gz}.feedback"; fi
  docker rm "$id" >/dev/null
  id=
done
