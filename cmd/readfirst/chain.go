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
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

// query runs an ABCI query against a gno.land RPC node.
func query(remote, path, data string) (string, error) {
	q := url.Values{}
	q.Set("path", strconv.Quote(path))
	q.Set("data", strconv.Quote(base64.StdEncoding.EncodeToString([]byte(data))))
	resp, err := httpClient.Get(strings.TrimRight(remote, "/") + "/abci_query?" + q.Encode())
	if err != nil {
		return "", err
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

// codeHash is the hash reviewers agree on: for each file in name order the
// line "<name> <sha256 of its content>", then the sha256 of those lines
// joined by newlines.
func codeHash(files []pkgFile) string {
	lines := make([]string, len(files))
	for i, f := range files {
		sum := sha256.Sum256([]byte(f.Body))
		lines[i] = f.Name + " " + hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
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
