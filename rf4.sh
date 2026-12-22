#!/usr/bin/env bash
# Équivalent de rf4.cmd pour Linux et macOS. Nécessite Go 1.21 ou plus récent :
# Go télécharge lui-même la version exacte demandée par le projet.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ctl="$root/local/bin/rf4ctl"
if [[ "${1:-}" == compiler || ! -x "$ctl" ]]; then
  command -v go >/dev/null || { echo "Go est nécessaire : https://go.dev/dl/" >&2; exit 1; }
  echo "Compilation du serveur (quelques minutes la première fois)..."
  (cd "$root/serveur" && CGO_ENABLED=0 go build -trimpath -o "$ctl" ./cmd/rf4ctl)
  [[ "${1:-}" == compiler ]] && exit 0
fi
exec "$ctl" "$@"
