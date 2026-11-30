//go:build windows

package nativedialog

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestDropFilesData(t *testing.T) {
	data := dropFilesData([]string{`C:\Копии\отчёт.pdf`, `C:\b.txt`})
	if binary.LittleEndian.Uint32(data[0:]) != 20 || binary.LittleEndian.Uint32(data[16:]) != 1 {
		t.Fatalf("заголовок DROPFILES: % x", data[:20])
	}
	chars := make([]uint16, (len(data)-20)/2)
	for i := range chars {
		chars[i] = binary.LittleEndian.Uint16(data[20+2*i:])
	}
	want := append(utf16.Encode([]rune(`C:\Копии\отчёт.pdf`)), 0)
	want = append(want, utf16.Encode([]rune(`C:\b.txt`))...)
	want = append(want, 0, 0)
	if string(utf16.Decode(chars)) != string(utf16.Decode(want)) {
		t.Fatalf("список имён: %q", string(utf16.Decode(chars)))
	}
}
