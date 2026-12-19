package journal

import (
	"strings"
	"unicode"
)

// PLLower lowercases s rune by rune, with the Polish special case for
// U+0130 (İ -> "i\u0307") matching toLocaleLowerCase('pl').
func PLLower(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 'İ' {
			b.WriteString("i\u0307")
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

const plAlphabet = "aąbcćdeęfghijklłmnńoópqrsśtuvwxyzźż"

var plRank = func() map[rune]int {
	m := make(map[rune]int)
	for i, r := range plAlphabet {
		m[r] = i
	}
	return m
}()

const plUnknownBase = 10000

func plRuneRank(r rune) int {
	if rank, ok := plRank[r]; ok {
		return rank
	}
	return plUnknownBase + int(r)
}

// PLCompare compares two strings in Polish collation order approximating
// localeCompare('pl') for the characters this app sorts (ids, entry order
// ties): case-insensitive primary comparison by the Polish alphabet table,
// unknown characters after all known ones ordered by code point, then
// shorter first, then a raw byte-wise tie-break. Documented limitation:
// full ICU collation subtleties (digraphs, punctuation weighting) are not
// reproduced.
func PLCompare(a, b string) int {
	la := []rune(PLLower(a))
	lb := []rune(PLLower(b))
	for i := 0; i < len(la) && i < len(lb); i++ {
		ra, rb := plRuneRank(la[i]), plRuneRank(lb[i])
		if ra != rb {
			if ra < rb {
				return -1
			}
			return 1
		}
	}
	if len(la) != len(lb) {
		if len(la) < len(lb) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}
