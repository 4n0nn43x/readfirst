#!/usr/bin/env python3
"""Check that `readfirst hash` equals the hash package approvers sign.

Every package enabled on gno.land mainnet went through a MsgEnablePackage
that names its PackageContentHash. This script reads those messages from the
public indexer, recomputes each hash from the live files with the readfirst
CLI, and counts matches.

usage: scripts/check_approved_hashes.py [--sample N] [--bin bin/readfirst] [pkgpath ...]
"""
import argparse, json, random, subprocess, urllib.request

INDEXER = "https://indexer.gno.land/graphql/query"
QUERY = """{ getTransactions(where:{block_height:{lt:%d}, messages:{typeUrl:{eq:"enable_package"}}},
  order:{heightAndIndex:DESC}, limit:200){ block_height success
  messages{ value{ ... on MsgEnablePackage { pkg_path pkg_hash } } } } }"""


def signed_hashes():
    """pkg_path -> pkg_hash of its latest successful enable."""
    out, before = {}, 10**12
    while True:
        req = urllib.request.Request(INDEXER, json.dumps({"query": QUERY % before}).encode(),
                                     {"content-type": "application/json"})
        txs = json.load(urllib.request.urlopen(req, timeout=300))["data"]["getTransactions"] or []
        if not txs:
            return out
        for t in txs:
            for m in t["messages"] if t["success"] else []:
                v = m["value"] or {}
                if v.get("pkg_path"):
                    out.setdefault(v["pkg_path"], v["pkg_hash"])
        before = min(t["block_height"] for t in txs)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--sample", type=int, default=0, help="check N random packages (0: all)")
    ap.add_argument("--bin", default="bin/readfirst")
    ap.add_argument("paths", nargs="*", help="check only these package paths")
    a = ap.parse_args()
    signed = signed_hashes()
    paths = sorted(signed)
    if a.paths:
        paths = [p for p in a.paths if p in signed]
    if a.sample:
        paths = random.sample(paths, min(a.sample, len(paths)))
    ok, bad = 0, []
    for p in paths:
        for _ in range(3):   # a failed RPC fetch is not a mismatch: try again before reporting
            r = subprocess.run([a.bin, "hash", p], capture_output=True, text=True, timeout=600)
            if r.returncode == 0:
                break
        if r.stdout.strip() == signed[p]:
            ok += 1
        else:
            bad.append((p, ("differs: " + r.stdout.strip()[:12]) if r.returncode == 0 else ("fetch failed: " + r.stderr.strip()[-80:])))
    print(f"{ok} of {len(paths)} packages: readfirst hash == approver-signed pkg_hash")
    for p, why in bad:
        print(" ", p, why)
    raise SystemExit(1 if bad else 0)


if __name__ == "__main__":
    main()
