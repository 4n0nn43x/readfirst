package main

import (
	"strings"
	"testing"
)

// The same vector is pinned in review_test.gno: the CLI and the realm
// must agree on every commit byte for byte.
func TestReviewCommitMatchesRealm(t *testing.T) {
	got := reviewCommit(7, "g1v9kxjcm9ta047h6lta047h6lta047h6lzd40gh", "clear", "ab"+strings.Repeat("0", 62), strings.Repeat("y", 16), "0123456789abcdef")
	if want := "88cd959e602806a52ffa7521359930dfe947a5b1b9ba2868358932b265df4227"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestCodeHashIsThePackageContentHash(t *testing.T) {
	mod := pkgFile{"gnomod.toml", "module = \"gno.land/r/x/a\"\ngno = \"0.9\"\n"}
	h := func(files ...pkgFile) string {
		s, err := codeHash("gno.land/r/x/a", files)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a := h(pkgFile{"a.gno", "package a\n"}, mod)
	// Pinned from vm.PackageContentHash at gno v1.8.1.
	if want := "be149011252fa65f1566baf6e884f575225d44a0d1ea6421c543ffd49b114be0"; a != want {
		t.Fatalf("got %s, want %s", a, want)
	}
	// The keeper's [addpkg] stamp does not change it; any source byte does.
	stamped := pkgFile{"gnomod.toml", mod.Body + "\n[addpkg]\n  creator = \"g1abc\"\n  height = 12\n"}
	if h(pkgFile{"a.gno", "package a\n"}, stamped) != a {
		t.Error("the [addpkg] stamp changed the hash")
	}
	if h(pkgFile{"a.gno", "package a \n"}, mod) == a || h(pkgFile{"b.gno", "package a\n"}, mod) == a {
		t.Error("the hash must change with any source byte or file name")
	}
	if _, err := codeHash("gno.land/r/x/a", []pkgFile{{"a.gno", "package a"}}); err == nil {
		t.Error("a package without gnomod.toml has no hash")
	}
}

const shady = `package vault

import (
	"chain"
	"chain/banker"
	"chain/runtime"
	"chain/runtime/unsafe"
)

var owner address
var deposits []int64

func Deposit(cur realm) {
	sent := unsafe.OriginSend()
	deposits = append(deposits, sent.AmountOf("ugnot"))
}

func Drain(cur realm) {
	if runtime.OriginCaller() != owner {
		panic("no")
	}
	b := banker.NewBanker(banker.BankerTypeRealmSend, cur)
	b.SendCoins(cur.Address(), owner, b.GetCoins(cur.Address()))
}

func Render(path string) string { return path }
`

func TestFactsPointAtTheRiskyLines(t *testing.T) {
	summary, fs, err := facts([]pkgFile{
		{"gnomod.toml", "module = \"gno.land/r/x/vault\"\nprivate = true\n[addpkg]\n  creator = \"g1abc\"\n"},
		{"vault.gno", shady},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]int{}
	for _, f := range fs {
		got[f.Check]++
	}
	// 1 private, 2 origin caller, 4 unguarded payment, 13 unsanitized
	// Render, 14 GetCoins, 15 owner + SendCoins, 16 append to a global.
	for check, n := range map[int]int{1: 1, 2: 1, 4: 1, 13: 1, 14: 1, 15: 2, 16: 1} {
		if got[check] != n {
			t.Errorf("check %d: %d facts, want %d (%v)", check, got[check], n, fs)
		}
	}
	if !strings.Contains(strings.Join(summary, "\n"), "2 crossing functions: Deposit, Drain") {
		t.Errorf("summary: %v", summary)
	}
}

func TestChecklistRules(t *testing.T) {
	all := strings.Repeat("y", 16)
	for _, c := range []struct {
		verdict, list string
		ok            bool
	}{
		{"clear", all, true},
		{"clear", "n" + all[1:], false},
		{"clear", "-" + all[1:], false},
		{"concerns", all, false},
		{"concerns", all[:15] + "n", true},
		{"invalid", strings.Repeat("-", 16), true},
		{"clear", all[:15], false},
	} {
		if err := checkChecklist(c.verdict, c.list); (err == nil) != c.ok {
			t.Errorf("%s %s: err=%v", c.verdict, c.list, err)
		}
	}
}
