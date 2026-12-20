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

for mode in default official official-env feedback; do
  args=()
  mount=()
  network=()
  env_args=()
  count=2
  if [[ $mode == default ]]; then
    network=(--network none) # do not send real CM4 subscriptions out of the smoke test
  elif [[ $mode == official ]]; then
    args=(-feedback-enabled=false)
    count=1
  elif [[ $mode == official-env ]]; then
    env_args=(-e SSL_LOG_RECORDER_FEEDBACK_ENABLED=false)
    args=(-feedback-config /not-mounted.json)
    count=1
  elif [[ $mode == feedback ]]; then
    mount=(--mount "type=bind,src=$PWD/cmd/ssl-log-recorder/feedback.example.json,dst=/feedback.json,readonly")
    args=(-feedback-config /feedback.json)
  fi
  id=$(docker run -d "${env_args[@]}" "${network[@]}" "${mount[@]}" "$image" "${args[@]}")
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
  if [[ $count == 2 ]]; then test -s "${logs[0]%.log.gz}.feedback"; fi
  docker rm "$id" >/dev/null
  id=
done
