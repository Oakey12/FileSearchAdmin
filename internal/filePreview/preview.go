// Package filepreview готовит содержимое скачанного с компьютера файла для
// предпросмотра. Пакет ничего не рисует: он возвращает данные, а показывает их
// интерфейс. Облегчённая версия предпросмотра FileSearch.
package filepreview

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

const (
	// MaxTextSize — сколько байт текста показывать.
	MaxTextSize = 1 << 20
	// MaxDownloadSize — файлы крупнее не скачиваются ради предпросмотра.
	MaxDownloadSize = 50 << 20

	maxExcelRows = 500
	maxExcelCols = 50
)

// Способ показа файла.
const (
	KindText  = "text"
	KindImage = "image"
	KindSheet = "sheet"
	KindPDF   = "pdf"
	KindInfo  = "info"
)

// Result — всё, что нужно окну предпросмотра.
type Result struct {
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Ext       string  `json:"ext"`
	Size      int64   `json:"size"`
	Text      string  `json:"text,omitempty"`
	Encoding  string  `json:"encoding,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Document  bool    `json:"document,omitempty"` // текст из Word: показывать с переносами
	Sheets    []Sheet `json:"sheets,omitempty"`
	Note      string  `json:"note,omitempty"`
	URL       string  `json:"url,omitempty"` // адрес картинки или PDF, заполняет приложение
}

// Sheet — лист Excel, обрезанный до maxExcelRows × maxExcelCols.
type Sheet struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated,omitempty"`
}

var imageExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".webp": true, ".ico": true,
}

var textExtensions = map[string]bool{
	".txt": true, ".log": true, ".md": true, ".json": true, ".xml": true, ".csv": true, ".tsv": true,
	".go": true, ".js": true, ".ts": true, ".html": true, ".htm": true, ".css": true, ".sql": true,
	".yaml": true, ".yml": true, ".ini": true, ".conf": true, ".cfg": true, ".toml": true,
	".bat": true, ".cmd": true, ".ps1": true, ".psm1": true, ".py": true, ".cs": true, ".java": true,
	".c": true, ".h": true, ".cpp": true, ".php": true, ".sh": true, ".env": true, ".properties": true,
	".reg": true, ".vbs": true,
}

var sheetExtensions = map[string]bool{".xlsx": true, ".xlsm": true, ".xltx": true, ".xltm": true}

// KindOf — как будет показан файл с таким именем. KindInfo — встроенного
// просмотра нет, и скачивать файл ради предпросмотра не нужно.
func KindOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case imageExtensions[ext]:
		return KindImage
	case ext == ".pdf":
		return KindPDF
	case textExtensions[ext], ext == ".docx":
		return KindText
	case sheetExtensions[ext]:
		return KindSheet
	}
	return KindInfo
}

// HeadOnly — для предпросмотра достаточно начала файла (обычный текст).
func HeadOnly(name string) bool {
	return textExtensions[strings.ToLower(filepath.Ext(name))]
}

// Servable — файл показывается по адресу (картинка или PDF), а не содержимым.
func Servable(path string) bool {
	kind := KindOf(path)
	return kind == KindImage || kind == KindPDF
}

// Info — заготовка ответа без содержимого: имя, тип, размер и пояснение.
func Info(name string, size int64, note string) Result {
	return Result{
		Kind: KindInfo,
		Name: name,
		Ext:  strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), "."),
		Size: size,
		Note: note,
	}
}

// Load читает локальную копию файла. name и size — исходного файла на
// компьютере: локальная копия текста может быть только его началом.
func Load(path, name string, size int64) (Result, error) {
	result := Info(name, size, "")
	ext := "." + result.Ext
	var err error
	switch KindOf(name) {
	case KindImage:
		result.Kind = KindImage
	case KindPDF:
		result.Kind = KindPDF
	case KindSheet:
		err = loadSheets(path, &result)
	case KindText:
		if ext == ".docx" {
			err = loadDOCX(path, &result)
		} else {
			err = loadText(path, &result)
		}
	default:
		switch ext {
		case ".doc", ".xls", ".ppt":
			result.Note = "Старый формат Office не показывается во встроенном просмотре. Откройте копию в Word или Excel."
		default:
			result.Note = "Этот формат не показывается во встроенном просмотре. Откройте копию или скопируйте файл."
		}
	}
	return result, err
}

