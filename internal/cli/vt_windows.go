package cli

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVT liga o processamento de sequências ANSI no console do Windows.
func enableVT(f *os.File) {
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}
