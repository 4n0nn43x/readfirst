#!/usr/bin/env python3
"""How much gno.land mainnet traffic gets gnoweb's "Community realm" warning.

Pulls every successful mainnet transaction from the gno.land indexer, then counts the packages, realm calls, callers
and GNOT that go to packages outside gnoweb's default trusted namespaces.

usage: scripts/mainnet_usage.py [--cache txs.json] [--to-height H]
  --cache      read transactions from this file if it exists, else fetch them and save them there
  --to-height  only count transactions up to this block height (to reproduce a published measurement)
"""
import argparse, collections as C, json, os, sys, urllib.request

INDEXER = "https://indexer.gno.land/graphql/query"
# gnoweb's default -trusted-paths namespaces (gno.land/pkg/gnoweb, v1.8)
TRUSTED = set("gnoland sys gov nt docs demo tests gnops devrels moul aeddi aib howl leon jeronimoalbi mason samcrew onbloc gnoswap".split())
Q = """{ getTransactions(where:{block_height:{gt:%d}, success:{eq:true}}, order:{heightAndIndex:ASC}, limit:%d) {
  block_height messages { value {
   ... on MsgCall { caller pkg_path send }
   ... on MsgAddPackage { creator package { path } } } } } }"""
PAGE = 2000


def fetch():
    txs, h = [], 0
    while True:
        req = urllib.request.Request(INDEXER, json.dumps({"query": Q % (h, PAGE)}).encode(), {"content-type": "application/json"})
        page = json.load(urllib.request.urlopen(req, timeout=300))["data"]["getTransactions"]
        if not page:
            return txs
        txs += page
        h = page[-1]["block_height"]
        if len(page) < PAGE:
            return txs
        # the page may end mid-block: drop that block and fetch it again from the previous height
        txs = [t for t in txs if t["block_height"] != h]
        h -= 1
        print(f"{len(txs)} txs up to block {h}", file=sys.stderr)


def community(path):
    parts = path.split("/")
    return len(parts) > 2 and parts[2] not in TRUSTED


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--cache")
    ap.add_argument("--to-height", type=int)
    a = ap.parse_args()
    if a.cache and os.path.exists(a.cache):
        txs = json.load(open(a.cache))
    else:
        txs = fetch()
        if a.cache:
            json.dump(txs, open(a.cache, "w"))
    if a.to_height:
        txs = [t for t in txs if t["block_height"] <= a.to_height]

    added, calls, callers, sent = {}, C.Counter(), C.defaultdict(set), C.Counter()
    for t in txs:
        for m in t["messages"]:
            v = m.get("value") or {}
            if v.get("creator") and v.get("package"):
                added[v["package"]["path"]] = v["creator"]
            if v.get("pkg_path"):
                p = v["pkg_path"]
                calls[p] += 1
                callers[p].add(v["caller"])
                sent[p] += sum(int(x[:-5]) for x in (v.get("send") or "").split(",") if x.endswith("ugnot"))

    pct = lambda n, d: f"{n:,} of {d:,} ({100 * n / max(d, 1):.0f}%)"
    com = [p for p in added if community(p)]
    com_calls = sum(c for p, c in calls.items() if community(p))
    all_users = set().union(*callers.values())
    com_users = set().union(*(u for p, u in callers.items() if community(p)))
    print(f"{len(txs):,} successful mainnet transactions, up to block {max(t['block_height'] for t in txs):,}")
    print(f"community packages deployed after genesis: {pct(len(com), len(added))}, by {len({added[p] for p in com})} deployers")
    print(f"realm calls that go to community realms:   {pct(com_calls, sum(calls.values()))}")
    print(f"users who called a community realm:        {pct(len(com_users), len(all_users))}")
    print(f"GNOT sent to community realms:             {sum(s for p, s in sent.items() if community(p)) / 1e6:,.0f}")
    print("most called community realms:")
    for p, c in [(p, c) for p, c in calls.most_common() if community(p)][:5]:
        print(f"  {c:7,} calls  {len(callers[p]):4} callers  {p}")


if __name__ == "__main__":
    main()
