#!/usr/bin/env bash
# Deploys Readfirst under the nym-readfirst000 namespace.
#
#   scripts/deploy.sh onyx-1 <gnokey key name>
#   scripts/deploy.sh gnoland-1 <gnokey key name>
#
# 1. registers the namespace in r/sys/namereg/v0 if it is free (price: 0)
# 2. submits gno.land/p/nym-readfirst000/review/v0, waits until the package
#    approver (GPAS) enables it
# 3. submits gno.land/r/nym-readfirst000/readfirst/v0 and waits the same way
#
# gnokey asks for the key password at each transaction.
set -euo pipefail

CHAIN="${1:?usage: scripts/deploy.sh <onyx-1|gnoland-1> <key name>}"
KEY="${2:?usage: scripts/deploy.sh <onyx-1|gnoland-1> <key name>}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
NS="nym-readfirst000"
case "$CHAIN" in
gnoland-1) RPC="https://rpc.gno.land:443" WEB="https://gno.land" ;;
onyx-1) RPC="https://rpc.onyx.testnets.gno.land:443" WEB="https://onyx.testnets.gno.land" ;;
*) echo "unknown chain $CHAIN" >&2; exit 1 ;;
esac

(cd "$ROOT" && go build -o bin/readfirst ./cmd/readfirst)
rf() { "$ROOT/bin/readfirst" -chainid "$CHAIN" "$@"; }
tx() { gnokey maketx "$@" -gas-fee 200000ugnot -gas-wanted 150000000 -broadcast -chainid "$CHAIN" -remote "$RPC" "$KEY"; }

ADDR="$(gnokey list | grep " $KEY (" | sed -E 's/.*addr: ([^ ]+).*/\1/' | head -1)"
[ -n "$ADDR" ] || { echo "no key named $KEY in gnokey list" >&2; exit 1; }
echo "deployer $ADDR on $CHAIN"
gnokey query bank/balances/"$ADDR" -remote "$RPC" | sed -n 's/^data: /balance: /p'

owner="$(gnokey query vm/qeval -data "gno.land/r/sys/users.ResolveName(\"$NS\")" -remote "$RPC" | grep -o 'g1[0-9a-z]\{38\}' | head -1 || true)"
if [ -z "$owner" ]; then
	echo "registering $NS"
	tx call -pkgpath gno.land/r/sys/namereg/v0 -func Register -args "$NS"
elif [ "$owner" != "$ADDR" ]; then
	echo "$NS belongs to $owner, not to $ADDR" >&2
	exit 1
fi

deploy() { # path under gno/
	local pkg="gno.land/$1" status
	status="$(rf meta "$pkg" | head -1)"
	if [ "$status" = "live" ]; then
		echo "$pkg is already live"
		return
	fi
	if [ "$status" != "inert" ]; then
		echo "submitting $pkg"
		tx addpkg -pkgpath "$pkg" -pkgdir "$ROOT/gno/$1" -max-deposit 30000000ugnot
	fi
	echo -n "waiting for the package approver"
	for _ in $(seq 120); do
		status="$(rf meta "$pkg" | head -1)"
		[ "$status" = "live" ] && { echo " live"; return; }
		echo -n "."
		sleep 10
	done
	echo
	rf meta "$pkg"
	exit 1
}

deploy p/nym-readfirst000/review/v0
deploy r/nym-readfirst000/readfirst/v0

echo
echo "Readfirst is live: $WEB/r/$NS/readfirst/v0"
echo "code hash: $(rf hash "gno.land/r/$NS/readfirst/v0")"
