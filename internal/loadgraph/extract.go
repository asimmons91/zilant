package loadgraph

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

// ExtractCalls extracts static require/require_relative facts from one M1
// parser result. It only uses the M1 AST/CST and additive literal decoder; no
// independent Ruby parsing, regex scanning, or evaluation is performed.
// Unknown/dynamic calls are returned as CallRecord skip records with no edge.
func ExtractCalls(sourceID workspace.FileID, res *parser.Result) []CallRecord {
	out, _ := extractCallsContext(context.Background(), sourceID, res)
	return out
}

func extractCallsContext(ctx context.Context, sourceID workspace.FileID, res *parser.Result) ([]CallRecord, error) {
	if res == nil || res.Program == nil || res.Program.Root == nil {
		return nil, nil
	}
	if res.LimitExceeded() || hasInvalidUTF8(res.Diagnostics) {
		return nil, nil
	}
	out := make([]CallRecord, 0)
	visited := 0
	var cancelErr error
	var walk func(n *syntax.Node, reasons []string)
	walk = func(n *syntax.Node, reasons []string) {
		if n == nil || cancelErr != nil {
			return
		}
		visited++
		if visited&255 == 0 {
			if err := ctx.Err(); err != nil {
				cancelErr = err
				return
			}
		}
		if n.Kind == syntax.NodeRequireCall {
			out = append(out, extractRequireCall(sourceID, res.Source, n, reasons))
		}
		next := reasons
		if reason := contextReason(n); reason != "" {
			next = appendUniqueReason(reasons, reason)
		}
		for _, child := range n.Children {
			walk(child, next)
		}
	}
	walk(res.Program.Root, nil)
	if cancelErr != nil {
		return nil, cancelErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sortCallRecords(out)
	return out, nil
}

func hasInvalidUTF8(diags []diag.Diagnostic) bool {
	for _, d := range diags {
		if d.Code == "syntax/invalid-utf8" {
			return true
		}
	}
	return false
}

func contextReason(n *syntax.Node) string {
	switch n.Kind {
	case syntax.NodeIfExpression, syntax.NodeUnlessExpression, syntax.NodeCaseExpression,
		syntax.NodeTernaryExpression, syntax.NodeConditionalExpression:
		return ContextConditional
	case syntax.NodeStatementModifier:
		switch n.Extra {
		case "while", "until":
			return ContextLoop
		case "rescue":
			return ContextRescue
		default:
			return ContextConditional
		}
	case syntax.NodeWhileLoop, syntax.NodeUntilLoop, syntax.NodeForLoop:
		return ContextLoop
	case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
		return ContextMethod
	case syntax.NodeBlock, syntax.NodeDoBlock, syntax.NodeLambda:
		return ContextBlock
	case syntax.NodeRescueClause:
		return ContextRescue
	case syntax.NodeEnsureClause:
		return ContextEnsure
	case syntax.NodeOperatorExpression:
		switch n.Extra {
		case "&&", "||", "and", "or":
			return ContextConditional
		}
	case syntax.NodeAssignment:
		switch n.Extra {
		case "||=", "&&=":
			return ContextConditional
		}
	case syntax.NodeElseClause:
		return ContextConditional
	case syntax.NodeSafeNavigationCall:
		return ContextConditional
	}
	return ""
}

func appendUniqueReason(in []string, reason string) []string {
	for _, r := range in {
		if r == reason {
			return in
		}
	}
	out := make([]string, len(in), len(in)+1)
	copy(out, in)
	return append(out, reason)
}

func callIDFor(source workspace.FileID, span syntax.Span) string {
	return fmt.Sprintf("call:%s:%d-%d", source.Path, span.Start, span.End)
}

func extractRequireCall(source workspace.FileID, src []byte, node *syntax.Node, reasons []string) CallRecord {
	calleeNode := node.Child("callee")
	callee := ""
	if calleeNode != nil {
		callee = strings.TrimSpace(spanText(src, calleeNode.Span))
	}
	start := node.Span.Start
	if calleeNode != nil {
		start = calleeNode.Span.Start
	}
	end := node.Span.End
	if calleeNode != nil {
		end = calleeNode.Span.End
	}
	receiverNode := node.Child("receiver")
	receiverLabel := ReceiverImplicit
	safeNav := false
	if receiverNode != nil {
		start = receiverNode.Span.Start
		rawReceiver := strings.TrimSpace(spanText(src, receiverNode.Span))
		switch rawReceiver {
		case "self":
			receiverLabel = ReceiverSelf
		case "$gtk":
			receiverLabel = ReceiverGTK
		default:
			receiverLabel = ReceiverUnsupported
		}
		if calleeNode != nil && calleeNode.Span.Start > receiverNode.Span.End {
			gap := spanText(src, syntax.Span{Start: receiverNode.Span.End, End: calleeNode.Span.Start})
			if strings.Contains(gap, "&.") {
				safeNav = true
			}
		}
	}
	args := node.Child("args")
	if args != nil {
		end = args.Span.End
	}
	span := syntax.Span{Start: start, End: end}
	if span.End < span.Start {
		span.End = span.Start
	}
	rec := CallRecord{
		ID:             callIDFor(source, span),
		Source:         source,
		Callee:         callee,
		Receiver:       receiverLabel,
		Span:           span,
		ArgForm:        ArgUnknown,
		ContextReasons: append([]string(nil), reasons...),
		Unconditional:  len(reasons) == 0,
	}
	if safeNav {
		rec.ContextReasons = appendUniqueReason(rec.ContextReasons, ContextConditional)
		rec.Unconditional = false
	}
	if receiverLabel == ReceiverUnsupported {
		rec.Status = CallUnrecognizedReceiver
		rec.SkipReason = "unrecognized-receiver"
		return rec
	}
	if callee == "" || (callee != CalleeRequire && callee != CalleeRequireRelative) {
		rec.Status = CallUnknown
		rec.SkipReason = "unsupported-callee"
		return rec
	}
	if args != nil && args.HasErrors() {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "parse-error"
		return rec
	}
	if calleeNode != nil && calleeNode.HasErrors() {
		rec.Status = CallUnknown
		rec.SkipReason = "parse-error"
		return rec
	}
	if args == nil {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "missing-argument"
		return rec
	}
	var argNodes []*syntax.Node
	validShape := true
	for _, child := range args.Children {
		if child.Field == "arg" {
			argNodes = append(argNodes, child)
			continue
		}
		if child.Kind == syntax.NodeMissingToken || child.Kind == syntax.NodeErrorNode ||
			child.Kind == syntax.NodeUnsupportedNode || child.Field == "error" {
			validShape = false
		}
	}
	if args.HasErrors() || !validShape {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "parse-error"
		return rec
	}
	if len(argNodes) == 0 {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "missing-argument"
		return rec
	}
	if len(argNodes) != 1 {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "multiple-arguments"
		return rec
	}
	arg := argNodes[0]
	if arg == nil || arg.HasErrors() {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "parse-error"
		return rec
	}
	if arg.Kind == syntax.NodeUnaryExpression {
		switch arg.Extra {
		case "*", "**", "&":
			rec.Status = CallInvalidArguments
			rec.SkipReason = "splat-or-keyword-argument"
			return rec
		}
	}
	if arg.Kind == syntax.NodeHashPair {
		rec.Status = CallInvalidArguments
		rec.SkipReason = "keyword-argument"
		return rec
	}
	// M1 parser represents a command-call statement modifier such as
	// `require 'x' if cond` as a modifier node inside the command argument list.
	// Unwrap only that command-call form; parenthesized conditional arguments
	// remain non-static and produce no edge.
	if arg.Kind == syntax.NodeStatementModifier && args.Span.Start == argNodes[0].Span.Start {
		if !arg.HasErrors() {
			if inner := arg.Child("expression"); inner != nil && !inner.HasErrors() {
				arg = inner
				reason := ContextConditional
				switch argNodes[0].Extra {
				case "while", "until":
					reason = ContextLoop
				case "rescue":
					reason = ContextRescue
				}
				rec.ContextReasons = appendUniqueReason(rec.ContextReasons, reason)
				rec.Unconditional = false
			}
		}
	}
	value, form, ok := foldPathExpression(src, arg)
	if !ok {
		rec.Status = CallUnknown
		rec.SkipReason = pathSkipReason(arg)
		return rec
	}
	rec.Status = CallExtracted
	rec.ArgForm = form
	rec.RawPath = value
	return rec
}

func pathSkipReason(n *syntax.Node) string {
	if n == nil {
		return "non-static-expression"
	}
	switch n.Kind {
	case syntax.NodeStringLiteral:
		return "interpolated-string"
	case syntax.NodePercentLiteral:
		return "percent-literal"
	case syntax.NodeHeredocLiteral:
		return "heredoc"
	case syntax.NodeVariableReference, syntax.NodeConstantReference:
		return "variable-or-constant"
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall, syntax.NodeCallExpression,
		syntax.NodeCommandCall, syntax.NodeRequireCall, syntax.NodeIndexExpression:
		return "method-or-call-expression"
	case syntax.NodeUnaryExpression:
		return "unary-expression"
	case syntax.NodeOperatorExpression:
		return "non-concat-operator"
	case syntax.NodeParenthesizedExpression:
		return "parenthesized-non-static-expression"
	default:
		return "non-static-expression"
	}
}

func spanText(src []byte, span syntax.Span) string {
	if span.Start < 0 || span.End > len(src) || span.Start >= span.End {
		return ""
	}
	return string(src[span.Start:span.End])
}

func foldPathExpression(src []byte, n *syntax.Node) (string, ArgForm, bool) {
	if n == nil || n.HasErrors() {
		return "", ArgUnknown, false
	}
	switch n.Kind {
	case syntax.NodeStringLiteral:
		raw := spanText(src, n.Span)
		if len(raw) < 2 || (raw[0] != '\'' && raw[0] != '"') || raw[len(raw)-1] != raw[0] {
			return "", ArgUnknown, false
		}
		val, ok := parser.DecodeStringLiteral(raw)
		if !ok {
			return "", ArgUnknown, false
		}
		return val, ArgStringLiteral, true
	case syntax.NodeParenthesizedExpression:
		var expr *syntax.Node
		count := 0
		for _, child := range n.Children {
			if child.Field == "expression" {
				expr = child
				count++
			} else if child.Kind == syntax.NodeErrorNode || child.Kind == syntax.NodeMissingToken {
				return "", ArgUnknown, false
			}
		}
		if count != 1 || expr == nil {
			return "", ArgUnknown, false
		}
		val, _, ok := foldPathExpression(src, expr)
		if !ok {
			return "", ArgUnknown, false
		}
		return val, ArgParenthesized, true
	case syntax.NodeOperatorExpression:
		if n.Extra != "+" || len(n.Children) != 2 {
			return "", ArgUnknown, false
		}
		left := n.Child("left")
		right := n.Child("right")
		if left == nil || right == nil {
			return "", ArgUnknown, false
		}
		lv, _, lok := foldPathExpression(src, left)
		rv, _, rok := foldPathExpression(src, right)
		if !lok || !rok {
			return "", ArgUnknown, false
		}
		return lv + rv, ArgConcat, true
	}
	return "", ArgUnknown, false
}

func sortCallRecords(calls []CallRecord) {
	sort.SliceStable(calls, func(i, j int) bool {
		if calls[i].Span.Start != calls[j].Span.Start {
			return calls[i].Span.Start < calls[j].Span.Start
		}
		if calls[i].Span.End != calls[j].Span.End {
			return calls[i].Span.End < calls[j].Span.End
		}
		return calls[i].ID < calls[j].ID
	})
}
