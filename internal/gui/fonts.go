package gui

import (
	"embed"
	"fmt"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/text"
)

//go:embed fonts/Manrope-Regular.ttf fonts/Manrope-Medium.ttf fonts/Manrope-SemiBold.ttf fonts/Manrope-Bold.ttf fonts/Manrope-ExtraBold.ttf fonts/OFL.txt
var fontFS embed.FS

// CSS-style weights (Gio weight is CSS weight - 400).
const (
	wRegular   font.Weight = 0
	wMedium    font.Weight = 100
	wSemiBold  font.Weight = 200
	wBold      font.Weight = 300
	wExtraBold font.Weight = 400
)

func loadFontCollection() ([]font.FontFace, error) {
	files := []struct {
		name   string
		weight font.Weight
	}{
		{"fonts/Manrope-Regular.ttf", wRegular},
		{"fonts/Manrope-Medium.ttf", wMedium},
		{"fonts/Manrope-SemiBold.ttf", wSemiBold},
		{"fonts/Manrope-Bold.ttf", wBold},
		{"fonts/Manrope-ExtraBold.ttf", wExtraBold},
	}
	faces := make([]font.FontFace, 0, len(files))
	for _, f := range files {
		data, err := fontFS.ReadFile(f.name)
		if err != nil {
			return nil, err
		}
		parsed, err := opentype.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
		faces = append(faces, font.FontFace{
			Font: font.Font{Typeface: "Manrope", Weight: f.weight},
			Face: parsed,
		})
	}
	return faces, nil
}

func newShaper() (*text.Shaper, error) {
	faces, err := loadFontCollection()
	if err != nil {
		return nil, err
	}
	return text.NewShaper(text.WithCollection(faces), text.NoSystemFonts()), nil
}
