// Command readfirst is the reviewer's companion to the Readfirst realm.
//
//	readfirst hash <pkgpath>       code hash of a deployed package
//	readfirst facts <pkgpath>      where to read first, item by item
//	readfirst commit ...           seal a verdict and print the gnokey commands
//	readfirst reveal -id N         print the reveal command for a saved commit
//	readfirst status <pkgpath>     status of a path in Readfirst
//	readfirst verify <pkgpath>     compare the live code with the cleared code
//	readfirst seats <id>           reviewers drawn for a request
//	readfirst list [-defaults]     the cleared paths, as a -trusted-paths value
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const defaultRealm = "gno.land/r/nym-readfirst000/readfirst/v0"

// realms holds the realm path per chain when it is not defaultRealm.
var realms = map[string]string{"onyx-1": "gno.land/r/nym-readfirst000/readfirst/v1"}

// gnowebDefaults is gnoweb's built-in -trusted-paths value
// (gno.land/pkg/gnoweb/app.go, DefaultTrustedPaths, gno v1.8.1). Passing
// -trusted-paths replaces it, so list -defaults prepends it.
const gnowebDefaults = "gnoland,sys,gov,nt,docs,demo,tests,gnops,devrels,moul,aeddi,aib,howl,leon,jeronimoalbi,mason,samcrew,onbloc,gnoswap"

var networks = map[string]string{
	"gnoland-1": "https://rpc.gno.land:443",
	"onyx-1":    "https://rpc.onyx.testnets.gno.land:443",
	"dev":       "http://127.0.0.1:26657",
}

type options struct {
	chainID, remote, realm string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "readfirst:", err)
		os.Exit(1)
	}
}

const usage = `usage: readfirst [-chainid gnoland-1|onyx-1|dev] [-remote URL] <command> [args]

commands:
  hash <pkgpath>      code hash of a deployed package
  facts <pkgpath>     where a reviewer should read first, per checklist item
  commit              seal a verdict (see readfirst commit -h)
  reveal -id N        print the reveal command for a commit saved by this tool
  meta <pkgpath>      chain status of a package: live, inert (awaiting approval), or none
  status <pkgpath>    status of a path in Readfirst
  verify <pkgpath>    compare the live code hash with the cleared one
  seats <id>          reviewers drawn for a request (j<id>: jurors of a challenge)
  list [-defaults]    cleared paths for gnoweb -trusted-paths (-defaults: after gnoweb's own list)`

