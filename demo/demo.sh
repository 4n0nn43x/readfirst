#!/usr/bin/env bash
# Readfirst end to end on a local chain, in about a minute.
#
# 1. starts gnodev with Readfirst and a community realm, gno.land/r/alice/tipjar
# 2. shows gnoweb's "Read the code" notice on the tip jar
# 3. registers four staked reviewers, funds a review, draws three of them
# 4. each reviewer seals a verdict with the readfirst CLI, then reveals it
# 5. finalizes, checks the cleared code hash against the chain
# 6. starts gnoweb with -trusted-paths from Readfirst: the notice is gone
#
# Needs gno, gnokey, gnodev, gnoweb (gno v1.8.1) and Go on PATH.
# Usage: demo/demo.sh [--keep]   (--keep leaves both gnoweb running)
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
KEYS="$WORK/keys"
RPC="127.0.0.1:26657"
REALM="gno.land/r/nym-readfirst000/readfirst/v0"
TARGET="gno.land/r/alice/tipjar"
PASS="demo-password"
PIDS=()
export GNOROOT="${GNOROOT:-$(gno env GNOROOT)}"

cleanup() {
	for p in "${PIDS[@]:-}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done
	rm -rf "$WORK"
}
trap cleanup EXIT

step() { printf '\n\033[1m== %s\033[0m\n' "$*"; }

step "Build the readfirst CLI"
(cd "$ROOT" && go build -o "$WORK/readfirst" ./cmd/readfirst)
rf() { HOME="$WORK" "$WORK/readfirst" -chainid dev -remote "http://$RPC" "$@"; }

step "Create keys: an author and four reviewers"
NAMES=(author ada bob cyd dan)
declare -A ADDR NAME_OF
for n in "${NAMES[@]}"; do
	m="$(gnokey generate -home "$KEYS" 2>/dev/null | tail -1)"
	printf '%s\n%s\n%s\n' "$m" "$PASS" "$PASS" | gnokey add -recover -insecure-password-stdin -home "$KEYS" "$n" >/dev/null 2>&1
	a="$(gnokey list -home "$KEYS" | grep " $n (local)" | sed -E 's/.*addr: ([^ ]+).*/\1/' | head -1)"
	ADDR[$n]="$a"
	NAME_OF[$a]="$n"
	echo "  $n $a"
done

step "Start gnodev"
accounts=()
for n in "${NAMES[@]}"; do accounts+=(-add-account "${ADDR[$n]}=10000000000ugnot"); done
gnodev local -C "$ROOT/gno" -extra-root "$ROOT/demo/workspace" -no-web "${accounts[@]}" >"$WORK/gnodev.log" 2>&1 &
PIDS+=($!)
for _ in $(seq 120); do
	curl -sf "http://$RPC/status" >/dev/null 2>&1 && rf status "$TARGET" >/dev/null 2>&1 && break
	sleep 1
done
rf status "$TARGET" >/dev/null || { tail -20 "$WORK/gnodev.log"; exit 1; }
echo "  node up at $RPC"

notice() { # port -> "notice shown" or "no notice"
	local page
	page="$(curl -sf "http://127.0.0.1:$1/r/alice/tipjar")"
	case "$page" in *"Community realm"*) echo "notice shown" ;; *) echo "no notice" ;; esac
}
wait_web() { for _ in $(seq 60); do curl -sf "http://127.0.0.1:$1/" >/dev/null 2>&1 && return; sleep 1; done; }

step "gnoweb with its default trusted list"
gnoweb -remote "$RPC" -chainid dev -bind "127.0.0.1:8888" >"$WORK/gnoweb1.log" 2>&1 &
PIDS+=($!)
wait_web 8888
echo "  http://127.0.0.1:8888/r/alice/tipjar: $(notice 8888)"

