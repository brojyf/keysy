package naming

import (
	"strings"
	"unicode/utf8"
)

func Valid(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= 32 && !strings.ContainsRune(name, '\x00')
}
