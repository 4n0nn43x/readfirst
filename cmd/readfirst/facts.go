package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"sort"
	"strings"
)

// fact is a place in the code a reviewer should read for one checklist item.
type fact struct {
	Check int // 1-based checklist number
	Pos   string
	Text  string
}

var checkTitles = map[int]string{
	1:  "not private",
	2:  "identity from cur realm",
	3:  "no unsafe realm calls",
	4:  "payment guard",
	5:  "no pointer to internal state",
	10: "no stored realm",
	13: "Render sanitized",
	14: "single-denom balance checks",
	15: "admin bounded",
	16: "storage bounded",
}

// facts lists where a reviewer should read first. It finds code, it does
// not judge it: every fact points at lines to read against one item of
// the checklist.
func facts(files []pkgFile) (summary []string, out []fact, err error) {
	fset := token.NewFileSet()
	var parsed []*ast.File
	lines := 0
	for _, f := range files {
		if f.Name == "gnomod.toml" {
			for _, l := range strings.Split(f.Body, "\n") {
				l = strings.TrimSpace(l)
				switch {
				case strings.HasPrefix(l, "private") && strings.Contains(l, "true"):
					out = append(out, fact{1, "gnomod.toml", "`private = true`: the package can be re-uploaded at this path"})
				case strings.HasPrefix(l, "creator"):
					summary = append(summary, "deployed by "+strings.Trim(strings.TrimPrefix(l, "creator = "), `"`))
				}
			}
		}
		if !strings.HasSuffix(f.Name, ".gno") || strings.HasSuffix(f.Name, "_test.gno") {
			continue
		}
		af, perr := parser.ParseFile(fset, f.Name, f.Body, parser.SkipObjectResolution)
		if perr != nil {
			return nil, nil, perr
		}
		parsed = append(parsed, af)
		lines += strings.Count(f.Body, "\n") + 1
	}
	pos := func(p token.Pos) string {
		pp := fset.Position(p)
		return fmt.Sprintf("%s:%d", pp.Filename, pp.Line)
	}

	globals := map[string]string{} // name -> kind
	var crossing, payable []string
	sanitized := false
	for _, af := range parsed {
		for _, imp := range af.Imports {
			if strings.Contains(imp.Path.Value, "sanitize") {
				sanitized = true
			}
		}
	}
	for _, af := range parsed {
		for _, d := range af.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					kind := typeKind(vs.Type)
					for _, n := range vs.Names {
						globals[n.Name] = kind
						switch kind {
						case "realm":
							out = append(out, fact{10, pos(n.Pos()), "package-level `" + n.Name + "` holds a realm"})
						case "address":
							out = append(out, fact{15, pos(n.Pos()), "package-level address `" + n.Name + "`: check what it can do"})
						}
					}
				}
			case *ast.FuncDecl:
				name := d.Name.Name
				if d.Recv == nil && takesRealm(d) && ast.IsExported(name) {
					crossing = append(crossing, name)
				}
				if d.Recv == nil && ast.IsExported(name) && d.Type.Results != nil {
					for _, r := range d.Type.Results.List {
						if _, ok := r.Type.(*ast.StarExpr); ok {
							out = append(out, fact{5, pos(d.Pos()), "`" + name + "` returns a pointer"})
						}
					}
				}
				if name == "Render" && d.Recv == nil {
					t := "`Render`: no sanitize package imported"
					if sanitized {
						t = "`Render`: imports a sanitize package; check every user value goes through it"
					}
					out = append(out, fact{13, pos(d.Pos()), t})
				}
				if d.Body == nil {
					continue
				}
				readsSend, guarded := false, false
				ast.Inspect(d.Body, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.CallExpr:
						switch callName(n.Fun) {
						case "unsafe.PreviousRealm", "unsafe.CurrentRealm", "runtime.PreviousRealm", "runtime.CurrentRealm":
							out = append(out, fact{3, pos(n.Pos()), "`" + callName(n.Fun) + "` in `" + name + "`"})
						case "runtime.OriginCaller", "unsafe.OriginCaller":
							out = append(out, fact{2, pos(n.Pos()), "`" + name + "` reads the origin caller, not `cur`"})
						case "unsafe.OriginSend", "runtime.OriginSend":
							readsSend = true
						case "GetCoins":
							out = append(out, fact{14, pos(n.Pos()), "`GetCoins` in `" + name + "`"})
						case "SendCoins":
							out = append(out, fact{15, pos(n.Pos()), "`" + name + "` sends coins"})
						case "append":
							if id, ok := n.Args[0].(*ast.Ident); ok && globals[id.Name] != "" && ast.IsExported(name) {
								out = append(out, fact{16, pos(n.Pos()), "`" + name + "` appends to package-level `" + id.Name + "`"})
							}
						}
						if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "IsUserCall" {
							guarded = true
						}
					}
					return true
				})
				if readsSend {
					payable = append(payable, name)
					if !guarded {
						out = append(out, fact{4, pos(d.Pos()), "`" + name + "` reads sent coins without an `IsUserCall()` check in the same function"})
					}
				}
			}
		}
	}
	summary = append(summary,
		fmt.Sprintf("%d source files, %d lines", len(parsed), lines),
		fmt.Sprintf("%d crossing functions: %s", len(crossing), strings.Join(crossing, ", ")),
		fmt.Sprintf("%d read sent coins: %s", len(payable), strings.Join(payable, ", ")))
	sort.SliceStable(out, func(i, j int) bool { return out[i].Check < out[j].Check })
	return summary, out, nil
}

func typeKind(t ast.Expr) string {
	switch t := t.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.ArrayType:
		return "slice"
	case *ast.MapType:
		return "map"
	case nil:
		return "value"
	}
	return "value"
}

func takesRealm(d *ast.FuncDecl) bool {
	ps := d.Type.Params.List
	if len(ps) == 0 {
		return false
	}
	id, ok := ps[0].Type.(*ast.Ident)
	return ok && id.Name == "realm"
}

func callName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && (x.Name == "unsafe" || x.Name == "runtime") {
			return x.Name + "." + e.Sel.Name
		}
		return e.Sel.Name
	}
	return ""
}

func printFacts(w io.Writer, pkgpath string, summary []string, fs []fact) {
	fmt.Fprintf(w, "# Read first: %s\n\n", pkgpath)
	for _, s := range summary {
		fmt.Fprintf(w, "- %s\n", s)
	}
	last := 0
	for _, f := range fs {
		if f.Check != last {
			fmt.Fprintf(w, "\n## Check %d: %s\n\n", f.Check, checkTitles[f.Check])
			last = f.Check
		}
		fmt.Fprintf(w, "- %s %s\n", f.Pos, f.Text)
	}
	if len(fs) == 0 {
		fmt.Fprintln(w, "\nNo location flagged. Read every crossing function against the checklist.")
	}
}
