//go:build windows

package main

// Windows owns staging from FILE_CREATE through rename/disposition by retaining
// a read/write/delete handle that shares neither writes nor deletes. The kernel
// refuses name substitution and competing writes while that handle is held.
// The one share granted is read: the read-back reopens this same handle (ReOpenFile,
// readback_windows.go) past the system's cache, and a reopen needs the original to
// allow reading. Nobody else can write to it, delete it or rename it.
// Publication targets a single leaf under an already-confined parent handle.
// No reopened staging name, delete-destination fallback, or absolute mutation.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func createDestStage(parent *os.Root, name string) (*destStage, error) {
	p, err := parent.Open(".")
	if err != nil {
		return nil, err
	}
	defer p.Close()
	u, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, err
	}
	sd, err := privateDestSD()
	if err != nil {
		return nil, err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(p.Fd()), ObjectName: u, Attributes: windows.OBJ_CASE_INSENSITIVE, SecurityDescriptor: sd}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE|windows.SYNCHRONIZE,
		&oa, &iosb, nil, windows.FILE_ATTRIBUTE_NORMAL, windows.FILE_SHARE_READ, windows.FILE_CREATE,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_REPARSE_POINT, 0, 0)
	runtime.KeepAlive(p)
	runtime.KeepAlive(sd)
	if err != nil {
		return nil, fmt.Errorf("create owned staging: %w", err)
	}
	return &destStage{file: os.NewFile(uintptr(h), filepath.Join(parent.Name(), name)), leaf: name}, nil
}

// publishDestStage renames the staged file, by its handle, to final in its parent
// folder. With replace it replaces any existing entry; without, the rename fails
// if final exists (reported as fs.ErrExist). A rename blocked by a transient lock (for
// example antivirus scanning the replaced file) is retried for a bounded time, as
// pathname renames are; see retryTransientRename.
func publishDestStage(s *destStage, final string, replace bool) error {
	p, err := s.parent.Open(".")
	if err != nil {
		return err
	}
	defer p.Close()
	name, err := windows.UTF16FromString(final)
	if err != nil {
		return err
	}
	// Native FILE_RENAME_INFORMATION has pointer-size alignment on both 32/64 bit.
	type renameInfo struct {
		Replace uint32
		Root    windows.Handle
		Length  uint32
		Name    [1]uint16
	}
	var layout renameInfo
	offset := unsafe.Offsetof(layout.Name)
	buf := make([]byte, int(offset)+2*len(name))
	info := (*renameInfo)(unsafe.Pointer(&buf[0]))
	info.Root, info.Length = windows.Handle(p.Fd()), uint32(2*(len(name)-1))
	if replace {
		info.Replace = 1
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(&buf[offset])), len(name)), name)
	// The bytes go to the medium before the name does, whatever the caller did.
	if err := windows.FlushFileBuffers(windows.Handle(s.file.Fd())); err != nil {
		return fmt.Errorf("flush the staged file before publishing it: %w", err)
	}
	err = retryTransientRename(func() error {
		var iosb windows.IO_STATUS_BLOCK
		return handleRename(windows.Handle(s.file.Fd()), &iosb, &buf[0], uint32(len(buf)))
	})
	runtime.KeepAlive(s.file)
	runtime.KeepAlive(p)
	var status windows.NTStatus
	if !replace && errors.As(err, &status) && status == windows.STATUS_OBJECT_NAME_COLLISION {
		return fmt.Errorf("%w: %w", fs.ErrExist, err)
	}
	if err != nil {
		return err
	}
	// The name now refers to the held object: from here on nothing may delete it,
	// even when the flush below fails (the caller then records no copy).
	s.published = true
	if err := flushPublishedName(s, p, final); errors.Is(err, errFolderFlushUnsupported) {
		s.nameUnconfirmed = true
	} else if err != nil {
		return fmt.Errorf("%w: %w", errPublishedNotDurable, err)
	}
	return nil
}

