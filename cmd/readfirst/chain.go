package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gnolang/gno/gno.land/pkg/sdk/vm"
	"github.com/gnolang/gno/tm2/pkg/std"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// query runs an ABCI query against a gno.land RPC node.
func query(remote, path, data string) (string, error) {
	q := url.Values{}
	q.Set("path", strconv.Quote(path))
	q.Set("data", strconv.Quote(base64.StdEncoding.EncodeToString([]byte(data))))
	u := strings.TrimRight(remote, "/") + "/abci_query?" + q.Encode()
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		var err error
		if resp, err = httpClient.Get(u); err != nil {
			return "", err
		}
		if resp.StatusCode != http.StatusTooManyRequests || attempt == 5 {
			break
		}
		// Public RPCs rate-limit per IP: wait as told (or back off), then retry.
		wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		resp.Body.Close()
		time.Sleep(time.Duration(min(max(wait, 2<<attempt), 30)) * time.Second)
	}
	defer resp.Body.Close()
	var out struct {
		Result struct {
			Response struct {
				ResponseBase struct {
					Error *struct {
						Type string `json:"@type"`
					}
					Data []byte
					Log  string
				}
			} `json:"response"`
		} `json:"result"`
		Error *struct{ Message, Data string } `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if out.Error != nil {
		return "", fmt.Errorf("%s: %s %s", path, out.Error.Message, out.Error.Data)
	}
	rb := out.Result.Response.ResponseBase
	if rb.Error != nil {
		msg := rb.Error.Type
		if i := strings.Index(rb.Log, " - "); i >= 0 {
			msg = strings.SplitN(rb.Log[i+3:], "\n", 2)[0]
		}
		return "", fmt.Errorf("%s %q: %s", path, data, msg)
	}
	return string(rb.Data), nil
}

// pkgFile is one file of a deployed package.
type pkgFile struct {
	Name string
	Body string
}

// fetchPackage downloads every file of a deployed package, in name order.
func fetchPackage(remote, pkgpath string) ([]pkgFile, error) {
	list, err := query(remote, "vm/qfile", pkgpath)
	if err != nil {
		return nil, err
	}
	names := strings.Fields(list)
	sort.Strings(names)
	files := make([]pkgFile, 0, len(names))
	for _, n := range names {
		body, err := query(remote, "vm/qfile", pkgpath+"/"+n)
		if err != nil {
			return nil, err
		}
		files = append(files, pkgFile{n, body})
	}
	return files, nil
}

// codeHash is the hash reviewers agree on: the chain's own package content
// hash, the one a package approver signs in MsgEnablePackage
// (gno.land/pkg/sdk/vm.PackageContentHash). gnomod.toml is normalized the
// way the keeper does it, so the hash of the live files equals the hash of
// the source that was approved.
func codeHash(pkgpath string, files []pkgFile) (string, error) {
	mpkg := &std.MemPackage{Path: pkgpath}
	for _, f := range files {
		mpkg.Files = append(mpkg.Files, &std.MemFile{Name: f.Name, Body: f.Body})
	}
	return vm.PackageContentHash(mpkg)
}

// pkgMeta is what the chain reports about a path (vm/qpkgmeta_json).
type pkgMeta struct {
	Status  string `json:"status"`
	Creator string `json:"creator"`
	Height  int    `json:"height"`
	Reason  string `json:"reason"`
	Pending bool   `json:"pending"`
}

func fetchMeta(remote, pkgpath string) (pkgMeta, error) {
	var m pkgMeta
	out, err := query(remote, "vm/qpkgmeta_json", pkgpath)
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal([]byte(out), &m)
}

// eval runs a read-only expression in a realm and returns the raw result.
func eval(remote, realm, expr string) (string, error) {
	return query(remote, "vm/qeval", realm+"."+expr)
}

// evalString runs an expression that returns one string.
func evalString(remote, realm, expr string) (string, error) {
	out, err := eval(remote, realm, expr)
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if !strings.HasPrefix(out, "(") || !strings.HasSuffix(out, " string)") {
		return "", fmt.Errorf("unexpected result %q", out)
	}
	return strconv.Unquote(out[1 : len(out)-len(" string)")])
}

const sep = "\x1f"

func hashParts(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, sep)))
	return hex.EncodeToString(sum[:])
}

// reviewCommit matches review.ReviewCommit in gno.land/p/nym-readfirst000/review/v0.
func reviewCommit(id uint64, reviewer, verdict, code, checklist, salt string) string {
	return hashParts("readfirst/review/v0", strconv.FormatUint(id, 10), reviewer, verdict, code, checklist, salt)
}

// juryCommit matches review.JuryCommit.
func juryCommit(id uint64, juror, verdict, salt string) string {
	return hashParts("readfirst/jury/v0", strconv.FormatUint(id, 10), juror, verdict, salt)
}
