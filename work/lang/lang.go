// Package lang keeps Tiko's English-only text helpers.
package lang

import (
	"fmt"
	"strings"
)

// Set is a no-op because Tiko is English-only.
func Set(string) {}

// Shown always returns "en".
func Shown() string { return "en" }

// Chinese always returns false.
func Chinese() bool { return false }

// Traditional always returns false.
func Traditional() bool { return false }

// RightToLeft always returns false.
func RightToLeft() bool { return false }

// T returns s without any trailing disambiguation suffix ("text|ctx").
func T(s string) string {
	if i := strings.IndexByte(s, '|'); i >= 0 {
		return s[:i]
	}
	return s
}

// Hant returns s unchanged in English-only mode.
func Hant(s string) string { return s }

// F formats format with args.
func F(format string, args ...any) string {
	return fmt.Sprintf(T(format), args...)
}

// Signed returns s unchanged in left-to-right English mode.
func Signed(s string) string { return s }
