package media

import (
	"bytes"
	"testing"
)

func jpegWithEXIF() []byte {
	// SOI + APP1(EXIF) + APP0(JFIF minimal) + SOS + EOI
	app1 := []byte{0xFF, 0xE1, 0x00, 0x12}
	app1 = append(app1, []byte("Exif\x00\x00MM\x00\x2a")...)
	app1 = append(app1, make([]byte, 6)...)
	app0 := []byte{0xFF, 0xE0, 0x00, 0x08, 'J', 'F', 'I', 'F', 0x00, 0x01}
	rest := []byte{0xFF, 0xDA, 0x00, 0x02, 0x01, 0x02, 0xFF, 0xD9}
	out := []byte{0xFF, 0xD8}
	out = append(out, app1...)
	out = append(out, app0...)
	out = append(out, rest...)
	return out
}

func TestStripEXIFRemovesAPP1(t *testing.T) {
	in := jpegWithEXIF()
	out, changed := StripEXIF(in)
	if !changed {
		t.Fatal("expected APP1 removal")
	}
	if bytes.Contains(out, []byte("Exif")) {
		t.Fatal("EXIF marker still present")
	}
	if !bytes.HasPrefix(out, []byte{0xFF, 0xD8}) || !bytes.HasSuffix(out, []byte{0xFF, 0xD9}) {
		t.Fatal("SOI/EOI not preserved")
	}
	if !bytes.Contains(out, []byte("JFIF")) {
		t.Fatal("APP0 should be preserved")
	}
}

func TestStripEXIFNoopForPNG(t *testing.T) {
	in := []byte("\x89PNG\r\n\x1a\n")
	out, changed := StripEXIF(in)
	if changed || !bytes.Equal(in, out) {
		t.Fatal("non-JPEG must be returned unchanged")
	}
}
