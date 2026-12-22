//go:build !windows

package textin

// Outside Windows, text that isn't UTF-8 is most likely an old file from a
// Windows machine, so it is read as Windows-1252.
func decodeLegacy(b []byte) (string, bool) { return decodeWindows1252(b) }

func legacyName() string { return "Windows-1252" }
