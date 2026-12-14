#!/usr/bin/env bash
# Deploys Readfirst under the nym-readfirst000 namespace.
#
#   scripts/deploy.sh onyx-1 <gnokey key name> [realm version, default v0]
#   scripts/deploy.sh gnoland-1 <gnokey key name>
#
# 1. registers the namespace in r/sys/namereg/v0 if it is free (price: 0)
# 2. submits gno.land/p/nym-readfirst000/review/v0, waits until the package
#    approver (GPAS) enables it
# 3. submits gno.land/r/nym-readfirst000/readfirst/<version> and waits the
#    same way. Any version other than v0 is the code of gno/r/.../v0 published
#    under that path: the realm reads its own path at init.
#
# gnokey asks for the key password at each transaction.
set -euo pipefail

CHAIN="${1:?usage: scripts/deploy.sh <onyx-1|gnoland-1> <key name>}"
KEY="${2:?usage: scripts/deploy.sh <onyx-1|gnoland-1> <key name> [version]}"
VERSION="${3:-v0}"
[[ "$VERSION" =~ ^v[0-9]+$ ]] || { echo "version must look like v1" >&2; exit 1; }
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

deploy() { # package path without gno.land/, then its source directory
	local pkg="gno.land/$1" dir="$2" status
	status="$(rf meta "$pkg" | head -1)"
	if [ "$status" = "live" ]; then
		echo "$pkg is already live"
		return
	fi
	if [ "$status" != "inert" ]; then
		echo "submitting $pkg"
		tx addpkg -pkgpath "$pkg" -pkgdir "$dir" -max-deposit 30000000ugnot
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

REALM="r/$NS/readfirst/$VERSION"
SRC="$ROOT/gno/r/$NS/readfirst/v0"
if [ "$VERSION" != v0 ]; then
	STAGE="$(mktemp -d)"
	trap 'rm -rf "$STAGE"' EXIT
	cp "$SRC"/*.gno "$SRC"/gnomod.toml "$STAGE"/
	sed -i "s|^module = .*|module = \"gno.land/$REALM\"|" "$STAGE"/gnomod.toml
	SRC="$STAGE"
fi

deploy "p/$NS/review/v0" "$ROOT/gno/p/$NS/review/v0"
deploy "$REALM" "$SRC"

echo
echo "Readfirst is live: $WEB/$REALM"
echo "code hash: $(rf hash "gno.land/$REALM")"
