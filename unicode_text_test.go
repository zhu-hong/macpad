package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func decodeUnicodeChunks(chunks [][]uint16) []string {
	decoded := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		decoded = append(decoded, string(utf16.Decode(chunk)))
	}
	return decoded
}

func TestSplitUnicodeTextKeepsShortTextInOneChunk(t *testing.T) {
	chunks := splitUnicodeText("你好，Mac 👋", 16)
	if len(chunks) != 1 {
		t.Fatalf("chunks = %#v, want one chunk", chunks)
	}
	if got := string(utf16.Decode(chunks[0])); got != "你好，Mac 👋" {
		t.Fatalf("decoded chunk = %q", got)
	}
}

func TestSplitUnicodeTextRespectsTheUTF16UnitLimit(t *testing.T) {
	chunks := splitUnicodeText(strings.Repeat("中", 20), 8)
	want := []string{"中中中中中中中中", "中中中中中中中中", "中中中中"}
	if !reflect.DeepEqual(decodeUnicodeChunks(chunks), want) {
		t.Fatalf("chunks = %#v, want %#v", decodeUnicodeChunks(chunks), want)
	}
}

func TestSplitUnicodeTextDoesNotSplitEmojiSurrogatePairs(t *testing.T) {
	chunks := splitUnicodeText(strings.Repeat("😀", 5), 4)
	want := []string{"😀😀", "😀😀", "😀"}
	if !reflect.DeepEqual(decodeUnicodeChunks(chunks), want) {
		t.Fatalf("chunks = %#v, want %#v", decodeUnicodeChunks(chunks), want)
	}
	for _, chunk := range chunks {
		for i, unit := range chunk {
			if unit >= 0xDC00 && unit <= 0xDFFF {
				if i == 0 || chunk[i-1] < 0xD800 || chunk[i-1] > 0xDBFF {
					t.Fatalf("chunk starts with a lone low surrogate: %#v", chunk)
				}
			}
		}
	}
}

func TestSplitUnicodeTextKeepsCombiningClustersTogether(t *testing.T) {
	clusters := []string{"e\u0301", "e\u0301", "e\u0301"}
	chunks := splitUnicodeText(strings.Join(clusters, ""), 2)
	if !reflect.DeepEqual(decodeUnicodeChunks(chunks), clusters) {
		t.Fatalf("chunks = %#v, want the three decomposed clusters", decodeUnicodeChunks(chunks))
	}
}

func TestSplitUnicodeTextKeepsEmojiClustersTogetherWhenTheyFit(t *testing.T) {
	text := "A🇨🇳👨‍👩‍👧‍👦B"
	chunks := splitUnicodeText(text, 16)
	want := []string{"A🇨🇳👨‍👩‍👧‍👦", "B"}
	if !reflect.DeepEqual(decodeUnicodeChunks(chunks), want) {
		t.Fatalf("chunks = %#v, want %#v", decodeUnicodeChunks(chunks), want)
	}
}

func TestSplitUnicodeTextSendsLineBreaksAsTheirOwnEvents(t *testing.T) {
	chunks := splitUnicodeText("你好\nworld\n", 16)
	want := []string{"你好", "\n", "world", "\n"}
	if !reflect.DeepEqual(decodeUnicodeChunks(chunks), want) {
		t.Fatalf("chunks = %#v, want %#v", decodeUnicodeChunks(chunks), want)
	}
	for _, chunk := range chunks {
		text := string(utf16.Decode(chunk))
		if len([]rune(text)) > 1 && strings.HasPrefix(text, "\n") {
			t.Fatalf("multi-character chunk starts with newline: %q", text)
		}
	}
}

func TestSplitUnicodeTextHandlesPayloadWhoseNextChunkStartedWithNewline(t *testing.T) {
	text := "你好，Mac！👋\nSecond line: café — 123\n家庭：👨‍👩‍👧‍👦\n最后一行 ✅\n"
	chunks := splitUnicodeText(text, 16)
	joined := strings.Join(decodeUnicodeChunks(chunks), "")
	if joined != text {
		t.Fatalf("rejoined chunks = %q, want %q", joined, text)
	}
	for _, chunk := range chunks {
		units := len(chunk)
		if units > 16 {
			t.Fatalf("chunk has %d UTF-16 units: %#v", units, chunk)
		}
		decoded := string(utf16.Decode(chunk))
		if len([]rune(decoded)) > 1 && strings.HasPrefix(decoded, "\n") {
			t.Fatalf("multi-character chunk starts with newline: %q", decoded)
		}
	}
}

func TestSplitUnicodeTextCanBreakAnOversizedClusterWithoutBreakingSurrogates(t *testing.T) {
	text := "👨‍👩‍👧‍👦"
	chunks := splitUnicodeText(text, 4)
	if got := strings.Join(decodeUnicodeChunks(chunks), ""); got != text {
		t.Fatalf("rejoined chunks = %q, want %q", got, text)
	}
	for _, chunk := range chunks {
		if len(chunk) > 4 && len(chunk) != 2 {
			t.Fatalf("chunk %#v exceeds the limit without being a single code point", chunk)
		}
		if len(chunk) == 0 {
			t.Fatal("empty chunk")
		}
	}
}

func TestSplitUnicodeTextEmptyAndInvalidLimit(t *testing.T) {
	if got := splitUnicodeText("", 16); len(got) != 0 {
		t.Fatalf("empty text returned %#v", got)
	}
	if got := splitUnicodeText("abc", 0); len(got) != 0 {
		t.Fatalf("zero limit returned %#v", got)
	}
}
