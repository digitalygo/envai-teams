package orchestrator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestChildArtifactRouteResolvesInternalTargetBeforeSelection(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "child.go", nil, 0)
	if err != nil {
		t.Fatalf("parse child.go: %v", err)
	}
	var resolvePos token.Pos
	var selectPos token.Pos
	var dispatchArgs []ast.Expr
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		var name string
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			name = fun.Name
		case *ast.SelectorExpr:
			name = fun.Sel.Name
		default:
			return true
		}
		switch name {
		case "resolveLocalToolReferences":
			if resolvePos == token.NoPos || call.Pos() < resolvePos {
				resolvePos = call.Pos()
			}
		case "isArtifactWriteCall":
			selectPos = call.Pos()
		case "executeChildArtifactWriteTool":
			dispatchArgs = call.Args
		}
		return true
	})
	if resolvePos == token.NoPos {
		t.Fatal("executeChild never resolves local tool references")
	}
	if selectPos == token.NoPos {
		t.Fatal("executeChild never selects the artifact write route")
	}
	if selectPos < resolvePos {
		t.Fatalf("artifact route selection at %s precedes internal target resolution at %s", fset.Position(selectPos), fset.Position(resolvePos))
	}
	if len(dispatchArgs) != 4 {
		t.Fatalf("artifact write dispatch arguments = %d, want the model-facing call and the resolved internal target", len(dispatchArgs))
	}
	target, ok := dispatchArgs[len(dispatchArgs)-1].(*ast.Ident)
	if !ok || target.Name == "tc" {
		t.Fatalf("artifact write dispatch target = %v, want a resolved internal call instead of the model-facing call", dispatchArgs[len(dispatchArgs)-1])
	}
}
