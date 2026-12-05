#!/usr/bin/env bash
# FanZheSou WSL development checks and builds.
#
# Usage (from Windows):
#   wsl bash -lc "cd /mnt/d/projects/fanzhesou && bash scripts/dev-wsl.sh all"
#   wsl bash -lc "cd /mnt/d/projects/fanzhesou && bash scripts/dev-wsl.sh race"
#
# Commands:
#   fmt        gofmt -l check (fails if any file needs formatting)
#   fmt-write  gofmt -w cmd internal
#   vet        go vet ./...
#   test       go test ./...
#   race       CGO_ENABLED=1 go test -race ./...
#   win        build bin/fanzhesou.exe (GOOS=windows)
#   linux      build bin/fanzhesou-linux-amd64 (GOOS=linux)
#   all        fmt + vet + test + win
#   ci         fmt + vet + test + race + win
#   help       this text
#
# This script never reads or prints .env values.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

CMD="${1:-all}"

if ! command -v go >/dev/null 2>&1; then
  echo "ERROR: go not found in WSL PATH. Install Go 1.23+." >&2
  exit 1
fi

GOVERSION="$(go version)"
echo "== FanZheSou dev (WSL) =="
echo "root: $ROOT"
echo "go:   $GOVERSION"
echo

run_fmt() {
  local files
  files="$(gofmt -l cmd internal)"
  if [[ -n "$files" ]]; then
    echo "ERROR: gofmt needed for:" >&2
    echo "$files" >&2
    echo "Run: bash scripts/dev-wsl.sh fmt-write" >&2
    return 1
  fi
  echo "fmt: ok"
}

run_fmt_write() {
  gofmt -w cmd internal
  echo "fmt-write: done"
}

run_vet() {
  go vet ./...
  echo "vet: ok"
}

run_test() {
  go test ./...
  echo "test: ok"
}

run_race() {
  if ! command -v gcc >/dev/null 2>&1; then
    echo "ERROR: gcc not found; go test -race needs CGO." >&2
    echo "Install build-essential inside WSL, then retry." >&2
    return 1
  fi
  CGO_ENABLED=1 go test -race ./...
  echo "race: ok"
}

run_win() {
  mkdir -p bin
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou.exe ./cmd/server
  echo "win: bin/fanzhesou.exe"
}

run_linux() {
  mkdir -p bin
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/fanzhesou-linux-amd64 ./cmd/server
  echo "linux: bin/fanzhesou-linux-amd64"
}

case "$CMD" in
  fmt)        run_fmt ;;
  fmt-write)  run_fmt_write ;;
  vet)        run_vet ;;
  test)       run_test ;;
  race)       run_race ;;
  win)        run_win ;;
  linux)      run_linux ;;
  all)        run_fmt; run_vet; run_test; run_win ;;
  ci)         run_fmt; run_vet; run_test; run_race; run_win ;;
  help|-h|--help)
    sed -n '2,24p' "$0"
    ;;
  *)
    echo "Unknown command: $CMD" >&2
    echo "Use: fmt | fmt-write | vet | test | race | win | linux | all | ci" >&2
    exit 2
    ;;
esac

echo
echo "== done: $CMD =="
