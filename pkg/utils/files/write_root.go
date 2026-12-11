// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/afero"
)

// WithWriteRoot confines generated writes to root, rejecting symlinks in output paths.
// Reads remain unrestricted so a landscape can consume a symlink-mounted base repository.
// On disk, os.Root additionally prevents a concurrent symlink replacement from escaping root.
func WithWriteRoot(fs afero.Afero, root string) afero.Afero {
	return afero.Afero{Fs: &writeRootFS{Fs: fs.Fs, root: filepath.Clean(root)}}
}

type writeRootFS struct {
	afero.Fs

	root string
}

// ValidateWritePath checks both repository containment and existing output-path symlinks.
// The explicitly supplied repository root itself is trusted; links beneath it are not.
func ValidateWritePath(fs afero.Afero, root, name string) error {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absoluteName, err := filepath.Abs(name)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(absoluteRoot, absoluteName)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("output path %q must remain within repository root %q", name, root)
	}
	if relative == "." {
		return nil
	}
	current := filepath.Clean(root)
	for _, segment := range strings.Split(relative, string(filepath.Separator)) {
		current = filepath.Join(current, segment)
		info, _, err := lstat(fs.Fs, current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("check output path %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("output path %q contains symlink %q; generated writes must not follow symlinks", name, current)
		}
	}
	return nil
}

func (s *writeRootFS) LstatIfPossible(name string) (os.FileInfo, bool, error) {
	return lstat(s.Fs, name)
}

func lstat(fs afero.Fs, name string) (os.FileInfo, bool, error) {
	switch fs := fs.(type) {
	case afero.Lstater:
		return fs.LstatIfPossible(name)
	case afero.Afero:
		return lstat(fs.Fs, name)
	case *afero.Afero:
		return lstat(fs.Fs, name)
	default:
		info, err := fs.Stat(name)
		return info, false, err
	}
}

func isOSFilesystem(fs afero.Fs) bool {
	switch fs := fs.(type) {
	case *afero.OsFs:
		return true
	case *writeRootFS:
		return isOSFilesystem(fs.Fs)
	case afero.Afero:
		return isOSFilesystem(fs.Fs)
	case *afero.Afero:
		return isOSFilesystem(fs.Fs)
	default:
		return false
	}
}

func (s *writeRootFS) write(name string, fallback func() error, rooted func(*os.Root, string) error) error {
	if err := ValidateWritePath(afero.Afero{Fs: s.Fs}, s.root, name); err != nil {
		return err
	}
	if !isOSFilesystem(s.Fs) {
		return fallback()
	}
	// Creating the user-specified root is the only operation outside the rooted filesystem.
	if err := s.Fs.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	absoluteName, err := filepath.Abs(name)
	if err != nil {
		return err
	}
	absoluteRoot, err := filepath.Abs(s.root)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(absoluteRoot, absoluteName)
	if err != nil {
		return err
	}
	return rooted(root, relative)
}

func (s *writeRootFS) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) == 0 {
		return s.Fs.OpenFile(name, flag, perm)
	}
	var file afero.File
	err := s.write(name, func() (err error) {
		file, err = s.Fs.OpenFile(name, flag, perm)
		return err
	}, func(root *os.Root, relative string) (err error) {
		file, err = root.OpenFile(relative, flag, perm)
		return err
	})
	return file, err
}

func (s *writeRootFS) Create(name string) (afero.File, error) {
	return s.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
}

func (s *writeRootFS) Mkdir(name string, perm os.FileMode) error {
	return s.write(name, func() error { return s.Fs.Mkdir(name, perm) }, func(root *os.Root, relative string) error { return root.Mkdir(relative, perm) })
}

func (s *writeRootFS) MkdirAll(name string, perm os.FileMode) error {
	return s.write(name, func() error { return s.Fs.MkdirAll(name, perm) }, func(root *os.Root, relative string) error { return root.MkdirAll(relative, perm) })
}

func (s *writeRootFS) Remove(name string) error {
	return s.write(name, func() error { return s.Fs.Remove(name) }, func(root *os.Root, relative string) error { return root.Remove(relative) })
}

func (s *writeRootFS) RemoveAll(name string) error {
	return s.write(name, func() error { return s.Fs.RemoveAll(name) }, func(root *os.Root, relative string) error { return root.RemoveAll(relative) })
}

func (s *writeRootFS) Rename(oldname, newname string) error {
	if err := ValidateWritePath(afero.Afero{Fs: s.Fs}, s.root, newname); err != nil {
		return err
	}
	rootPath, err := filepath.Abs(s.root)
	if err != nil {
		return err
	}
	newPath, err := filepath.Abs(newname)
	if err != nil {
		return err
	}
	newRelative, err := filepath.Rel(rootPath, newPath)
	if err != nil {
		return err
	}
	return s.write(oldname, func() error { return s.Fs.Rename(oldname, newname) }, func(root *os.Root, relative string) error { return root.Rename(relative, newRelative) })
}

func (s *writeRootFS) Chmod(name string, mode os.FileMode) error {
	return s.write(name, func() error { return s.Fs.Chmod(name, mode) }, func(root *os.Root, relative string) error { return root.Chmod(relative, mode) })
}

func (s *writeRootFS) Chown(name string, uid, gid int) error {
	return s.write(name, func() error { return s.Fs.Chown(name, uid, gid) }, func(root *os.Root, relative string) error { return root.Chown(relative, uid, gid) })
}

func (s *writeRootFS) Chtimes(name string, atime, mtime time.Time) error {
	return s.write(name, func() error { return s.Fs.Chtimes(name, atime, mtime) }, func(root *os.Root, relative string) error { return root.Chtimes(relative, atime, mtime) })
}
