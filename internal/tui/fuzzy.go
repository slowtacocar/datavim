package tui

import (
	"unicode"
)

// Match subsequences with bonuses for consecutive characters and word starts.
// Names are normalized once when metadata arrives, keeping typing inexpensive.
func fuzzyScore(query, target []rune) (int, bool) {
	if len(query) == 0 {
		return 0, true
	}
	score, pos, previous := 0, 0, -2
	for _, ch := range query {
		found := -1
		for pos < len(target) {
			if target[pos] == ch {
				found = pos
				pos++
				break
			}
			pos++
		}
		if found < 0 {
			return 0, false
		}
		score += 10
		if found == previous+1 {
			score += 12
		}
		if found == 0 || !unicode.IsLetter(target[found-1]) && !unicode.IsDigit(target[found-1]) {
			score += 16
		}
		if previous >= 0 {
			score -= min(6, found-previous-1)
		} else {
			score -= min(12, found)
		}
		previous = found
	}
	return score - len(target)/4, true
}