func run(args []string) error {
	fs := flag.NewFlagSet("readfirst", flag.ContinueOnError)
	var o options
	fs.StringVar(&o.chainID, "chainid", "gnoland-1", "chain id: gnoland-1, onyx-1 or dev")
	fs.StringVar(&o.remote, "remote", "", "RPC endpoint (default: the chain's public RPC)")
	fs.StringVar(&o.realm, "realm", "", "Readfirst realm path (default: the chain's deployment)")
	fs.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if o.realm == "" {
		o.realm = realms[o.chainID]
	}
	if o.realm == "" {
		o.realm = defaultRealm
	}
	if o.remote == "" {
		o.remote = networks[o.chainID]
		if o.remote == "" {
			return fmt.Errorf("unknown chain %q: pass -remote", o.chainID)
		}
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return errors.New("missing command")
	}
	cmd, rest := rest[0], rest[1:]
	pkgArg := func() (string, error) {
		if len(rest) != 1 {
			return "", fmt.Errorf("usage: readfirst %s <pkgpath>", cmd)
		}
		return rest[0], nil
	}
	switch cmd {
	case "hash":
		p, err := pkgArg()
		if err != nil {
			return err
		}
		files, err := fetchPackage(o.remote, p)
		if err != nil {
			return err
		}
		h, err := codeHash(p, files)
		if err != nil {
			return err
		}
		fmt.Println(h)
	case "facts":
		p, err := pkgArg()
		if err != nil {
			return err
		}
		files, err := fetchPackage(o.remote, p)
		if err != nil {
			return err
		}
		summary, fs, err := facts(files)
		if err != nil {
			return err
		}
		h, err := codeHash(p, files)
		if err != nil {
			return err
		}
		head := []string{"code hash `" + h + "` (the chain's package content hash)"}
		if m, err := fetchMeta(o.remote, p); err == nil {
			head = append(head, "chain status: "+m.Status)
			if m.Pending {
				fs = append([]fact{{1, "chain", "a new submission is parked over this live package: it is private and can be replaced"}}, fs...)
			}
		}
		printFacts(os.Stdout, p, append(head, summary...), fs)
	case "meta":
		p, err := pkgArg()
		if err != nil {
			return err
		}
		m, err := fetchMeta(o.remote, p)
		if err != nil {
			return err
		}
		fmt.Println(m.Status)
		if m.Reason != "" {
			fmt.Println(m.Reason)
		}
	case "status":
		p, err := pkgArg()
		if err != nil {
			return err
		}
		s, err := evalString(o.remote, o.realm, "StatusOf("+strconv.Quote(p)+")")
		if err != nil {
			return err
		}
		fmt.Println(s)
	case "verify":
		p, err := pkgArg()
		if err != nil {
			return err
		}
		return verify(o, p)
	case "list":
		withDefaults := len(rest) == 1 && rest[0] == "-defaults"
		s, err := evalString(o.remote, o.realm, "TrustedPaths()")
		if err != nil {
			return err
		}
		if withDefaults {
			s = strings.TrimSuffix(gnowebDefaults+","+s, ",")
		}
		fmt.Println(s)
	case "seats":
		if len(rest) != 1 {
			return errors.New("usage: readfirst seats <request id> (or j<challenge id>)")
		}
		fn, num := "ReviewSeats", rest[0]
		if strings.HasPrefix(num, "j") {
			fn, num = "JurySeats", num[1:]
		}
		if _, err := strconv.ParseUint(num, 10, 64); err != nil {
			return fmt.Errorf("bad id %q", rest[0])
		}
		expr := fn + "(" + num + ")"
		s, err := evalString(o.remote, o.realm, expr)
		if err != nil {
			return err
		}
		fmt.Println(strings.ReplaceAll(s, ",", "\n"))
	case "commit":
		return commit(o, rest)
	case "reveal":
		return reveal(o, rest)
	default:
		fs.Usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
	return nil
}

func verify(o options, p string) error {
	cleared, err := evalString(o.remote, o.realm, "ClearedCodeHash("+strconv.Quote(p)+")")
	if err != nil {
		return err
	}
	if cleared == "" {
		status, _ := evalString(o.remote, o.realm, "StatusOf("+strconv.Quote(p)+")")
		return fmt.Errorf("%s is not cleared (status: %s)", p, status)
	}
	files, err := fetchPackage(o.remote, p)
	if err != nil {
		return err
	}
	live, err := codeHash(p, files)
	if err != nil {
		return err
	}
	fmt.Printf("cleared %s\nlive    %s\n", cleared, live)
	if live != cleared {
		return errors.New("the live code differs from the cleared code")
	}
	fmt.Println("ok: the deployed code is the code the reviewers cleared")
	return nil
}

// sealed is what a reviewer needs to reveal later. It is saved under
// ~/.readfirst so a lost terminal does not cost a missed-seat penalty.
type sealed struct {
	ChainID   string `json:"chain_id"`
	Realm     string `json:"realm"`
	Jury      bool   `json:"jury"`
	ID        uint64 `json:"id"`
	Reviewer  string `json:"reviewer"`
	Verdict   string `json:"verdict"`
	CodeHash  string `json:"code_hash,omitempty"`
	Checklist string `json:"checklist,omitempty"`
	Note      string `json:"note"`
	Salt      string `json:"salt"`
	Commit    string `json:"commit"`
}

func sealPath(chainID string, jury bool, id uint64, reviewer string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	kind := "review"
	if jury {
		kind = "jury"
	}
	return filepath.Join(home, ".readfirst", fmt.Sprintf("%s-%s-%d-%s.json", chainID, kind, id, reviewer)), nil
}

func commit(o options, args []string) error {
	fs := flag.NewFlagSet("commit", flag.ContinueOnError)
	id := fs.Uint64("id", 0, "request id (or challenge id with -jury)")
	jury := fs.Bool("jury", false, "vote on a challenge instead of a review")
	reviewer := fs.String("reviewer", "", "your g1 address")
	verdict := fs.String("verdict", "", "clear, concerns or invalid (jury: uphold or dismiss)")
	code := fs.String("code", "", "code hash; computed from -pkg when empty")
	pkg := fs.String("pkg", "", "package path, to compute the code hash")
	checklist := fs.String("checklist", "", "16 answers, one of y, n or - each")
	note := fs.String("note", "", "summary of your findings, published at reveal")
	salt := fs.String("salt", "", "secret salt (default: 32 random hex characters)")
	key := fs.String("key", "reviewer", "gnokey key name for the printed commands")
	execute := fs.Bool("exec", false, "run the gnokey command instead of printing it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == 0 || *reviewer == "" || *verdict == "" {
		return errors.New("-id, -reviewer and -verdict are required")
	}
	if *salt == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		*salt = hex.EncodeToString(b)
	}
	if len(*salt) < 16 || len(*salt) > 128 || strings.Contains(*salt, sep) {
		return errors.New("salt must be 16 to 128 characters")
	}
	s := sealed{ChainID: o.chainID, Realm: o.realm, Jury: *jury, ID: *id, Reviewer: *reviewer, Verdict: *verdict, Note: *note, Salt: *salt}
	fn := "CommitJury"
	if *jury {
		if *verdict != "uphold" && *verdict != "dismiss" {
			return errors.New("a jury verdict is uphold or dismiss")
		}
		s.Commit = juryCommit(*id, *reviewer, *verdict, *salt)
	} else {
		fn = "CommitReview"
		switch *verdict {
		case "clear", "concerns", "invalid":
		default:
			return errors.New("a review verdict is clear, concerns or invalid")
		}
		if *code == "" {
			if *pkg == "" {
				return errors.New("pass -code or -pkg")
			}
			files, err := fetchPackage(o.remote, *pkg)
			if err != nil {
				return err
			}
			if *code, err = codeHash(*pkg, files); err != nil {
				return err
			}
		}
		if err := checkChecklist(*verdict, *checklist); err != nil {
			return err
		}
		s.CodeHash, s.Checklist = *code, *checklist
		s.Commit = reviewCommit(*id, *reviewer, *verdict, *code, *checklist, *salt)
	}
	path, err := sealPath(o.chainID, *jury, *id, *reviewer)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s exists: you already sealed a vote for this round", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	fmt.Printf("commit %s\nsaved  %s (keep it: the salt is needed to reveal)\n\n", s.Commit, path)
	if err := runOrPrint(gnokeyCall(o, *key, fn, strconv.FormatUint(*id, 10), s.Commit), *execute); err != nil {
		return err
	}
	fmt.Printf("\nOnce every seat has committed or the commit window has closed:\n  readfirst -chainid %s reveal -id %d -reviewer %s", o.chainID, *id, *reviewer)
	if *jury {
		fmt.Print(" -jury")
	}
	fmt.Println()
	return nil
}

