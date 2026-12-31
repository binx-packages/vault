#!/bin/sh
# Every test, with a report of the lines that none reaches: all of them must be.
# Nothing here may reach a real Vault: whatever a test forgot to pretend goes to a
# proxy where nobody listens.
set -eu
cd "$(dirname "$0")"

# The packages it uses come first, while the network is there.
binx check vault.bx

export HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9
export HTTP_PROXY=http://127.0.0.1:9 http_proxy=http://127.0.0.1:9
export NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost

binx test tests --coverage --min 100 --timeout 120 "$@"
