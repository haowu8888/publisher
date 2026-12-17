package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var procSHFileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// shFileOp is SHFILEOPSTRUCTW, laid out as on 64-bit Windows.
type shFileOp struct {
	hwnd          uintptr
	wFunc         uint32
	from          *uint16
	to            *uint16
	flags         uint16
	aborted       int32
	nameMappings  uintptr
	progressTitle *uint16
}

// trash moves the file or folder at p to the Recycle Bin, without asking
// or showing progress.
func trash(p string) error {
	from, err := syscall.UTF16FromString(p)
	if err != nil {
		return err
	}
	from = append(from, 0) // a list of paths ends with an empty one
	const foDelete, fofSilent, fofNoConfirmation, fofAllowUndo, fofNoErrorUI = 3, 0x4, 0x10, 0x40, 0x400
	op := shFileOp{wFunc: foDelete, from: &from[0], flags: fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI}
	if r, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op))); r != 0 {
		return fmt.Errorf("移到回收站失败（错误码 0x%x）", r)
	}
	if op.aborted != 0 {
		return fmt.Errorf("移到回收站被取消")
	}
	return nil
}
