# Readfirst

**On gno.land mainnet, 67% of realm calls (123,056 of 183,509) go to community realms, and gnoweb shows each of them with the same warning: "Community realm. Read the code before you interact or send coins." Readfirst pays staked Gno developers to read that code, and the packages they clear lose the warning.**

Readfirst is a review market that runs on gno.land. Anyone can fund a review of a package. Three reviewers drawn at random among staked developers answer a 16-point checklist in commit-reveal. When two of them clear the package on the same code hash, it enters a list in the exact entry format of gnoweb's `-trusted-paths` flag. Anyone can challenge a clearance with a bond. A jury drawn from the other reviewers decides, and reviewers who cleared broken code lose half their stake to the person who caught it.

- Mainnet: https://gno.land/r/nym-readfirst000/readfirst/v0
- Testnet (Onyx): https://onyx.testnets.gno.land/r/nym-readfirst000/readfirst/v1
- Realm: `gno.land/r/nym-readfirst000/readfirst/v0` on mainnet, `gno.land/r/nym-readfirst000/readfirst/v1` on Onyx
- Package: `gno.land/p/nym-readfirst000/review/v0`
- CLI: `cmd/readfirst`

## The problem

gnoweb decides which packages are "official" from a hardcoded list of 19 namespaces. Everything else gets the warning, whatever its quality. Measured with `scripts/mainnet_usage.py` on 395,631 successful mainnet transactions (up to block 2,287,483, December 14, 2026):

| | |
|---|---|
| Community packages deployed after genesis | 640 of 1,076 (59%), by 134 deployers |
| Realm calls that go to community realms | 123,056 of 183,509 (67%) |
| Users who have called a community realm | 989 of 1,462 (68%) |
| GNOT sent to community realms | 443,632 |

The warning tells users to read the code. Most users cannot. The authors who wrote careful code have no way to show it, and the ones who did not are flagged the same as everyone else. The gnoweb design note that introduced the notice (ADR pr6191) calls the trusted-path entry format "the interchange format for any future producer of the list". Readfirst is that producer.

## How it works

```mermaid
flowchart LR
  A[Request + fee] --> B[Draw 3 staked reviewers]
  B --> C[Commit sealed verdicts]
  C --> D[Reveal verdict, code hash, checklist, notes]
  D -->|2 match: clear| E[Cleared: in -trusted-paths list]
  D -->|2 match: concerns| F[Findings published]
  D -->|no quorum| G[Fee refunded]
  E --> H[Challenge + bond]
  H --> I[Jury of other reviewers]
  I -->|uphold| J[Revoked, clearers slashed 50%]
  I -->|dismiss| E
```

1. **Request.** Anyone funds a review of a package path: an author who wants the warning lifted, or a user who wants to know what a realm does before sending it coins. Others can add to the fee.
2. **Draw.** Once the draw delay has passed, anyone triggers the draw. Three reviewers are picked at random among those with the minimum stake. The requester, the funders and the owner of a `g1` namespace are never drawn for their own package.
3. **Commit.** Each reviewer reads the code, answers the checklist, and commits `sha256(id, reviewer, verdict, code hash, checklist, salt)`. Nobody can copy another seat.
4. **Reveal.** Each reviewer reveals verdict, code hash, the 16 answers and a note. The realm checks the reveal against the commit.
5. **Decide.** Two matching reveals on the same verdict and the same code hash decide. The agreeing reviewers share the fee, less a 5% protocol share. A seat that does not commit or reveal loses 5% of its stake.
6. **Challenge.** Anyone can dispute a clearance with a bond. The path leaves the list while a jury of other reviewers votes in the same commit-reveal way. If the jury upholds the challenge within the liability period (30 days on mainnet), each clearer loses 50% of its stake: 70% of it goes to the challenger, 30% to the jurors.

The checklist is the review checklist of the gno repository (`docs/resources/gno-ai-contract-review.md`, items 2 to 14 in order), plus three items Readfirst adds: the package is not `private` (a private package can be re-uploaded at the same path), no address can move or freeze user funds beyond the realm's own rules, and no public call grows storage without bound.

### The code hash is the chain's own hash

Reviewers agree on the exact bytes they read. Readfirst's code hash is `PackageContentHash` from gno.land's VM keeper: the hash a package approver (GPAS) signs in `MsgEnablePackage` before a package goes live. `readfirst hash` computes it from the deployed files with the official implementation, and it reproduces the approver-signed hash for **777 of 777 packages enabled on mainnet** (full run on December 14, 2026) (`scripts/check_approved_hashes.py`).

So a clearance names the same code that GPAS approved, and `readfirst verify <pkgpath>` shows anyone that the live code is the code the reviewers cleared.

## Use the list

```sh
# the cleared packages, after gnoweb's own defaults
readfirst list -defaults

# run a gnoweb that trusts them
gnoweb -remote https://rpc.gno.land:443 -chainid gnoland-1 \
  -trusted-paths "$(readfirst list -defaults)"
```

