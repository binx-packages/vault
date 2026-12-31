#!/bin/sh
# The same work with this package, and with HashiCorp's own library for Go and the crate
# vaultrs for Rust, against one pretend Vault on this computer. Five runs each, taking
# turns: the best and the middle one are kept. About two minutes, after building. Needs Go,
# Rust and python3.
# BINX=another-binx ./run.sh builds with another compiler.
#
# Nothing reaches a real Vault, and no token of this computer is read: the home folder is
# an empty one, and everything that isn't local goes to a proxy where nobody listens.
set -eu
cd "$(dirname "$0")"

binx=${BINX:-binx}
dir=$(mktemp -d)
server=
trap '[ -z "$server" ] || { kill "$server"; wait "$server" 2>/dev/null || true; }; rm -rf "$dir"' EXIT

$binx build speed.bx -o "$dir/speed" >/dev/null
$binx build --unchecked speed.bx -o "$dir/tuned" >/dev/null
(cd go && nice go build -p 2 -o "$dir/go" .)
(cd server && nice go build -o "$dir/server" main.go)
(cd rust && nice cargo build -j2 --release --quiet --target-dir "${CARGO_TARGET_DIR:-$dir/target}")
rust=${CARGO_TARGET_DIR:-$dir/target}/release/vaultbench

mkdir "$dir/home"
export HOME="$dir/home"
export HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9
export HTTP_PROXY=http://127.0.0.1:9 http_proxy=http://127.0.0.1:9
export NO_PROXY=127.0.0.1 no_proxy=127.0.0.1

"$dir/server" > "$dir/port" &
server=$!
while [ ! -s "$dir/port" ]; do sleep 0.1; done
BENCH_PORT=$(cat "$dir/port")
export BENCH_PORT

uptime
for turn in ${TURNS:-1 2 3 4 5}; do
  "$dir/speed" >> "$dir/all.txt"
  "$dir/tuned" | sed 's/|vault|/|vault (tuned)|/' >> "$dir/all.txt"
  "$rust" >> "$dir/all.txt"
  "$dir/go" >> "$dir/all.txt"
done
uptime

python3 - "$dir/all.txt" <<'P'
import statistics, sys
times, answers = {}, {}
for line in open(sys.argv[1]):
    what, who, time, answer = line.strip().split("|")
    times.setdefault((what, who), []).append(float(time))
    answers.setdefault(what, set()).add(answer)
names = ["vault", "vault (tuned)", "Go", "Rust"]
def show(t):
    return f"{t:,.0f}" if t >= 100 else f"{t:.1f}" if t >= 1 else f"{t:.2f}"
def cell(t):
    return f"{show(min(t))} ({show(statistics.median(t))})" if t else "-"
print("| microseconds each, best (middle) | " + " | ".join(names) + " |")
print("|---" * (len(names) + 1) + "|")
for what in dict.fromkeys(w for w, _ in times):
    print(f"| {what} | " + " | ".join(cell(times.get((what, n), [])) for n in names) + " |")
    if len(answers[what]) > 1:
        print(f"!! {what}: not the same answers: {answers[what]}")
P
