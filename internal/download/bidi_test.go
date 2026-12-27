package download

import "testing"

func TestIsBidiFormatRune(t *testing.T) {
	blocked := []rune{
		0x061C, // ARABIC LETTER MARK
		0x200E, // LRM
		0x200F, // RLM
		0x202A, // LRE
		0x202B, // RLE
		0x202C, // PDF
		0x202D, // LRO
		0x202E, // RLO (extension spoofing)
		0x2066, // LRI
		0x2067, // RLI
		0x2068, // FSI
		0x2069, // PDI
	}
	for _, r := range blocked {
		if !isBidiFormatRune(r) {
			t.Errorf("isBidiFormatRune(U+%04X) = false, want true", r)
		}
	}
	allowed := []rune{'a', '1', 'أ', 'م', 'س', 'َ', '_', '.', '-'}
	for _, r := range allowed {
		if isBidiFormatRune(r) {
			t.Errorf("isBidiFormatRune(U+%04X %q) = true, want false", r, r)
		}
	}
}
