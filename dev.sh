#!/usr/bin/env sh
# Mauzo POS: one command to run everything.  ./dev.sh | ./dev.sh build | ./dev.sh doctor | ./dev.sh -h
set -e
cd "$(dirname "$0")/backend"
exec go run ./cmd/dev "$@"