Any realm can also ask directly: `readfirst.IsCleared("gno.land/r/...")`, `readfirst.StatusOf(...)`, `readfirst.ClearedCodeHash(...)`, `readfirst.TrustedPaths()`.

## Try it

### One command, on your machine (about a minute)

```sh
git clone https://github.com/4n0nn43x/readfirst && cd readfirst
demo/demo.sh
```

It starts gnodev with Readfirst and a community realm, `gno.land/r/alice/tipjar`, then runs the whole flow with real transactions: four reviewers stake, the author funds a review, three reviewers are drawn, each one seals and reveals a verdict with the CLI, and the review is finalized. It then starts gnoweb twice:

```
== gnoweb with -trusted-paths from Readfirst
  before: http://127.0.0.1:8888/r/alice/tipjar: notice shown
  after:  http://127.0.0.1:8889/r/alice/tipjar: no notice

PASS: alice/tipjar was reviewed, cleared, and lost its notice.
```

`demo/demo.sh --keep` leaves both gnoweb instances running so you can browse the Readfirst pages.

Needs Go 1.25 and the gno v1.8.1 tools:

```sh
git clone --depth 1 --branch v1.8.1 https://github.com/gnolang/gno
cd gno && make install && make -C gno.land install.gnoweb
```

### In the browser

Readfirst is deployed on gno.land mainnet at https://gno.land/r/nym-readfirst000/readfirst/v0 and runs on the Onyx testnet at https://onyx.testnets.gno.land/r/nym-readfirst000/readfirst/v1. Get test GNOT from https://onyx.testnets.gno.land/faucet. Review 1 ran there end to end: three test reviewers staked 5 GNOT each, read `gno.land/r/nym-readfirst000/tipjar` and cleared it ([the review](https://onyx.testnets.gno.land/r/nym-readfirst000/readfirst/v1:request/1), [the trusted list](https://onyx.testnets.gno.land/r/nym-readfirst000/readfirst/v1:list)), and a gnoweb started with that list shows the realm without its warning. Requesting, funding, drawing, finalizing, challenging, staking and claiming are buttons and forms on the pages, signed with the Adena wallet. Reviewers seal and reveal their verdicts with the CLI below, which keeps their salt on their machine.

- Home: `/r/nym-readfirst000/readfirst/v1`, with a package search box, the cleared packages, open reviews, challenges and reviewers
- `:list`, the trusted list ready to paste into `-trusted-paths`
- `:how`, the rules, the checklist and every parameter
- `:path/<pkgpath>`, `:request/<id>`, `:challenge/<id>`, `:reviewer/<address>`

### As a reviewer

```sh
go build -o bin/readfirst ./cmd/readfirst

readfirst facts gno.land/r/some/realm        # where to read first, item by item
readfirst seats 12                           # who was drawn for request 12
readfirst commit -id 12 -reviewer g1... -pkg gno.land/r/some/realm \
  -verdict clear -checklist yyyyyyyyyyyyyyyy -note "..." -key mykey -exec
readfirst reveal -id 12 -reviewer g1... -key mykey -exec
```

`commit` saves the salt under `~/.readfirst` so a closed terminal does not cost a missed-seat penalty. `facts` parses the package with `go/parser` and points at the lines to read for each checklist item: crossing functions that read sent coins without `IsUserCall()`, package-level addresses, coin transfers, `Render` without sanitizing, appends to global state, and a parked submission over a live private package. On `bubblerumble6`, the live version of Bubble Rumble, the most called community app on mainnet (83,942 calls across its v4, v5 and v6 realms), it points at the keeper address, the coin transfers and an unbounded append in `Commit`.

## Verify in 5 minutes

```sh
cd gno && gno test ./... && cd ..                     # 20 Gno tests, 122 assertions
go test ./...                                         # CLI: commit vector, hash, facts, checklist
demo/demo.sh                                          # full flow on gnodev + gnoweb, ends with PASS
python3 scripts/check_approved_hashes.py --sample 20  # 20 of 20 hashes match GPAS signatures
python3 scripts/mainnet_usage.py                       # the mainnet numbers above (a few minutes: every tx from the indexer)
```

What the tests cover:

- The full review lifecycle (clear, concerns, invalid, no quorum) and the three challenge outcomes (upheld within liability, dismissed, upheld after liability).
- Commit-reveal rules: no reveal before the commit phase ends, no reveal that does not match, no double commit or reveal, no seat for outsiders.
- Draw exclusions for the requester, the funders and the namespace owner, over 8 draws.
- Stake lifecycle, slashing amounts, fee splits, rendering of hostile notes.
- **Every ugnot is owed to someone.** After each scenario, `Held()` (deposits minus claims) equals `Owed()` (stakes + claimable balances + open fees + open bonds).
- The commit hash is pinned to the same vector in Gno and in Go, so the CLI and the realm agree byte for byte.

## The guarantee holds against the reviewers

