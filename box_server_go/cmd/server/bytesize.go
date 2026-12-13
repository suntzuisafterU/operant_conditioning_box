package main

import (
	"fmt"
	"strconv"
	"strings"
)

// byteSize implements flag.Value for byte-count flags that accept a
// plain integer or a suffixed shorthand: K/Ki = 1<<10, M/Mi = 1<<20,
// G/Gi = 1<<30, T/Ti = 1<<40. Suffix is case-insensitive; trailing 'B'
// is tolerated. Empty string is a parse error so callers don't
// silently get zero.
//
// We use binary multipliers (1024-based) rather than SI (1000-based)
// to match how disk caps are typically reasoned about — "10 GiB cap"
// is what the operator means.
type byteSize struct{ Value int64 }

// Set parses the flag's text into Value. Implements flag.Value.
func (b *byteSize) Set(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("empty byte size")
	}
	// Peel off optional trailing 'B'/'b' first ("10MB" -> "10M") and
	// then optional 'i' ("10Mi" -> "10M") so the remaining last
	// character is just the multiplier letter (or a digit/decimal).
	if last := s[len(s)-1]; last == 'B' || last == 'b' {
		s = s[:len(s)-1]
	}
	if s == "" {
		return fmt.Errorf("empty byte size")
	}
	if last := s[len(s)-1]; last == 'i' || last == 'I' {
		s = s[:len(s)-1]
	}
	if s == "" {
		return fmt.Errorf("empty byte size")
	}

	mult := int64(1)
	switch last := s[len(s)-1]; last {
	case 'K', 'k':
		mult = 1 << 10
		s = s[:len(s)-1]
	case 'M', 'm':
		mult = 1 << 20
		s = s[:len(s)-1]
	case 'G', 'g':
		mult = 1 << 30
		s = s[:len(s)-1]
	case 'T', 't':
		mult = 1 << 40
		s = s[:len(s)-1]
	}

	if s == "" {
		return fmt.Errorf("missing numeric value before suffix")
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("parse byte size %q: %w", s, err)
	}
	if n < 0 {
		return fmt.Errorf("byte size must be non-negative, got %v", n)
	}
	b.Value = int64(n * float64(mult))
	return nil
}

// String implements flag.Value. Used by `-h` to render the default.
func (b *byteSize) String() string {
	if b == nil {
		return "0"
	}
	return strconv.FormatInt(b.Value, 10)
}
