#!/bin/sh
set -eu
CDPATH= cd "$(dirname "$0")/.."

if command -v go >/dev/null 2>&1; then
    exec go run ./cmd/demo "$@"
fi
if [ -n "${HOME:-}" ] && [ -x "$HOME/.local/bin/go" ]; then
    exec "$HOME/.local/bin/go" run ./cmd/demo "$@"
fi
printf '%s\n' 'Go не найден. Установите Go 1.27 или добавьте каталог с go в PATH.' >&2
exit 127