func reveal(o options, args []string) error {
	fs := flag.NewFlagSet("reveal", flag.ContinueOnError)
	id := fs.Uint64("id", 0, "request id (or challenge id with -jury)")
	jury := fs.Bool("jury", false, "reveal a jury vote")
	reviewer := fs.String("reviewer", "", "your g1 address (optional when you sealed one vote for this round)")
	key := fs.String("key", "reviewer", "gnokey key name for the printed command")
	execute := fs.Bool("exec", false, "run the gnokey command instead of printing it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	path, err := sealPath(o.chainID, *jury, *id, *reviewer)
	if err != nil {
		return err
	}
	if *reviewer == "" {
		matches, _ := filepath.Glob(strings.TrimSuffix(path, "-.json") + "-g1*.json")
		if len(matches) != 1 {
			return fmt.Errorf("%d sealed votes for this round: pass -reviewer", len(matches))
		}
		path = matches[0]
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var s sealed
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	ids := strconv.FormatUint(s.ID, 10)
	if s.Jury {
		return runOrPrint(gnokeyCall(o, *key, "RevealJury", ids, s.Verdict, s.Note, s.Salt), *execute)
	}
	return runOrPrint(gnokeyCall(o, *key, "RevealReview", ids, s.Verdict, s.CodeHash, s.Checklist, s.Note, s.Salt), *execute)
}

func checkChecklist(verdict, c string) error {
	if len(c) != 16 || strings.Trim(c, "yn-") != "" {
		return errors.New("-checklist needs 16 answers, each y, n or -")
	}
	switch verdict {
	case "clear":
		if strings.Contains(c, "n") || c[0] != 'y' {
			return errors.New("a clear verdict fails no check and passes check 1")
		}
	case "concerns":
		if !strings.Contains(c, "n") {
			return errors.New("a concerns verdict fails at least one check")
		}
	}
	return nil
}

// gnokeyCall builds a gnokey call of the realm. GNOKEY_ARGS adds flags,
// such as -home, before the key name.
func gnokeyCall(o options, key, fn string, args ...string) []string {
	cmd := []string{"maketx", "call", "-pkgpath", o.realm, "-func", fn}
	for _, a := range args {
		cmd = append(cmd, "-args", a)
	}
	cmd = append(cmd, "-gas-fee", "50000ugnot", "-gas-wanted", "30000000", "-broadcast", "-chainid", o.chainID, "-remote", o.remote)
	cmd = append(cmd, strings.Fields(os.Getenv("GNOKEY_ARGS"))...)
	return append(cmd, key)
}

// runOrPrint prints a gnokey command, or runs it with -exec.
func runOrPrint(args []string, execute bool) error {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	fmt.Println("gnokey " + strings.Join(quoted, " "))
	if !execute {
		return nil
	}
	c := exec.Command("gnokey", args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
