package database

import "strings"

// Only unquoted words outside parentheses matter when checking a table filter.
// Subqueries in WHERE expressions and semicolons in quoted values are allowed.
func sqlTopLevelWords(sql string) []string {
	var words []string
	depth := 0
	for i := 0; i < len(sql); {
		if strings.HasPrefix(sql[i:], "--") {
			if n := strings.IndexByte(sql[i:], '\n'); n >= 0 {
				i += n + 1
				continue
			}
			break
		}
		if strings.HasPrefix(sql[i:], "/*") {
			n := 1
			i += 2
			for i < len(sql) && n > 0 {
				if strings.HasPrefix(sql[i:], "/*") {
					n++
					i += 2
				} else if strings.HasPrefix(sql[i:], "*/") {
					n--
					i += 2
				} else {
					i++
				}
			}
			continue
		}
		c := sql[i]
		if c == '\'' || c == '"' {
			escape := c == '\'' && i > 0 && (sql[i-1] == 'e' || sql[i-1] == 'E')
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
					continue
				}
			}
		}
		if c == '(' {
			depth++
			i++
			continue
		}
		if c == ')' {
			depth--
			i++
			continue
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' {
			end := i + 1
			for end < len(sql) && ((sql[end] >= 'a' && sql[end] <= 'z') || (sql[end] >= 'A' && sql[end] <= 'Z') || (sql[end] >= '0' && sql[end] <= '9') || sql[end] == '_' || sql[end] == '$') {
				end++
			}
			if depth == 0 {
				words = append(words, strings.ToUpper(sql[i:end]))
			}
			i = end
			continue
		}
		i++
	}
	return words
}
