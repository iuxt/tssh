/*
MIT License

Copyright (c) 2023-2026 The Trzsz SSH Authors.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

// Package configfile decodes, edits and safely replaces tssh YAML files.
package configfile

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errBusy = errors.New("配置文件已被其他程序修改或正在写入，请重新打开后重试")

// Lock a stable sibling, since replacing the configuration changes its inode.
// Never unlink the lock file: another instance may already have opened it.
func lockFile(path string) (*os.File, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "."+filepath.Base(path)+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return lock, nil
}

// Write replaces the configuration at path after checking it still matches original.
// A nil original means the file must not exist.
func Write(path string, original, content []byte) error {
	lock, err := lockFile(path)
	if err != nil {
		return err
	}
	defer releaseLock(lock)

	current, err := os.ReadFile(path)
	if err != nil && !(os.IsNotExist(err) && original == nil) {
		return err
	}
	if (err == nil && original == nil) || !bytes.Equal(current, original) {
		return fmt.Errorf("配置文件已被其他程序修改，请重新打开后重试")
	}
	mode := os.FileMode(0600)
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("配置路径不是普通文件")
		}
		mode = info.Mode().Perm() & 0600
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".tssh-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if _, err := file.Write(content); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	// Recheck immediately before replacing the file, including external creation.
	current, err = os.ReadFile(path)
	if err != nil && !(os.IsNotExist(err) && original == nil) {
		return err
	}
	if (err == nil && original == nil) || !bytes.Equal(current, original) {
		return fmt.Errorf("配置文件已被其他程序修改，请重新打开后重试")
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return nil
}
