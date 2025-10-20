package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type RECT struct {
	Left, Top, Right, Bottom int32
}

type BITMAPINFO struct {
	BmiHeader BITMAPINFOHEADER
	BmiColors [1]RGBQUAD
}

type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type RGBQUAD struct {
	RgbBlue     byte
	RgbGreen    byte
	RgbRed      byte
	RgbReserved byte
}

// winAPI оборачивает необходимые DLL/proc
type winAPI struct {
	user32 *windows.LazyDLL
	gdi32  *windows.LazyDLL
	shcore *windows.LazyDLL

	EnumWindows          *windows.LazyProc
	GetWindowTextLengthW *windows.LazyProc
	GetWindowTextW       *windows.LazyProc
	GetClientRect        *windows.LazyProc
	IsWindowVisible      *windows.LazyProc
	PrintWindow          *windows.LazyProc
	GetDC                *windows.LazyProc
	ReleaseDC            *windows.LazyProc

	CreateCompatibleDC     *windows.LazyProc
	CreateCompatibleBitmap *windows.LazyProc
	SelectObject           *windows.LazyProc
	DeleteDC               *windows.LazyProc
	DeleteObject           *windows.LazyProc
	GetDIBits              *windows.LazyProc

	SetProcessDpiAwareness *windows.LazyProc
	GetDeviceCaps          *windows.LazyProc
}

func newWinAPI() *winAPI {
	u := windows.NewLazySystemDLL("user32.dll")
	g := windows.NewLazySystemDLL("gdi32.dll")
	s := windows.NewLazySystemDLL("shcore.dll")
	return &winAPI{
		user32: u,
		gdi32:  g,
		shcore: s,

		EnumWindows:          u.NewProc("EnumWindows"),
		GetWindowTextLengthW: u.NewProc("GetWindowTextLengthW"),
		GetWindowTextW:       u.NewProc("GetWindowTextW"),
		GetClientRect:        u.NewProc("GetClientRect"),
		IsWindowVisible:      u.NewProc("IsWindowVisible"),
		PrintWindow:          u.NewProc("PrintWindow"),
		GetDC:                u.NewProc("GetDC"),
		ReleaseDC:            u.NewProc("ReleaseDC"),

		CreateCompatibleDC:     g.NewProc("CreateCompatibleDC"),
		CreateCompatibleBitmap: g.NewProc("CreateCompatibleBitmap"),
		SelectObject:           g.NewProc("SelectObject"),
		DeleteDC:               g.NewProc("DeleteDC"),
		DeleteObject:           g.NewProc("DeleteObject"),
		GetDIBits:              g.NewProc("GetDIBits"),

		SetProcessDpiAwareness: s.NewProc("SetProcessDpiAwareness"),
		GetDeviceCaps:          g.NewProc("GetDeviceCaps"), // используется как fallback
	}
}

// Небольшие обёртки для удобства и читаемости
func (api *winAPI) enumWindows(cb uintptr) error {
	_, _, err := api.EnumWindows.Call(cb, 0)
	if err != nil && err != syscall.Errno(0) {
		return err
	}
	return nil
}

func (api *winAPI) getWindowText(hwnd uintptr) string {
	lengthRet, _, _ := api.GetWindowTextLengthW.Call(hwnd)
	length := int(lengthRet)
	if length <= 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	api.GetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(length+1))
	return syscall.UTF16ToString(buf)
}