// flushPublishedName makes a publish durable before the catalog can record it.
// The rename is done through the handle Obelisk holds on the staged file, which
// is what keeps any other process from swapping or writing to it, so it cannot
// be a by-name MoveFileEx. Instead, after the rename:
//
//   - the renamed file is flushed (FlushFileBuffers). On NTFS this commits the
//     log, which holds the rename. On FAT it writes every folder above the file,
//     and so the entry the rename made (the FAT driver's published source,
//     FatCommonFlushBuffers); exFAT is taken to do the same;
//   - the folder holding the new name is flushed through a handle reopened from
//     the authorized parent handle (never by path). The FAT driver answers success
//     and does nothing for a folder other than the root, so on FAT and exFAT only
//     the file's flush counts. A file system that does not offer the flush is
//     reported as errFolderFlushUnsupported.
//
// A failure is returned, so the copy is not recorded. A variable so tests can
// make the flush fail.
var flushPublishedName = func(s *destStage, parent *os.File, final string) error {
	err := windows.FlushFileBuffers(windows.Handle(s.file.Fd()))
	runtime.KeepAlive(s.file)
	if err != nil {
		return fmt.Errorf("flush %s after publishing it: %w", final, err)
	}
	if err := flushFolder(parent); err != nil {
		return fmt.Errorf("flush the folder holding %s: %w", final, err)
	}
	return nil
}

// flushFolder flushes the folder that parent refers to. It reopens that same
// folder relative to parent with an empty name (no path lookup) and the write
// access a flush needs, then flushes it.
func flushFolder(parent *os.File) error {
	u, err := windows.NewNTUnicodeString("")
	if err != nil {
		return err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(parent.Fd()), ObjectName: u}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, windows.FILE_WRITE_DATA|windows.SYNCHRONIZE, &oa, &iosb, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_REPARSE_POINT, 0, 0)
	runtime.KeepAlive(parent)
	var status windows.NTStatus
	if errors.As(err, &status) { // as a Windows error, so that "access denied" is known as one
		err = status.Errno()
	}
	if err != nil {
		return fmt.Errorf("reopen the folder to flush it: %w", err)
	}
	defer windows.CloseHandle(h)
	err = folderFlushCall(h)
	if folderFlushUnsupported(err) {
		return fmt.Errorf("%w (%w)", errFolderFlushUnsupported, err)
	}
	return err
}

// folderFlushCall is the flush itself. A variable so tests can give it a file
// system's answer.
var folderFlushCall = windows.FlushFileBuffers

// folderFlushUnsupported reports a folder flush that the file system, or a driver or
// server behind it, does not offer:
//
//   - ERROR_INVALID_FUNCTION and ERROR_NOT_SUPPORTED: it has no such operation;
//   - ERROR_INVALID_PARAMETER: it does not take a folder here (the call has no
//     other argument);
//   - ERROR_ACCESS_DENIED: it refuses a folder, as older Samba servers do. Only the
//     flush's answer is asked about, after the folder was opened with the write
//     access a flush needs, so this is not a missing permission.
//
// Everything else is a failure: a device, seek, CRC, write-protect, disk-full,
// removed-drive or network error, or one not known here.
func folderFlushUnsupported(err error) bool {
	for _, no := range []error{windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED, windows.ERROR_INVALID_PARAMETER, windows.ERROR_ACCESS_DENIED} {
		if errors.Is(err, no) {
			return true
		}
	}
	return false
}

// flushFoldersAbove: folders above need no flush of their own. NTFS keeps one log
// in order, so the flush that commits a rename commits the folders made before it;
// the FAT driver writes every folder above a file it flushes.
const flushFoldersAbove = false

// flushOpenFlag opens a file to flush it: FlushFileBuffers needs write access.
const flushOpenFlag = os.O_WRONLY

// fileFlushCarriesName reports a file system where a flush of the file, not of its
// folder, stores the file's name (see flushPublishedName).
func fileFlushCarriesName(fsName string) bool {
	return fsName == "exFAT" || fsName == "FAT32" || fsName == "FAT"
}

// handleRename issues the handle rename. A variable so tests can make it fail the
// way a briefly locked destination does.
var handleRename = func(h windows.Handle, iosb *windows.IO_STATUS_BLOCK, info *byte, n uint32) error {
	return windows.NtSetInformationFile(h, iosb, info, n, windows.FileRenameInformation)
}

func discardDestStage(s *destStage) error {
	var err error
	if !s.published {
		// FileDispositionInformation acts on our handle, even on an error path.
		// Clear read-only on OUR object if a sidecar requested read-only mode.
		err = s.file.Chmod(0o600)
		err = errors.Join(err, deleteByHandle(s.file))
	}
	return errors.Join(err, s.file.Close())
}

// setFileMtime sets f's modification time through its handle.
func setFileMtime(f *os.File, t time.Time) error {
	ft := windows.NsecToFiletime(t.UnixNano())
	err := windows.SetFileTime(windows.Handle(f.Fd()), nil, nil, &ft)
	runtime.KeepAlive(f)
	return err
}
