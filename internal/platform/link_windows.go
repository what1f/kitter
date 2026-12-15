//go:build windows

package platform

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/what1f/kitter/internal/domain"
)

var (
	modKernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandleW = modKernel32.NewProc("GetFinalPathNameByHandleW")
)

const (
	fsctlSetReparsePoint       = 0x000900A4
	fsctlDeleteReparsePoint    = 0x000900AC
	ioReparseTagMountPoint     = 0xA0000003
	ioReparseTagSymlink        = 0xA000000C
	reparseDataHeaderSize      = 8
	mountPointBufferHeaderSize = 8
	fileNameNormalized         = 0x0
	volumeNameDOS              = 0x0
)

// CreateDirLink creates an NTFS directory junction at link pointing to target
// (no administrator elevation required). If junction creation fails on a volume
// that does not support mount points, it falls back to os.Symlink.
func CreateDirLink(target, link string) error {
	if target == "" || link == "" {
		return fmt.Errorf("target and link are required: %w", domain.ErrInvalidArgument)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("resolve link target: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return fmt.Errorf("create link parent dir: %w", err)
	}

	if err := createJunction(absTarget, link); err != nil {
		// Fallback to symlink (works when Developer Mode or elevation is active).
		if symErr := os.Symlink(absTarget, link); symErr == nil {
			return nil
		}
		return err
	}
	return nil
}

func createJunction(absTarget, link string) error {
	if err := os.Mkdir(link, 0o755); err != nil {
		return err
	}
	cleanupDir := true
	defer func() {
		if cleanupDir {
			_ = os.Remove(link)
		}
	}()

	linkPtr, err := syscall.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	handle, err := syscall.CreateFile(
		linkPtr,
		syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)

	buf := buildMountPointReparseBuffer(absTarget)
	var bytesReturned uint32
	if err := syscall.DeviceIoControl(
		handle,
		fsctlSetReparsePoint,
		&buf[0],
		uint32(len(buf)),
		nil,
		0,
		&bytesReturned,
		nil,
	); err != nil {
		return err
	}
	cleanupDir = false
	return nil
}

func buildMountPointReparseBuffer(absTarget string) []byte {
	printName := strings.TrimPrefix(absTarget, `\\?\`)
	substituteName := `\??\` + printName

	subU16 := utf16.Encode([]rune(substituteName))
	printU16 := utf16.Encode([]rune(printName))

	subBytes := len(subU16) * 2
	printBytes := len(printU16) * 2
	// PathBuffer layout: subU16 + NUL(2) + printU16 + NUL(2)
	pathBufLen := subBytes + 2 + printBytes + 2
	reparseDataLen := mountPointBufferHeaderSize + pathBufLen
	buf := make([]byte, reparseDataHeaderSize+reparseDataLen)

	binary.LittleEndian.PutUint32(buf[0:4], ioReparseTagMountPoint)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(reparseDataLen))
	binary.LittleEndian.PutUint16(buf[6:8], 0) // Reserved

	binary.LittleEndian.PutUint16(buf[8:10], 0)                 // SubstituteNameOffset
	binary.LittleEndian.PutUint16(buf[10:12], uint16(subBytes)) // SubstituteNameLength
	binary.LittleEndian.PutUint16(buf[12:14], uint16(subBytes+2))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(printBytes))

	offset := 16
	for _, r := range subU16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], r)
		offset += 2
	}
	offset += 2 // NUL terminator
	for _, r := range printU16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], r)
		offset += 2
	}
	return buf
}

// IsDirLink reports whether link exists and is a Windows directory junction or symbolic link.
func IsDirLink(link string) (bool, error) {
	tag, ok, err := inspectReparseTag(link)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	return tag == ioReparseTagMountPoint || tag == ioReparseTagSymlink, nil
}

func inspectReparseTag(link string) (uint32, bool, error) {
	clean := strings.TrimRight(filepath.Clean(link), `\/`)
	if clean == "" {
		return 0, false, nil
	}
	ptr, err := syscall.UTF16PtrFromString(clean)
	if err != nil {
		return 0, false, err
	}
	var data syscall.Win32finddata
	handle, err := syscall.FindFirstFile(ptr, &data)
	if err != nil {
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
			return 0, false, nil
		}
		return 0, false, err
	}
	_ = syscall.FindClose(handle)
	if data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return 0, false, nil
	}
	return data.Reserved0, true, nil
}

// ReadDirLink returns the resolved target path of a Windows junction or symbolic link.
func ReadDirLink(link string) (string, error) {
	isLink, err := IsDirLink(link)
	if err != nil {
		return "", err
	}
	if !isLink {
		return "", fmt.Errorf("%s: %w", link, ErrNotDirLink)
	}
	raw, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	raw = strings.TrimPrefix(raw, `\??\`)
	raw = strings.TrimPrefix(raw, `\\?\`)
	return resolveLinkTarget(link, raw), nil
}

// RemoveDirLink removes a Windows junction or directory symbolic link without
// modifying or deleting the target directory contents.
func RemoveDirLink(link string) error {
	tag, ok, err := inspectReparseTag(link)
	if err != nil {
		return err
	}
	if !ok || (tag != ioReparseTagMountPoint && tag != ioReparseTagSymlink) {
		return fmt.Errorf("%s: %w", link, ErrNotDirLink)
	}
	if tag == ioReparseTagMountPoint {
		if err := deleteJunctionReparsePoint(link); err != nil {
			return err
		}
	}
	ptr, err := syscall.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	return syscall.RemoveDirectory(ptr)
}

func deleteJunctionReparsePoint(link string) error {
	ptr, err := syscall.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	handle, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)

	var header [reparseDataHeaderSize]byte
	binary.LittleEndian.PutUint32(header[0:4], ioReparseTagMountPoint)
	var bytesReturned uint32
	return syscall.DeviceIoControl(
		handle,
		fsctlDeleteReparsePoint,
		&header[0],
		uint32(len(header)),
		nil,
		0,
		&bytesReturned,
		nil,
	)
}

// ResolvePath resolves symbolic links and Windows NTFS directory junctions
// across all path segments, returning a canonical absolute path.
func ResolvePath(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("empty path: %w", domain.ErrInvalidArgument)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	ptr, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return "", err
	}
	handle, err := syscall.CreateFile(
		ptr,
		0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(handle)

	buf := make([]uint16, 260)
	for {
		r1, _, callErr := procGetFinalPathNameByHandleW.Call(
			uintptr(handle),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(fileNameNormalized|volumeNameDOS),
		)
		if r1 == 0 {
			if callErr != nil && callErr != syscall.Errno(0) {
				return "", callErr
			}
			return "", errors.New("GetFinalPathNameByHandleW failed")
		}
		if int(r1) < len(buf) {
			break
		}
		buf = make([]uint16, r1+1)
	}
	raw := syscall.UTF16ToString(buf)
	if strings.HasPrefix(raw, `\\?\UNC\`) {
		raw = `\\` + strings.TrimPrefix(raw, `\\?\UNC\`)
	} else {
		raw = strings.TrimPrefix(raw, `\\?\`)
	}
	return filepath.Clean(raw), nil
}
