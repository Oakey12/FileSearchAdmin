package filepreview

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
)

func TestKindOf(t *testing.T) {
	cases := map[string]string{
		"Фото.JPG": KindImage, "скан.pdf": KindPDF, "заметки.txt": KindText,
		"письмо.docx": KindText, "отчёт.xlsx": KindSheet, "setup.exe": KindInfo,
		"старый.doc": KindInfo, "архив.zip": KindInfo,
	}
	for name, want := range cases {
		if got := KindOf(name); got != want {
			t.Errorf("KindOf(%q) = %q, ждали %q", name, got, want)
		}
	}
	if !HeadOnly("a.log") || HeadOnly("a.docx") || HeadOnly("a.png") {
		t.Error("HeadOnly: только обычный текст читается началом")
	}
}

func TestDecodeText(t *testing.T) {
	win, _ := charmap.Windows1251.NewEncoder().String("Привет")
	cases := []struct {
		data     []byte
		text     string
		encoding string
	}{
		{[]byte("\xEF\xBB\xBFПривет"), "Привет", "UTF-8"},
		{[]byte("Привет"), "Привет", "UTF-8"},
		{[]byte(win), "Привет", "Windows-1251"},
		{[]byte{0xFF, 0xFE, 'O', 0, 'K', 0}, "OK", "UTF-16"},
	}
	for _, c := range cases {
		text, encoding, ok := DecodeText(c.data)
		if !ok || text != c.text || encoding != c.encoding {
			t.Errorf("DecodeText(%v) = %q %q %v", c.data, text, encoding, ok)
		}
	}
	if _, _, ok := DecodeText([]byte{'M', 'Z', 0, 0}); ok {
		t.Error("двоичные данные не должны считаться текстом")
	}
}

func TestLoadTextKeepsRemoteSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "head.log")
	os.WriteFile(path, []byte("начало журнала"), 0o600)
	result, err := Load(path, "service.log", MaxTextSize*3)
	if err != nil || result.Kind != KindText || !result.Truncated || result.Name != "service.log" {
		t.Fatalf("Load: %+v, %v", result, err)
	}
}

func TestLoadDOCXAndSheet(t *testing.T) {
	dir := t.TempDir()
	docx := filepath.Join(dir, "a.docx")
	f, _ := os.Create(docx)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>Первый</w:t></w:r></w:p><w:p><w:r><w:t>Второй</w:t></w:r></w:p></w:body></w:document>`))
	zw.Close()
	f.Close()
	result, err := Load(docx, "a.docx", 100)
	if err != nil || result.Kind != KindText || !result.Document || !strings.Contains(result.Text, "Первый\nВторой") {
		t.Fatalf("DOCX: %+v, %v", result, err)
	}

	book := excelize.NewFile()
	book.SetCellValue("Sheet1", "A1", "Имя")
	book.SetCellValue("Sheet1", "B2", 42)
	xlsx := filepath.Join(dir, "b.xlsx")
	if err := book.SaveAs(xlsx); err != nil {
		t.Fatal(err)
	}
	result, err = Load(xlsx, "b.xlsx", 100)
	if err != nil || result.Kind != KindSheet || result.Sheets[0].Rows[0][0] != "Имя" || result.Sheets[0].Rows[1][1] != "42" {
		t.Fatalf("XLSX: %+v, %v", result, err)
	}
}

func TestLoadUnknownGivesNote(t *testing.T) {
	result, err := Load("", "setup.exe", 10)
	if err != nil || result.Kind != KindInfo || result.Note == "" {
		t.Fatalf("неизвестный формат: %+v, %v", result, err)
	}
}
