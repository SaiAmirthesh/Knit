package qr

import (
	"strings"
	"testing"
)

func TestFormatBitsL(t *testing.T) {
	// ISO/IEC 18004 Table C.1: EC Level L (01), Mask 0 -> 0x77C4.
	if got := formatBitsL(0); got != 0x77C4 {
		t.Fatalf("formatBitsL(0) = 0x%04X, want 0x77C4", got)
	}
	// EC Level L, Mask 1 -> 0x72F3.
	if got := formatBitsL(1); got != 0x72F3 {
		t.Fatalf("formatBitsL(1) = 0x%04X, want 0x72F3", got)
	}
}

func TestEncodeSizesAndFinders(t *testing.T) {
	cases := []struct {
		text     string
		wantSize int
	}{
		{"knit://10.0.0.1:9", 21},                                  // 17 bytes -> V1
		{"knit://192.168.1.42:9443#aB3!x9Q", 25},                   // 30 bytes -> V2
		{"knit://[2001:db8:85a3::8a2e:370:7334]:9443#aB3!x9Q", 29}, // 50 bytes -> V3
		{strings.Repeat("x", 120), 41},                             // 120 bytes -> V6
	}

	for _, tc := range cases {
		m, err := Encode(tc.text)
		if err != nil {
			t.Fatalf("Encode(%q): %v", tc.text, err)
		}
		if m.Size != tc.wantSize {
			t.Fatalf("Encode(%q) size=%d, want %d", tc.text, m.Size, tc.wantSize)
		}
		// Verify top-left, top-right, bottom-left finder centers are dark.
		if !m.Modules[3][3] || !m.Modules[3][m.Size-4] || !m.Modules[m.Size-4][3] {
			t.Fatalf("finder center missing for size %d", m.Size)
		}
		// Verify dark module.
		if !m.Modules[m.Size-8][8] {
			t.Fatalf("mandatory dark module missing for size %d", m.Size)
		}
		rendered := m.RenderTerminal()
		if !strings.Contains(rendered, "█") || !strings.Contains(rendered, "\n") {
			t.Fatalf("unexpected rendered QR output")
		}
	}

	if _, err := Encode(strings.Repeat("x", 200)); err == nil {
		t.Fatal("expected error for oversized QR input")
	}
}
