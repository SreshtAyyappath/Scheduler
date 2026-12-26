#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ -d "$HOME/.nvm/versions/node/v24.22.1/bin" ]; then
  export PATH="$HOME/.nvm/versions/node/v24.22.1/bin:$PATH"
fi
export GOCACHE="$PWD/.local-go"
test -f .env || scripts/configure.sh
export MASTER_KEY_1="$(sed -n 's/^MASTER_KEY_1=//p' .env)"
export EXECUTE_ORIGIN="$(sed -n 's/^EXECUTE_ORIGIN=//p' .env)"
export OPENAI_MODEL="$(sed -n 's/^OPENAI_MODEL=//p' .env)"
export MAX_TOKENS="$(sed -n 's/^MAX_TOKENS=//p' .env)"
export DEV_FILE="$PWD/.local-calendar.json"
export ORIGIN=http://localhost:8787 LISTEN=127.0.0.1:8787
test -z "${DATABASE_URL:-}" || { echo "Unset DATABASE_URL for file mode" >&2; exit 1; }
test -x node_modules/.bin/vite || npm ci --no-audit
npm run build >.local-build 2>&1 || { cat .local-build >&2; exit 1; }
go build -o scheduler .
if [ ! -e "$DEV_FILE" ] || [ "${1:-}" = invite ]; then ./scheduler invite; fi
exec ./scheduler
