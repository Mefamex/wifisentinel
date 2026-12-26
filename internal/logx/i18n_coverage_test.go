package logx

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/i18n"
)

// TestAllStateFlowRecoverMessagesTranslatedToTurkish scans production source
// files in internal/state, internal/flow, and internal/recover for every log
// message, state decision message, and Action.Reason that can reach the
// terminal, and verifies that each one is explicitly translated in Turkish.
// Adding a new untranslated English message to those packages fails this test.
func TestAllStateFlowRecoverMessagesTranslatedToTurkish(t *testing.T) {
	trCat := i18n.For(i18n.LangTR)
	enCat := i18n.For(i18n.LangEN)

	// Messages handled by dedicated switch branches in ConsoleHandler / eventText.
	specialMessages := map[string]bool{
		"wifisentinel started":                             true,
		"network in use":                                   true,
		"recovered: internet reachable":                    true,
		"recovery action done":                             true,
		"recovery action failed":                           true,
		"recovery action skipped":                          true,
		"destructive-action rate limit exceeded; skipping": true,
		"the computer was asleep":                          true,
		"still running":                                    true,
		"update available":                                 true,
		"update waiting":                                   true,
	}
	// Dynamic fmt.Sprintf messages matched via fmt.Sscanf in eventText.
	dynamicSamples := map[string]string{
		"internet check failed (%d/%d)":   "internet check failed (2/3)",
		"internet recovery attempt %d/%d": "internet recovery attempt 1/3",
	}

	pkgs := []string{"../state", "../flow", "../recover"}
	messages := map[string]string{} // msg -> file:line
	reasons := map[string]string{}  // reason -> file:line

	fset := token.NewFileSet()
	for _, pkgDir := range pkgs {
		entries, err := os.ReadDir(pkgDir)
		if err != nil {
			t.Fatalf("read %s: %v", pkgDir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			full := filepath.Join(pkgDir, name)
			file, err := parser.ParseFile(fset, full, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", full, err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					sel, ok := node.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pos := fset.Position(node.Pos()).String()
					switch sel.Sel.Name {
					case "Info", "Warn", "Error", "Debug":
						if len(node.Args) > 0 {
							if s, ok := extractStringOrSprintf(node.Args[0]); ok {
								messages[s] = pos
							}
						}
					case "decide":
						// m.decide(state, level, msg, wait, recovery, actions...)
						if len(node.Args) >= 3 {
							if s, ok := extractStringOrSprintf(node.Args[2]); ok {
								messages[s] = pos
							}
						}
					case "tryFailover", "failoverOrExhaust":
						// Helper functions whose msg argument is passed to m.decide.
						for _, arg := range node.Args {
							if s, ok := stringLit(arg); ok && len(s) > 10 && strings.Contains(s, " ") {
								messages[s] = pos
							}
						}
					}
				case *ast.CompositeLit:
					// Action{..., Reason: "..."}
					for _, elt := range node.Elts {
						kv, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						id, ok := kv.Key.(*ast.Ident)
						if !ok || id.Name != "Reason" {
							continue
						}
						if s, ok := stringLit(kv.Value); ok && s != "" {
							reasons[s] = fset.Position(kv.Pos()).String()
						}
					}
				}
				return true
			})
		}
	}

	if len(messages) < 40 {
		t.Fatalf("AST scan found only %d messages (expected >= 40); scanner may be broken", len(messages))
	}
	if len(reasons) < 10 {
		t.Fatalf("AST scan found only %d Action.Reason values (expected >= 10); scanner may be broken", len(reasons))
	}

	for msg, loc := range messages {
		if specialMessages[msg] {
			continue
		}
		if sample, ok := dynamicSamples[msg]; ok {
			trOut := eventText(trCat, sample, values{})
			enOut := eventText(enCat, sample, values{})
			if trOut == enOut {
				t.Errorf("%s: dynamic message %q was not translated in TR (got %q)", loc, msg, trOut)
			}
			continue
		}
		key, ok := staticEventKeys[msg]
		if !ok {
			t.Errorf("%s: message %q is missing from logx.staticEventKeys (would print raw English in TR)", loc, msg)
			continue
		}
		trOut := trCat.T(key)
		enOut := enCat.T(key)
		if trOut == key || trOut == enOut {
			t.Errorf("%s: message %q (key %q) is not translated in TR (en=%q tr=%q)", loc, msg, key, enOut, trOut)
		}
	}

	for reason, loc := range reasons {
		key, ok := reasonKeys[reason]
		if !ok {
			t.Errorf("%s: Action.Reason %q is missing from logx.reasonKeys (would print raw English in TR)", loc, reason)
			continue
		}
		trOut := trCat.T(key)
		enOut := enCat.T(key)
		if trOut == key || trOut == enOut {
			t.Errorf("%s: Action.Reason %q (key %q) is not translated in TR (en=%q tr=%q)", loc, reason, key, enOut, trOut)
		}
	}
}

func stringLit(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func extractStringOrSprintf(expr ast.Expr) (string, bool) {
	if s, ok := stringLit(expr); ok {
		return s, true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Sprintf" || len(call.Args) == 0 {
		return "", false
	}
	return stringLit(call.Args[0])
}
