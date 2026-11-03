package database

import "strings"

// Count simple-protocol statements without treating semicolons in SQL strings,
// identifiers, dollar-quoted bodies, comments, or parentheses as boundaries.
func postgresStatementCount(sql string, standardStrings bool) int {
	count, depth, blocks := 0, 0, 0
	content := false
	var previous string
	for i := 0; i < len(sql); {
		c := sql[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if strings.HasPrefix(sql[i:], "--") {
			if n := strings.IndexByte(sql[i:], '\n'); n >= 0 {
				i += n + 1
			} else {
				break
			}
			continue
		}
		if strings.HasPrefix(sql[i:], "/*") {
			nesting := 1
			i += 2
			for i < len(sql) && nesting > 0 {
				if strings.HasPrefix(sql[i:], "/*") {
					nesting++
					i += 2
				} else if strings.HasPrefix(sql[i:], "*/") {
					nesting--
					i += 2
				} else {
					i++
				}
			}
			continue
		}
		if c == ';' && depth == 0 && blocks == 0 {
			if content {
				count++
			}
			content = false
			previous = ""
			i++
			continue
		}
		content = true
		if c == '\'' || c == '"' {
			escape := c == '\'' && (!standardStrings || i > 0 && (sql[i-1] == 'e' || sql[i-1] == 'E'))
			quote := c
			i++
			for i < len(sql) {
				if escape && sql[i] == '\\' {
					i += min(2, len(sql)-i)
					continue
				}
				if sql[i] == quote {
					i++
					if i < len(sql) && sql[i] == quote {
						i++
						continue
					}
					break
				}
				i++
			}
			previous = ""
			continue
		}
		if c == '$' {
			end := i + 1
			for end < len(sql) && ((sql[end] >= 'a' && sql[end] <= 'z') || (sql[end] >= 'A' && sql[end] <= 'Z') || sql[end] == '_' || end > i+1 && sql[end] >= '0' && sql[end] <= '9') {
				end++
			}
			if end < len(sql) && sql[end] == '$' {
				tag := sql[i : end+1]
				if n := strings.Index(sql[end+1:], tag); n >= 0 {
					i = end + 1 + n + len(tag)
					previous = ""
					continue
				}
			}
		}
		if c == '(' {
			depth++
		}
		if c == ')' && depth > 0 {
			depth--
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' {
			end := i + 1
			for end < len(sql) && ((sql[end] >= 'a' && sql[end] <= 'z') || (sql[end] >= 'A' && sql[end] <= 'Z') || (sql[end] >= '0' && sql[end] <= '9') || sql[end] == '_' || sql[end] == '$') {
				end++
			}
			word := strings.ToUpper(sql[i:end])
			if word == "ATOMIC" && previous == "BEGIN" {
				blocks++
			} else if word == "CASE" && blocks > 0 {
				blocks++
			} else if word == "END" && blocks > 0 {
				blocks--
			}
			previous = word
			i = end
			continue
		}
		previous = ""
		i++
	}
	if content {
		count++
	}
	return max(1, count)
}