// captureBottom300OfWOWWindow использует обёрнутый api вместо глобальных proc-ов
func captureBottom300OfWOWWindow(screenshotsDir string) error {
	api := newWinAPI()

	var found uintptr

	// EnumWindows callback — uintptr для совместимости
	enumProc := syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
		title := api.getWindowText(hwnd)
		if title == "" {
			return 1 // continue
		}
		if !strings.Contains(strings.ToLower(title), strings.ToLower("World of Warcraft")) {
			return 1
		}
		found = hwnd
		return 0 // stop
	})

	if err := api.enumWindows(enumProc); err != nil {
		return fmt.Errorf("EnumWindows failed: %v", err)
	}

	if found == 0 {
		fmt.Println("Предупреждение: Окно World of Warcraft не найдено. Пропуск захвата.")
		return nil
	}

	visible, _, _ := api.IsWindowVisible.Call(found)
	if visible == 0 {
		fmt.Println("Предупреждение: Окно WoW не видимо (минимизировано?). Пропуск захвата.")
		return nil
	}

	// DPI fallback через GetDeviceCaps (если нужно)
	hdc, _, _ := api.GetDC.Call(found)
	dpiX, dpiY := uint32(96), uint32(96)
	if hdc != 0 {
		if ret, _, _ := api.GetDeviceCaps.Call(hdc, 88); ret != 0 {
			dpiX = uint32(ret)
		}
		if ret, _, _ := api.GetDeviceCaps.Call(hdc, 90); ret != 0 {
			dpiY = uint32(ret)
		}
		api.ReleaseDC.Call(found, hdc)
	}
	scale := float64(dpiX) / 96.0
	fmt.Printf("DPI окна WoW: X=%d, Y=%d (scale=%.2f)\n", dpiX, dpiY, scale)

	// Client rect
	var clientRect RECT
	api.GetClientRect.Call(found, uintptr(unsafe.Pointer(&clientRect)))
	clientWidth := int(clientRect.Right - clientRect.Left)
	clientHeight := int(clientRect.Bottom - clientRect.Top)
	if clientWidth <= 0 || clientHeight <= 0 {
		return fmt.Errorf("некорректные размеры окна: w=%d, h=%d", clientWidth, clientHeight)
	}

	bottomHeight := 300
	if clientHeight < bottomHeight {
		return fmt.Errorf("высота окна (%d) меньше %dpx для обрезки", clientHeight, bottomHeight)
	}

	fmt.Printf("Размеры клиентской области: ширина=%d, высота=%d\n", clientWidth, clientHeight)

	width, height := clientWidth, clientHeight

	// Захват в bitmap
	screenDC, _, _ := api.GetDC.Call(0)
	if screenDC == 0 {
		return fmt.Errorf("ошибка GetDC")
	}
	defer api.ReleaseDC.Call(0, screenDC)

	memDC, _, _ := api.CreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return fmt.Errorf("ошибка CreateCompatibleDC")
	}
	defer api.DeleteDC.Call(memDC)

	hBitmap, _, _ := api.CreateCompatibleBitmap.Call(screenDC, uintptr(width), uintptr(height))
	if hBitmap == 0 {
		return fmt.Errorf("ошибка CreateCompatibleBitmap")
	}
	defer api.DeleteObject.Call(hBitmap)

	oldBitmap, _, _ := api.SelectObject.Call(memDC, hBitmap)
	defer api.SelectObject.Call(memDC, oldBitmap)

	// Нарисовать клиентскую область окна
	printWindowFlags := uintptr(2) // PW_CLIENTONLY
	ret, _, _ := api.PrintWindow.Call(found, memDC, printWindowFlags)
	if ret == 0 {
		return fmt.Errorf("ошибка PrintWindow: окно не удалось нарисовать")
	}

	// Получаем пиксели (BGRA)
	bmi := BITMAPINFO{}
	bmi.BmiHeader.BiSize = uint32(unsafe.Sizeof(bmi.BmiHeader))
	bmi.BmiHeader.BiWidth = int32(width)
	bmi.BmiHeader.BiHeight = int32(-height) // top-down
	bmi.BmiHeader.BiPlanes = 1
	bmi.BmiHeader.BiBitCount = 32
	bmi.BmiHeader.BiCompression = 0

	pixelData := make([]byte, width*height*4)
	api.GetDIBits.Call(memDC, hBitmap, 0, uintptr(height), uintptr(unsafe.Pointer(&pixelData[0])), uintptr(unsafe.Pointer(&bmi)), 0)

	// Конвертация в image.RGBA
	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			srcIdx := y*width*4 + x*4
			rgba.SetRGBA(x, y, color.RGBA{
				R: pixelData[srcIdx+2],
				G: pixelData[srcIdx+1],
				B: pixelData[srcIdx+0],
				A: pixelData[srcIdx+3],
			})
		}
	}

	// Обрезка нижних 300px
	cropRect := image.Rect(0, height-bottomHeight, width, height)
	cropped := rgba.SubImage(cropRect).(*image.RGBA)

	// Сохранение
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	filename := fmt.Sprintf("wow_bottom_%s.png", timestamp)
	outPath := filepath.Join(screenshotsDir, filename)

	if err := os.MkdirAll(screenshotsDir, 0755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("ошибка создания файла %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, cropped); err != nil {
		return err
	}

	fmt.Printf("Захвачена нижняя область: w=%d, h=%d (из полной высоты %d)\n", width, bottomHeight, height)
	fmt.Printf("Сохранено: %s (время: %s)\n", outPath, timestamp)
	return nil
}

func main() {
	api := newWinAPI()
	// DPI-awareness (игнорируем ошибки)
	if api.SetProcessDpiAwareness != nil {
		_, _, _ = api.SetProcessDpiAwareness.Call(2) // PROCESS_PER_MONITOR_DPI_AWARE
	}

	screenshotsDir := "screenshots"
	if err := os.MkdirAll(screenshotsDir, 0755); err != nil {
		fmt.Printf("Ошибка создания папки %s: %v\n", screenshotsDir, err)
		return
	}

	fmt.Println("Запуск мониторинга WoW. Захват нижних 300px каждые 5 сек. Ctrl+C для остановки.")
	fmt.Printf("Скриншоты в: %s\n", screenshotsDir)

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if err := captureBottom300OfWOWWindow(screenshotsDir); err != nil {
			fmt.Printf("Ошибка: %v\n", err)
		}
	}
}