func loadText(path string, result *Result) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxTextSize))
	if err != nil {
		return err
	}
	text, encoding, ok := DecodeText(data)
	if !ok {
		result.Note = "Файл похож на двоичный, текст не показывается."
		return nil
	}
	result.Kind = KindText
	result.Text = text
	result.Encoding = encoding
	result.Truncated = result.Size > MaxTextSize
	return nil
}

// DecodeText определяет кодировку: UTF-8 (с BOM и без), UTF-16 с BOM, иначе
// Windows-1251. ok = false, если данные похожи на двоичный файл.
func DecodeText(data []byte) (text, encoding string, ok bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return string(trimPartialRune(data[3:])), "UTF-8", true
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data[:len(data)&^1])
		if err != nil {
			return "", "", false
		}
		return string(decoded), "UTF-16", true
	}
	head := data[:min(len(data), 8192)]
	if bytes.IndexByte(head, 0) >= 0 {
		return "", "", false
	}
	if trimmed := trimPartialRune(data); utf8.Valid(trimmed) {
		return string(trimmed), "UTF-8", true
	}
	decoded, err := charmap.Windows1251.NewDecoder().Bytes(data)
	if err != nil {
		return "", "", false
	}
	return string(decoded), "Windows-1251", true
}

// trimPartialRune отрезает недописанный символ UTF-8 в конце обрезанного чтения.
func trimPartialRune(data []byte) []byte {
	for cut := 0; cut < utf8.UTFMax && cut < len(data); cut++ {
		r, size := utf8.DecodeLastRune(data[:len(data)-cut])
		if r != utf8.RuneError || size > 1 {
			return data[:len(data)-cut]
		}
	}
	return data
}

func loadDOCX(path string, result *Result) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("документ Word повреждён или зашифрован: %w", err)
	}
	defer archive.Close()
	for _, part := range archive.File {
		if part.Name != "word/document.xml" {
			continue
		}
		reader, err := part.Open()
		if err != nil {
			return err
		}
		defer reader.Close()
		text, truncated, err := decodeDOCX(reader, MaxTextSize)
		if err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			result.Note = "В документе нет текста для предпросмотра."
			return nil
		}
		result.Kind = KindText
		result.Document = true
		result.Text = text
		result.Truncated = truncated
		return nil
	}
	return errors.New("в DOCX не найден word/document.xml")
}

func decodeDOCX(reader io.Reader, limit int) (string, bool, error) {
	decoder := xml.NewDecoder(reader)
	var out strings.Builder
	full := false
	write := func(s string) {
		if full {
			return
		}
		if out.Len()+len(s) > limit {
			full = true
			return
		}
		out.WriteString(s)
	}
	for !full {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", false, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "t":
				var text string
				if err := decoder.DecodeElement(&text, &element); err != nil {
					return "", false, err
				}
				write(text)
			case "tab":
				write("\t")
			case "br", "cr":
				write("\n")
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "p", "tr":
				write("\n")
			case "tc":
				write("\t")
			}
		}
	}
	return strings.TrimSpace(out.String()), full, nil
}

func loadSheets(path string, result *Result) error {
	book, err := excelize.OpenFile(path)
	if err != nil {
		return fmt.Errorf("книга Excel повреждена или зашифрована: %w", err)
	}
	defer book.Close()
	for _, name := range book.GetSheetList() {
		rows, truncated, err := readExcelSheet(book, name)
		if err != nil {
			return fmt.Errorf("лист %q: %w", name, err)
		}
		result.Sheets = append(result.Sheets, Sheet{Name: name, Rows: rows, Truncated: truncated})
	}
	if len(result.Sheets) == 0 {
		return errors.New("в книге не найдено листов")
	}
	result.Kind = KindSheet
	return nil
}

func readExcelSheet(book *excelize.File, sheet string) ([][]string, bool, error) {
	iterator, err := book.Rows(sheet)
	if err != nil {
		return nil, false, err
	}
	defer iterator.Close()
	rows := make([][]string, 0, 64)
	truncated := false
	for iterator.Next() {
		if len(rows) >= maxExcelRows {
			truncated = true
			break
		}
		columns, err := iterator.Columns()
		if err != nil {
			return nil, false, err
		}
		if len(columns) > maxExcelCols {
			columns = columns[:maxExcelCols]
			truncated = true
		}
		rows = append(rows, columns)
	}
	if err := iterator.Error(); err != nil {
		return nil, false, err
	}
	return rows, truncated, nil
}
