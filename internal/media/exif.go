package media

import "bytes"

// StripEXIF removes JPEG APP1 segments (EXIF and XMP) while keeping every
// other marker and the compressed scan data untouched. It returns the input
// unchanged when it is not a JPEG or has no APP1 segment.
func StripEXIF(data []byte) ([]byte, bool) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return data, false
	}
	var out bytes.Buffer
	out.Grow(len(data))
	out.Write(data[:2]) // SOI
	i := 2
	removed := false
	for i+3 < len(data) {
		if data[i] != 0xFF {
			break
		}
		marker := data[i+1]
		// Standalone markers without a length field.
		if marker == 0xD8 || marker == 0xD9 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			out.Write(data[i : i+2])
			i += 2
			if marker == 0xD9 {
				out.Write(data[i:])
				return out.Bytes(), removed
			}
			continue
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		if segLen < 2 || i+2+segLen > len(data) {
			break
		}
		seg := data[i : i+2+segLen]
		if marker == 0xE1 {
			removed = true
		} else {
			out.Write(seg)
		}
		i += 2 + segLen
		if marker == 0xDA { // start of scan: copy the rest as-is
			out.Write(data[i:])
			return out.Bytes(), removed
		}
	}
	if !removed {
		return data, false
	}
	return out.Bytes(), true
}
