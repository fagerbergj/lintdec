package main

import (
	"regexp"
	"strings"
)

type sqlStmt struct {
	startLine      int
	endLine        int
	text           string
	leadingComment string
}

var (
	sqlCreateTableRe = regexp.MustCompile(`(?is)^CREATE\s+(?:(?:GLOBAL|LOCAL)\s+)?(?:TEMP(?:ORARY)?|UNLOGGED\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:(?:"[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\s*\.\s*)?("[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\s*\(`)
	sqlAlterTableRe  = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?(?:(?:"[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\s*\.\s*)?("[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\b`)
	sqlCreateIndexRe = regexp.MustCompile(`(?is)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?(?:(?:"[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\s+)?ON\s+(?:ONLY\s+)?(?:(?:"[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\s*\.\s*)?("[^"]+"|` + "`[^`]+`" + `|[A-Za-z_][A-Za-z0-9_$]*)\b`)
)

func splitSQL(filePath string, src []byte) []Unit {
	stmts := splitSQLStatements(src)
	if len(stmts) == 0 {
		return nil
	}
	related := make(map[string][]string)
	for _, st := range stmts {
		if tbl := sqlRelatedTable(st.text); tbl != "" {
			related[tbl] = append(related[tbl], st.text)
		}
	}
	var units []Unit
	for _, st := range stmts {
		tbl := sqlCreatedTable(st.text)
		if tbl == "" {
			continue
		}
		units = append(units, Unit{
			Kind:    "SQLTable",
			File:    filePath,
			Start:   st.startLine,
			End:     st.endLine,
			Text:    st.text,
			Context: sqlTableContext(st.leadingComment, related[tbl]),
		})
	}
	return units
}

func sqlCreatedTable(stmt string) string {
	m := sqlCreateTableRe.FindStringSubmatch(stmt)
	if m == nil {
		return ""
	}
	return normSQLIdent(m[1])
}

func sqlRelatedTable(stmt string) string {
	if m := sqlAlterTableRe.FindStringSubmatch(stmt); m != nil {
		return normSQLIdent(m[1])
	}
	if m := sqlCreateIndexRe.FindStringSubmatch(stmt); m != nil {
		return normSQLIdent(m[1])
	}
	return ""
}

func normSQLIdent(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && ((raw[0] == '"' && raw[len(raw)-1] == '"') || (raw[0] == '`' && raw[len(raw)-1] == '`')) {
		raw = raw[1 : len(raw)-1]
	}
	return strings.ToLower(raw)
}

func sqlTableContext(leading string, followups []string) string {
	var parts []string
	if leading != "" {
		parts = append(parts, leading)
	}
	if len(followups) > 0 {
		parts = append(parts, "RELATED STATEMENTS IN THIS FILE:\n"+strings.Join(followups, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// splitSQLStatements splits a SQL file into semicolon-delimited top-level statements,
// respecting quotes, Postgres dollar-quoted strings, and SQL comments.
func splitSQLStatements(src []byte) []sqlStmt {
	s := string(src)
	var out []sqlStmt
	stmtStart := 0
	line := 1
	for i := 0; i < len(s); {
		if next, lines := skipSQLToken(s, i); next > i {
			i = next
			line += lines
			continue
		}
		if s[i] == ';' {
			if st, ok := buildSQLStmt(s[stmtStart:i+1], lineAt(s, stmtStart)); ok {
				out = append(out, st)
			}
			stmtStart = i + 1
		}
		if s[i] == '\n' {
			line++
		}
		i++
	}
	if stmtStart < len(s) {
		if st, ok := buildSQLStmt(s[stmtStart:], lineAt(s, stmtStart)); ok {
			out = append(out, st)
		}
	}
	return out
}

func skipSQLToken(s string, i int) (int, int) {
	ch := s[i]
	if ch == '-' && i+1 < len(s) && s[i+1] == '-' {
		return skipLineComment(s, i)
	}
	if ch == '/' && i+1 < len(s) && s[i+1] == '*' {
		return skipBlockComment(s, i)
	}
	if ch == '\'' || ch == '"' || ch == '`' {
		return skipSQLQuote(s, i, ch)
	}
	if ch == '$' {
		if tag, ok := dollarTag(s[i:]); ok {
			return skipDollarQuote(s, i, tag)
		}
	}
	return i, 0
}

func skipLineComment(s string, i int) (int, int) {
	if nl := strings.IndexByte(s[i:], '\n'); nl >= 0 {
		return i + nl + 1, 1
	}
	return len(s), 0
}

func skipBlockComment(s string, i int) (int, int) {
	depth, lines := 1, 0
	for j := i + 2; j < len(s); {
		if s[j] == '/' && j+1 < len(s) && s[j+1] == '*' {
			depth++
			j += 2
			continue
		}
		if s[j] == '*' && j+1 < len(s) && s[j+1] == '/' {
			depth--
			j += 2
			if depth == 0 {
				return j, lines
			}
			continue
		}
		if s[j] == '\n' {
			lines++
		}
		j++
	}
	return len(s), lines
}

func skipSQLQuote(s string, i int, quote byte) (int, int) {
	lines := 0
	for j := i + 1; j < len(s); j++ {
		if s[j] == '\n' {
			lines++
		}
		if s[j] == quote {
			if j+1 < len(s) && s[j+1] == quote {
				j++
				continue
			}
			return j + 1, lines
		}
	}
	return len(s), lines
}

func isDollarTagChar(c byte, pos int) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (pos > 1 && c >= '0' && c <= '9')
}

func dollarTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '$' {
			return s[:i+1], true
		}
		if !isDollarTagChar(c, i) {
			return "", false
		}
	}
	return "", false
}

func skipDollarQuote(s string, i int, tag string) (int, int) {
	end := strings.Index(s[i+len(tag):], tag)
	if end < 0 {
		return len(s), strings.Count(s[i:], "\n")
	}
	to := i + len(tag) + end + len(tag)
	return to, strings.Count(s[i:to], "\n")
}

func lineAt(s string, pos int) int {
	return 1 + strings.Count(s[:pos], "\n")
}

// buildSQLStmt separates leading comments from the SQL statement body so Start..End
// span the DDL itself while leading comments travel in Context.
func buildSQLStmt(raw string, baseLine int) (sqlStmt, bool) {
	var comments []string
	i := 0
	for i < len(raw) {
		if raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\r' || raw[i] == '\n' {
			i++
			continue
		}
		if raw[i] == '-' && i+1 < len(raw) && raw[i+1] == '-' {
			next, _ := skipLineComment(raw, i)
			comments = append(comments, strings.TrimSpace(raw[i:next]))
			i = next
			continue
		}
		if raw[i] == '/' && i+1 < len(raw) && raw[i+1] == '*' {
			next, _ := skipBlockComment(raw, i)
			comments = append(comments, strings.TrimSpace(raw[i:next]))
			i = next
			continue
		}
		break
	}
	body := strings.TrimSpace(raw[i:])
	if body == "" {
		return sqlStmt{}, false
	}
	startLine := baseLine + strings.Count(raw[:i], "\n")
	endLine := startLine + strings.Count(body, "\n")
	return sqlStmt{
		startLine:      startLine,
		endLine:        endLine,
		text:           body,
		leadingComment: strings.Join(comments, "\n"),
	}, true
}
