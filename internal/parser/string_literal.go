package parser

// DecodeStringLiteral decodes a non-interpolated single- or double-quoted Ruby
// string token lexeme using the M1 literal decoder. It rejects backtick,
// percent/heredoc, malformed, and interpolated string forms. It is an additive
// consumer helper for F18 static require path folding; it does not change M1
// parsing or RequireCalls semantics.
func DecodeStringLiteral(lex string) (string, bool) {
	if len(lex) < 2 {
		return "", false
	}
	quote := lex[0]
	if (quote != '\'' && quote != '"') || lex[len(lex)-1] != quote {
		return "", false
	}
	if quote == '"' {
		inner := lex[1 : len(lex)-1]
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' {
				i++
				continue
			}
			if inner[i] == '#' && i+1 < len(inner) {
				switch inner[i+1] {
				case '{', '@', '$':
					return "", false
				}
			}
		}
	}
	return decodeRubyString(lex)
}
