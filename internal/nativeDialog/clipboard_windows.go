//go:build windows

package nativedialog

import (
	"encoding/binary"
	"fmt"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	cfHDrop        = 15
	gmemMoveable   = 0x0002
	dropFilesSize  = 20 // sizeof(DROPFILES)
	dropEffectCopy = 1
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	globalAlloc              = kernel32.NewProc("GlobalAlloc")
	globalLock               = kernel32.NewProc("GlobalLock")
	globalUnlock             = kernel32.NewProc("GlobalUnlock")
	globalFree               = kernel32.NewProc("GlobalFree")
	rtlMoveMemory            = kernel32.NewProc("RtlMoveMemory")
	openClipboard            = user32.NewProc("OpenClipboard")
	closeClipboard           = user32.NewProc("CloseClipboard")
	emptyClipboard           = user32.NewProc("EmptyClipboard")
	setClipboardData         = user32.NewProc("SetClipboardData")
	registerClipboardFormatW = user32.NewProc("RegisterClipboardFormatW")
)

// dropFilesData собирает структуру DROPFILES со списком путей в UTF-16:
// так файлы лежат в буфере после «Копировать» в Проводнике.
func dropFilesData(paths []string) []byte {
	var names []uint16
	for _, path := range paths {
		names = append(names, utf16.Encode([]rune(path))...)
		names = append(names, 0)
	}
	names = append(names, 0)
	data := make([]byte, dropFilesSize+2*len(names))
	binary.LittleEndian.PutUint32(data[0:], dropFilesSize) // pFiles: смещение списка
	binary.LittleEndian.PutUint32(data[16:], 1)            // fWide: имена в UTF-16
	for i, char := range names {
		binary.LittleEndian.PutUint16(data[dropFilesSize+2*i:], char)
	}
	return data
}

// SetClipboardFiles кладёт файлы в буфер обмена Windows. Их можно вставить
// в Проводник, письмо или мессенджер, как после «Копировать» в Проводнике.
func SetClipboardFiles(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("нет файлов для буфера обмена")
	}
	// Буфер обмена принадлежит потоку, который его открыл.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	opened := false
	for attempt := 0; attempt < 10; attempt++ {
		if result, _, _ := openClipboard.Call(0); result != 0 {
			opened = true
			break
		}
		time.Sleep(50 * time.Millisecond) // буфер занят другой программой
	}
	if !opened {
		return fmt.Errorf("буфер обмена занят другой программой, повторите")
	}
	defer closeClipboard.Call()
	if result, _, err := emptyClipboard.Call(); result == 0 {
		return fmt.Errorf("не удалось очистить буфер обмена: %v", err)
	}
	if err := putClipboard(cfHDrop, dropFilesData(paths)); err != nil {
		return err
	}
	// «Копировать», а не «Вырезать»: Проводник при вставке копирует файл.
	name, _ := syscall.UTF16PtrFromString("Preferred DropEffect")
	if format, _, _ := registerClipboardFormatW.Call(uintptr(unsafe.Pointer(name))); format != 0 {
		effect := make([]byte, 4)
		binary.LittleEndian.PutUint32(effect, dropEffectCopy)
		_ = putClipboard(format, effect)
	}
	return nil
}

func putClipboard(format uintptr, data []byte) error {
	handle, _, err := globalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if handle == 0 {
		return fmt.Errorf("не хватило памяти для буфера обмена: %v", err)
	}
	pointer, _, err := globalLock.Call(handle)
	if pointer == 0 {
		globalFree.Call(handle)
		return fmt.Errorf("не удалось подготовить буфер обмена: %v", err)
	}
	rtlMoveMemory.Call(pointer, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	runtime.KeepAlive(data)
	globalUnlock.Call(handle)
	if result, _, err := setClipboardData.Call(format, handle); result == 0 {
		globalFree.Call(handle)
		return fmt.Errorf("Windows не принял данные в буфер обмена: %v", err)
	}
	return nil // памятью теперь владеет буфер обмена
}

// OpenInNotepad открывает файл в Блокноте. Так открываются сценарии
// (.bat, .ps1, .vbs): двойной щелчок их бы запустил.
func OpenInNotepad(path string) error {
	command := exec.Command("notepad.exe", path)
	if err := command.Start(); err != nil {
		return fmt.Errorf("не удалось запустить Блокнот: %w", err)
	}
	go func() { _ = command.Wait() }()
	return nil
}
