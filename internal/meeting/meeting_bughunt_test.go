package meeting

import (
	"errors"
	"testing"
)

func TestJoinRejectsFormatCharacterNames(t *testing.T) {
	// Bidi overrides, isolates and zero-width spaces (category Cf) change how a
	// stored name renders, so a joiner could show up under someone else's look.
	for _, format := range []rune{0x202E, 0x2066, 0x200B, 0xFEFF} {
		name := "ab" + string(format) + "cd"
		m := New(2)
		if _, err := m.Join(name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Join(U+%04X name) error = %v, want ErrInvalidName", format, err)
		}
	}
}

func TestJoinAllowsEmojiSubdivisionFlagNames(t *testing.T) {
	// The England flag is a black flag followed by tag letters and the cancel
	// tag (U+E007F). Those tag characters are category Cf but are part of the
	// emoji sequence, so the name stays valid.
	m := New(2)
	name := string([]rune{0x1F3F4, 0xE0067, 0xE0062, 0xE0065, 0xE006E, 0xE0067, 0xE007F})
	if _, err := m.Join(name); err != nil {
		t.Fatalf("Join(England flag sequence) error = %v", err)
	}
}

func TestJoinAllowsZeroWidthJoinersInEmojiNames(t *testing.T) {
	// A zero-width joiner glues emoji sequences together and is not a spoofing
	// vector, so names that use it stay valid.
	m := New(2)
	name := string(rune(0x1F469)) + string(rune(0x200D)) + string(rune(0x1F4BB))
	if _, err := m.Join(name); err != nil {
		t.Fatalf("Join(emoji ZWJ sequence) error = %v", err)
	}
}
