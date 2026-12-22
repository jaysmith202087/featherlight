package cli

// Plain-text look-alikes for characters a terminal can't draw. The Windows 7
// console with its default raster font can only draw the characters of its
// code page (437 or 850 in most Western countries), and the classic Windows
// console can't draw emoji at all; without these, Claude's dashes, curly
// quotes and bullets would all show as "?".

// latin1Upper holds look-alikes for U+00C0-U+00FF; '*' marks the entries
// in fallbackMulti.
const latin1Upper = "AAAAAA*CEEEEIIII" + "DNOOOOOxOUUUUY**" +
	"aaaaaa*ceeeeiiii" + "dnooooo/ouuuuy*y"

// latinExtA holds look-alikes for U+0100-U+017F; '*' marks the entries in
// fallbackMulti.
const latinExtA = "AaAaAaCcCcCcCcDd" + "DdEeEeEeEeEeGgGg" +
	"GgGgHhHhIiIiIiIi" + "Ii**JjKkkLlLlLlL" +
	"lLlNnNnNnnNnOoOo" + "Oo**RrRrRrSsSsSs" +
	"SsTtTtTtUuUuUuUu" + "UuUuWwYyYZzZzZzs"

var fallbackMulti = map[rune]string{
	'Æ': "AE", 'Þ': "Th", 'ß': "ss", 'æ': "ae", 'þ': "th",
	'Ĳ': "IJ", 'ĳ': "ij", 'Œ': "OE", 'œ': "oe",
}

var fallbackPunct = map[rune]string{
	// Spaces and invisible characters.
	0x00A0: " ", 0x2002: " ", 0x2003: " ", 0x2004: " ", 0x2005: " ",
	0x2006: " ", 0x2007: " ", 0x2008: " ", 0x2009: " ", 0x200A: " ",
	0x202F: " ", 0x00AD: "", 0x200B: "", 0x200C: "", 0x200D: "",
	0x2060: "", 0xFEFF: "",
	// Dashes, quotes and dots.
	0x2010: "-", 0x2011: "-", 0x2012: "-", 0x2013: "-", 0x2212: "-",
	0x2014: "--", 0x2015: "--",
	0x2018: "'", 0x2019: "'", 0x201A: "'", 0x201B: "'", 0x2032: "'",
	0x201C: `"`, 0x201D: `"`, 0x201E: `"`, 0x201F: `"`, 0x2033: `"`,
	0x2039: "<", 0x203A: ">", 0x00AB: "<<", 0x00BB: ">>",
	0x2026: "...", 0x00B7: ".", 0x2022: "*", 0x2023: ">", 0x2043: "-",
	0x25CF: "*", 0x25CB: "o", 0x25E6: "o", 0x25AA: "*", 0x25A0: "#",
	// Arrows and maths.
	0x2192: "->", 0x2190: "<-", 0x2194: "<->", 0x21D2: "=>", 0x21D0: "<=",
	0x21D4: "<=>", 0x2191: "^", 0x2193: "v", 0x279C: "->", 0x27A1: "->",
	0x2264: "<=", 0x2265: ">=", 0x2260: "!=", 0x2248: "~", 0x2261: "==",
	0x00D7: "x", 0x00F7: "/", 0x00B1: "+/-", 0x221E: "inf", 0x221A: "sqrt",
	0x00B0: " deg", 0x00BD: "1/2", 0x00BC: "1/4", 0x00BE: "3/4",
	0x00B2: "^2", 0x00B3: "^3", 0x00B9: "^1",
	// Symbols.
	0x00A9: "(c)", 0x00AE: "(R)", 0x2122: "(TM)", 0x20AC: "EUR",
	0x00A3: "GBP", 0x00A5: "JPY", 0x00A2: "c", 0x00A7: "S.", 0x00B6: "P.",
	0x2020: "+", 0x2021: "++", 0x2030: "o/oo",
	0x2713: "v", 0x2714: "v", 0x2705: "[v]", 0x2611: "[v]", 0x2610: "[ ]",
	0x2717: "x", 0x2718: "x", 0x274C: "[x]", 0x2612: "[x]",
	0x26A0: "(!)", 0x2757: "!", 0x2753: "?", 0x2B50: "*", 0x2605: "*",
	0x2606: "*",
	// Box drawing (used in tables).
	0x2500: "-", 0x2501: "-", 0x2502: "|", 0x2503: "|", 0x2550: "=",
	0x2551: "|", 0x250C: "+", 0x2510: "+", 0x2514: "+", 0x2518: "+",
	0x251C: "+", 0x2524: "+", 0x252C: "+", 0x2534: "+", 0x253C: "+",
	0x2554: "+", 0x2557: "+", 0x255A: "+", 0x255D: "+",
}

// fallbackText returns a plain-text look-alike for a character the terminal
// can't draw: an ASCII spelling for common punctuation and symbols, the
// base letter for accented Latin letters, nothing for combining marks,
// invisible characters and emoji, and "?" for anything else.
func fallbackText(r rune) string {
	if s, ok := fallbackPunct[r]; ok {
		return s
	}
	if s, ok := fallbackMulti[r]; ok {
		return s
	}
	switch {
	case r >= 0xC0 && r <= 0xFF:
		return latin1Upper[r-0xC0 : r-0xC0+1]
	case r >= 0x100 && r <= 0x17F:
		return latinExtA[r-0x100 : r-0x100+1]
	case r >= 0x300 && r <= 0x36F, r >= 0xFE00 && r <= 0xFE0F:
		return "" // combining accents, emoji variation selectors
	case r > 0xFFFF:
		return "" // emoji and other characters the console can't draw
	}
	return "?"
}
