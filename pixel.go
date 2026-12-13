package emotecount

import (
	"bytes"
	"encoding/binary"
)

func firstWebPFrame(data []byte) []byte {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return data
	}
	for pos := 12; pos+8 <= len(data); {
		n := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		end := pos + 8 + n
		if n < 0 || end > len(data) {
			return data
		}
		if string(data[pos:pos+4]) == "ANMF" && n >= 16 {
			frame := data[pos+8 : end]
			payload := frame[16:]
			w := int(frame[6]) | int(frame[7])<<8 | int(frame[8])<<16
			h := int(frame[9]) | int(frame[10])<<8 | int(frame[11])<<16
			out := make([]byte, 30)
			copy(out, "RIFF")
			copy(out[8:], "WEBPVP8X")
			binary.LittleEndian.PutUint32(out[16:20], 10)
			if bytes.Contains(payload, []byte("ALPH")) {
				out[20] = 16
			}
			out[24] = byte(w)
			out[25] = byte(w >> 8)
			out[26] = byte(w >> 16)
			out[27] = byte(h)
			out[28] = byte(h >> 8)
			out[29] = byte(h >> 16)
			out = append(out, payload...)
			binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
			return out
		}
		pos = end + (n & 1)
	}
	return data
}
