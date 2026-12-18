package textdirection

import (
	"testing"

	"gioui.org/io/system"
)

func TestForText(t *testing.T) {
	tests := []struct {
		name string
		text string
		base system.TextDirection
		want system.TextDirection
	}{
		{name: "English first", text: "hello مرحبا", base: system.RTL, want: system.LTR},
		{name: "Arabic first", text: "مرحبا hello", base: system.LTR, want: system.RTL},
		{name: "leading numbers and punctuation", text: " ١٢٣ (مرحبا)", base: system.LTR, want: system.RTL},
		{name: "leading emoji and Arabic", text: "👋 السلام عليكم", base: system.LTR, want: system.RTL},
		{name: "Arabic isolate does not set paragraph direction", text: "\u2068مرحبا\u2069 hello", base: system.RTL, want: system.LTR},
		{name: "English isolate does not set paragraph direction", text: "\u2068hello\u2069 مرحبا", base: system.LTR, want: system.RTL},
		{name: "nested isolates skipped", text: "\u2068\u2066abc\u2069def\u2069 مرحبا", base: system.LTR, want: system.RTL},
		{name: "numbers preserve fallback", text: "123 ٤٥٦", base: system.RTL, want: system.RTL},
		{name: "empty preserves fallback", text: "", base: system.LTR, want: system.LTR},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			locale := system.Locale{Language: "en-US", Direction: tt.base}
			got := ForText(locale, tt.text)
			if got.Direction != tt.want {
				t.Fatalf("ForText(%q).Direction = %v, want %v", tt.text, got.Direction, tt.want)
			}
			if got.Language != locale.Language {
				t.Fatalf("ForText changed language to %q, want %q", got.Language, locale.Language)
			}
		})
	}
}

func TestLastParagraphDirection(t *testing.T) {
	tests := []struct {
		name string
		text string
		want system.TextDirection
	}{
		{name: "Arabic then English", text: "مرحبا\nHello world", want: system.LTR},
		{name: "English then Arabic", text: "Hello world\nمرحبا بالعالم", want: system.RTL},
		{name: "trailing newlines ignored", text: "مرحبا بالعالم\n\n", want: system.RTL},
		{name: "single Arabic paragraph", text: "السلام عليكم", want: system.RTL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LastParagraphDirection(tt.text, system.LTR); got != tt.want {
				t.Fatalf("LastParagraphDirection(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}
