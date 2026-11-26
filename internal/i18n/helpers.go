package i18n

import "slices"

// Error returns an error whose English text is translated each time it is
// shown. Sentinel errors are made when the program starts, before the
// language is known, and the receiver's language may change while the
// service runs. Each call makes a distinct error, so errors.Is tells them
// apart.
func Error(text string) error { return &lazyError{text} }

type lazyError struct{ text string }

func (e *lazyError) Error() string { return T(e.text) }

// Variants lists text in English and in every translation, for names the
// service once wrote in one language and must still recognise after the
// language changed (the favorites channel list).
func Variants(text string) []string {
	out := []string{text}
	for _, l := range Languages {
		if s := lookup(l, text, 0, false); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