GAS="$WORK/gas.tsv"
call() { # key func [gnokey flags...]
	local key="$1" fn="$2"; shift 2
	local out
	out="$(echo "$PASS" | gnokey maketx call -pkgpath "$REALM" -func "$fn" "$@" \
		-gas-fee 10000000ugnot -gas-wanted 50000000 -broadcast -chainid dev -remote "$RPC" \
		-insecure-password-stdin -home "$KEYS" "$key" 2>&1)" || { echo "$out"; return 1; }
	printf '%s\t%s\n' "$fn" "$(echo "$out" | sed -nE 's/^GAS USED: *([0-9]+).*/\1/p')" >>"$GAS"
	echo "  $key $fn: ok"
}

step "Four reviewers stake and register"
for n in ada bob cyd dan; do call "$n" Register -send 1000ugnot -args "$n" -args "https://github.com/$n"; done

step "The author funds a review of $TARGET"
call author RequestReview -send 300ugnot -args "$TARGET" -args "Tip jar, launching next week"
call author Draw -args 1
SEATS=($(rf seats 1))
echo "  drawn: $(for a in "${SEATS[@]}"; do printf '%s ' "${NAME_OF[$a]}"; done)"

step "Each reviewer reads the code and seals a verdict"
rf facts "$TARGET" | sed 's/^/  | /'
CODE="$(rf hash "$TARGET")"
export GNOKEY_ARGS="-home $KEYS -insecure-password-stdin"
for a in "${SEATS[@]}"; do
	n="${NAME_OF[$a]}"
	echo "$PASS" | rf commit -id 1 -reviewer "$a" -verdict clear -code "$CODE" \
		-checklist yyyyyyyyyyyyyyyy -note "Read every function. Tip is guarded, Withdraw is owner-only." \
		-key "$n" -exec >"$WORK/commit-$n.log" 2>&1 || { cat "$WORK/commit-$n.log"; exit 1; }
	printf 'CommitReview\t%s\n' "$(sed -nE 's/^GAS USED: *([0-9]+).*/\1/p' "$WORK/commit-$n.log")" >>"$GAS"
	echo "  $n committed $(sed -nE 's/^commit ([0-9a-f]{12}).*/\1/p' "$WORK/commit-$n.log")..."
done

step "Reveal"
for a in "${SEATS[@]}"; do
	n="${NAME_OF[$a]}"
	echo "$PASS" | rf reveal -id 1 -reviewer "$a" -key "$n" -exec >"$WORK/reveal-$n.log" 2>&1 || { cat "$WORK/reveal-$n.log"; exit 1; }
	printf 'RevealReview\t%s\n' "$(sed -nE 's/^GAS USED: *([0-9]+).*/\1/p' "$WORK/reveal-$n.log")" >>"$GAS"
	echo "  $n revealed: clear"
done
unset GNOKEY_ARGS

step "Finalize"
call ada FinalizeReview -args 1
echo "  status: $(rf status "$TARGET")"
rf verify "$TARGET" | sed 's/^/  /'
LIST="$(rf list)"
echo "  readfirst list: $LIST"

step "gnoweb with -trusted-paths from Readfirst"
gnoweb -remote "$RPC" -chainid dev -bind "127.0.0.1:8889" -trusted-paths "$(rf list -defaults)" >"$WORK/gnoweb2.log" 2>&1 &
PIDS+=($!)
wait_web 8889
echo "  before: http://127.0.0.1:8888/r/alice/tipjar: $(notice 8888)"
echo "  after:  http://127.0.0.1:8889/r/alice/tipjar: $(notice 8889)"

step "Gas used per call"
awk -F'\t' '{s[$1]+=$2; c[$1]++} END {for (k in s) printf "  %-15s %9d\n", k, s[k]/c[k]}' "$GAS" | sort

[ "$(notice 8888)" = "notice shown" ] && [ "$(notice 8889)" = "no notice" ] && [ "$LIST" = "alice/tipjar" ] || { echo "FAIL"; exit 1; }
printf '\n\033[1mPASS\033[0m: alice/tipjar was reviewed, cleared, and lost its notice.\n'

if [ "${1:-}" = "--keep" ]; then
	echo "Browse http://127.0.0.1:8888/r/nym-readfirst000/readfirst/v0 and http://127.0.0.1:8889/r/alice/tipjar. Ctrl-C to stop."
	wait
fi