| A reviewer who wants to... | is stopped by |
|---|---|
| copy another reviewer's verdict | commit-reveal: verdicts are sealed until every seat has committed |
| review their own package or a friend's they funded | the draw excludes requester, funders and the `g1` namespace owner |
| collude ahead of the draw | seats are random among all staked reviewers, drawn by anyone once the delay passes, from entropy fed by every commit and reveal |
| take the seat and do nothing | a silent seat loses 5% of its stake to the reviewers who did the work |
| clear broken code | anyone can challenge; an upheld challenge slashes each clearer 50%, 70% to the challenger |
| clear one version and let the author swap it | the verdict binds the chain's `PackageContentHash`; private packages fail check 1; `readfirst verify` compares live code |
| unstake before being caught | stake unbonds over 37 days, longer than the 30-day liability, and stays slashable meanwhile |
| leave coins stuck in the realm | functions that take no coins refuse them; `Held() == Owed()` in every test |

There is no admin key. Parameters are fixed per network in `Network()` and shown on the `:how` page; the protocol share is credited to the deployer address like any other claimable balance.

## Gas, measured

Gas used on gnodev (`demo/demo.sh` prints it on every run). Mainnet and Onyx price gas at 1 ugnot per 1,000 units, so the most expensive call costs about 0.015 GNOT.

| Call | Gas used |
|---|---|
| `Register` | 9,387,710 |
| `RequestReview` | 9,108,187 |
| `Draw` | 14,412,824 |
| `CommitReview` | 8,644,874 |
| `RevealReview` | 10,033,397 |
| `FinalizeReview` | 13,923,285 |

## Gno, all the way down

| Gno feature | Where |
|---|---|
| Crossing functions with `cur realm`, identity from `cur.Previous().Address()` | 17 entry points, e.g. `gno/r/nym-readfirst000/readfirst/v0/reviews.gno` |
| Payment guard `cur.Previous().IsUserCall()` + `unsafe.OriginSend()` | `gno/r/nym-readfirst000/readfirst/v0/readfirst.gno:149`, `:152` |
| Refusing coins on non-payable calls | `gno/r/nym-readfirst000/readfirst/v0/readfirst.gno:163` |
| Pull payments with `banker.BankerTypeRealmSend` | `gno/r/nym-readfirst000/readfirst/v0/readfirst.gno:197` |
| `init(cur realm)` sets the protocol account and reads its own path with `cur.PkgPath()` | `gno/r/nym-readfirst000/readfirst/v0/readfirst.gno:137` |
| Per-network parameters from `runtime.ChainID()` | `gno/r/nym-readfirst000/readfirst/v0/readfirst.gno:56` |
| Events with `chain.Emit` | 18 events across the realm |
| `p/nt/avl/v0` for every index | `gno/r/nym-readfirst000/readfirst/v0/readfirst.gno:115` |
| `p/nt/markdown/sanitize/v0` on every user string | 9 call sites in `render.gno` |
| gnoweb forms: `<gno-form path>` search box, `<gno-form exec>` buttons that call the realm from the page | `gno/r/nym-readfirst000/readfirst/v0/render.gno:201`, `:91` |
| gnoweb `<gno-columns>`, `<gno-button>`, alerts, `$help` transaction links that attach GNOT | `gno/r/nym-readfirst000/readfirst/v0/render.gno:249`, `:100`, `:311`, `:79` |
| gnoweb `-trusted-paths` entry format | `gno/p/nym-readfirst000/review/v0/review.gno:284`, `readfirst.gno:324` |
| The gno repo's own review checklist | `gno/p/nym-readfirst000/review/v0/review.gno:68` |
| `PackageContentHash` from the VM keeper | `cmd/readfirst/chain.go:109` |
| ABCI queries `vm/qfile`, `vm/qeval`, `vm/qpkgmeta_json` | `cmd/readfirst/chain.go:82`, `:132`, `:123` |
| Namespace registration in `r/sys/namereg/v0` | `scripts/deploy.sh:37` |
| Test helpers `testing.SetRealm`, `SetOriginSend`, `SkipHeights`, `IssueCoins` | `gno/r/nym-readfirst000/readfirst/v0/readfirst_test.gno` |
| gnodev + gnoweb end to end | `demo/demo.sh:52`, `:123` |

## Repository

```
gno/p/nym-readfirst000/review/v0     checklist, commit hashes, draw, tally, path rules (pure package)
gno/r/nym-readfirst000/readfirst/v0  the market: staking, reviews, challenges, claims, pages
cmd/readfirst                        reviewer CLI: hash, facts, commit, reveal, verify, list
demo/                                end-to-end demo on gnodev and gnoweb
scripts/deploy.sh                    namespace registration and deployment
scripts/check_approved_hashes.py     readfirst hash vs approver-signed hashes on mainnet
scripts/mainnet_usage.py             share of mainnet traffic that gets gnoweb's community warning
```

## License

Apache-2.0
