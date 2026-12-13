# Readfirst

Readfirst is a review market for gno.land packages. Staked Gno developers read a package against a 16-point checklist, and the packages they clear enter a list in the exact format of gnoweb's `-trusted-paths` flag, which lifts the "Community realm. Read the code before you interact or send coins." notice.

- Realm: `gno.land/r/nym-readfirst000/readfirst/v0`
- Package: `gno.land/p/nym-readfirst000/review/v0`

## How it works

1. **Request.** Anyone funds a review of a package path.
2. **Draw.** Three staked reviewers are drawn at random. Requesters, funders and the namespace owner are never drawn for their own package.
3. **Commit, then reveal.** Each reviewer seals a verdict, the code hash and a 16-item checklist, then reveals it. Two matching reveals decide.
4. **Pay.** The reviewers who formed the decision share the fee. A seat that stays silent loses part of its stake.
5. **Challenge.** Anyone can dispute a clearance with a bond. The path leaves the list while a jury of other reviewers votes. An upheld challenge slashes the clearers and pays the challenger.

## Build and test

```sh
cd gno
gno test ./...
```
