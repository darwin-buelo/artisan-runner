package app

import "regexp"

// stripANSI removes common ANSI escape sequences (colors/cursor movement, OSC, etc.)
// from process output so the web UI doesn't show raw escape codes like "\x1b[37;44m".
//
// This is intentionally conservative: it strips formatting/control sequences while
// leaving printable text intact.
var (
	// OSC: ESC ] ... (BEL or ST)
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	// OSC (single-byte): 0x9D ... (BEL)
	ansiOSC8 = regexp.MustCompile(`\x9d[^\x07]*(?:\x07)`)
	// CSI: ESC [ ... final byte (@-~)
	ansiCSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// CSI (single-byte): 0x9B ... final byte (@-~)
	ansiCSI8 = regexp.MustCompile(`\x9b[0-9;?]*[ -/]*[@-~]`)
	// 2-byte sequences: ESC + one byte in @-Z \ - _
	ansi2 = regexp.MustCompile(`\x1b[@-Z\\-_]`)
	// Trailing incomplete CSI (can happen if a line is cut mid-sequence)
	ansiCSIIncomplete  = regexp.MustCompile(`\x1b\[[0-9;?;]*$`)
	ansiCSI8Incomplete = regexp.MustCompile(`\x9b[0-9;?;]*$`)
)

func sanitizeOutput(s string) string {
	// Remove known escape sequences first so we don't leave remnants like "[37;44m".
	s = ansiOSC.ReplaceAllString(s, "")
	s = ansiOSC8.ReplaceAllString(s, "")
	s = ansiCSI.ReplaceAllString(s, "")
	s = ansiCSI8.ReplaceAllString(s, "")
	s = ansi2.ReplaceAllString(s, "")
	s = ansiCSIIncomplete.ReplaceAllString(s, "")
	s = ansiCSI8Incomplete.ReplaceAllString(s, "")

	// Drop remaining C0 control chars (except tab). We already removed ESC sequences,
	// but this catches stray bytes like CR from spinners/progress output.
	//
	// Note: This is rune-based; for typical ASCII output it's fine and keeps UTF-8.
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '\t' || r == '\n' {
			out = append(out, r)
			continue
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
