package hooks

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

// droppedEffects lists the calls in file that get delivery effects and do not
// pass them on. Effects go straight into a response or an answer, are returned
// to a caller that is held to the same rule, or are kept in fx, which then must
// be passed on in the same function.
func droppedEffects(set *token.FileSet, file *ast.File) (dropped []string, passed int) {
	sinks := map[string]bool{"into": true, "offer": true, "answer": true}
	sources := map[string]bool{"recoverDeliveries": true, "startEffects": true}
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			return true
		}
		fine := map[ast.Node]bool{}
		kept := map[ast.Node]string{}
		used := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if sinks[n.Sel.Name] {
					fine[n.X] = true
					if id, ok := n.X.(*ast.Ident); ok {
						used[id.Name] = true
					}
				}
			case *ast.ReturnStmt:
				for _, r := range n.Results {
					fine[r] = true
				}
			case *ast.AssignStmt:
				if id, ok := n.Lhs[0].(*ast.Ident); ok && len(n.Lhs) == 1 {
					kept[n.Rhs[0]] = id.Name
				}
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && sources[id.Name] {
				if fine[call] || used[kept[call]] {
					passed++
				} else {
					dropped = append(dropped, set.Position(call.Pos()).String())
				}
			}
			return true
		})
		return false
	})
	return dropped, passed
}

func TestEffectsArePassedOn(t *testing.T) {
	set := token.NewFileSet()
	pkgs, err := parser.ParseDir(set, ".", func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, file := range pkgs["hooks"].Files {
		dropped, passed := droppedEffects(set, file)
		total += passed
		if len(dropped) > 0 {
			t.Errorf("delivery effects dropped at %v", dropped)
		}
	}
	if total < 6 { // start, redirected start, prompt, stop, offer, poll
		t.Fatalf("found only %d callers", total)
	}
	for _, body := range []string{"recoverDeliveries(in)", "_ = recoverDeliveries(in)", "fx := recoverDeliveries(in); _ = fx.claimed"} {
		file, err := parser.ParseFile(set, "drop.go", "package hooks\nfunc f() {"+body+"}", 0)
		if err != nil {
			t.Fatal(err)
		}
		if dropped, _ := droppedEffects(set, file); len(dropped) != 1 {
			t.Errorf("not caught: %s", body)
		}
	}
}

// A new effect field must be wired into the response, or be listed here as one
// that only steers the caller.
func TestEffectsReachTheResponse(t *testing.T) {
	fx := deliveryEffects{context: "for the model", notice: "for the person", block: "refused", receipts: []deliveryReceipt{{id: "r"}}}
	res := &HookResult{AdditionalContext: "before"}
	fx.into(res)
	if res.AdditionalContext != "before\n\nfor the model" || res.SystemMessage != fx.notice || res.Decision != "block" || res.Reason != fx.block || len(res.receipts) != 1 {
		t.Fatalf("%+v", res)
	}
	known := map[string]bool{"context": true, "notice": true, "block": true, "receipts": true, "returned": true, "claimed": true, "settled": true, "stillMoving": true}
	kind := reflect.TypeFor[deliveryEffects]()
	for i := range kind.NumField() {
		f := kind.Field(i)
		if !known[f.Name] {
			t.Errorf("effect %s is not checked here", f.Name)
		}
	}
}

func TestPollingIgnoresNoticeWording(t *testing.T) {
	dir, e := switchEvent(t, "")
	d := approvedSwitch(t, dir, e)
	in := deliveryInput{dir: dir, sid: "fresh", source: d.Source, id: d.ID}
	for _, moving := range []bool{false, true} {
		fx := deliveryEffects{notice: "same wording", stillMoving: moving}
		if got := fx.answer(in); got.Action != "waiting" || got.stillMoving != moving {
			t.Fatalf("moving %v: %+v", moving, got)
		}
	}
}
