package main

import (
	"unicode/utf16"

	"github.com/rivo/uniseg"
)

// CGEventKeyboardSetUnicodeString has historically truncated long payloads and
// some apps reorder individually posted characters. Batch complete grapheme
// clusters into short UTF-16 chunks, staying under the event API's safe limit.
const maxTextChunkUnits = 16

func splitUnicodeText(text string, maxUnits int) [][]uint16 {
	if text == "" || maxUnits <= 0 {
		return nil
	}

	var chunks [][]uint16
	current := make([]uint16, 0, maxUnits)
	flush := func() {
		if len(current) == 0 {
			return
		}
		chunk := append([]uint16(nil), current...)
		chunks = append(chunks, chunk)
		current = current[:0]
	}

	clusterer := uniseg.NewGraphemes(text)
	for clusterer.Next() {
		runes := clusterer.Runes()
		units := utf16.Encode(runes)
		if isLineBreakCluster(runes) {
			// A multi-character key event whose first character is a newline
			// makes NSTextView stop after inserting the newline (the rest of
			// the event is lost). Always send line breaks as their own event,
			// then continue with a fresh chunk for the next line.
			flush()
			chunks = append(chunks, units)
			continue
		}
		if len(units) > maxUnits {
			// Rare oversized clusters must be split somewhere. Prefer a code
			// point boundary so a UTF-16 surrogate pair is never broken.
			flush()
			for _, runeValue := range runes {
				encoded := utf16.Encode([]rune{runeValue})
				if len(current) > 0 && len(current)+len(encoded) > maxUnits {
					flush()
				}
				current = append(current, encoded...)
			}
			continue
		}
		if len(current) > 0 && len(current)+len(units) > maxUnits {
			flush()
		}
		current = append(current, units...)
	}
	flush()
	return chunks
}

func isLineBreakCluster(runes []rune) bool {
	if len(runes) == 0 {
		return false
	}
	for _, runeValue := range runes {
		if runeValue != '\n' && runeValue != '\r' {
			return false
		}
	}
	return true
}
