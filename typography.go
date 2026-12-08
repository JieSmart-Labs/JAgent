package main

// Type scale: 15.5 body, major second (1.125), snapped to half points.
// Every constant is the size the text actually draws at; the name says
// what the size is for, so a call site reads as a role, not a number.
//
//	12.25  13.78  15.50  17.44  19.62  22.07  24.83  27.93  31.42  35.35
//	12.5   14     15.5   17.5   19.5   22     25     28     31.5   35.5
const (
	textMeta     float32 = 12.5 // captions, categories, hints
	textSmall    float32 = 14   // dense UI text, menu rows, pills
	textBody     float32 = 15.5 // navigation, list titles, editor
	textHeading  float32 = 17.5 // dialog titles
	textSection  float32 = 19.5 // section headings, large figures
	textWordmark float32 = 22   // small wordmark
	textDisplay  float32 = 35.5 // empty-state wordmark
)
