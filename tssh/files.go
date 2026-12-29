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

package tssh

import (
	"io"
	"os"
	"sync"
)

func isFileExist(path string) bool {
	stat, _ := os.Stat(path)
	if stat == nil {
		return false
	}
	return !stat.IsDir()
}

func canReadFile(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

// newFileUnlinker returns a thread-safe, idempotent cleanup function
// that closes the provided resource and safely unlinks the Unix socket file.
func newFileUnlinker(path string, closer io.Closer) func() error {
	var once sync.Once
	var closeErr error

	// Snapshot the file information at creation time to prevent
	// accidental unlinking if the file is replaced later.
	createdInfo, err := os.Lstat(path)
	if err != nil {
		warning("stat created file [%s] failed: %v", path, err)
	}

	cleanup := func() error {
		once.Do(func() {
			// 1. Close the resource first.
			if closer != nil {
				closeErr = closer.Close()
			}

			// 2. If we couldn't get the initial stat, it's unsafe to unlink.
			if createdInfo == nil {
				return
			}

			// 3. Verify the file identity (Inode check) before unlinking.
			currentInfo, err := os.Lstat(path)
			if err != nil { // File might already be gone, which is fine.
				return
			}
			if !os.SameFile(createdInfo, currentInfo) {
				debug("file [%s] replaced since creation; skipping unlink", path)
				return
			}

			// 4. Perform the actual unlinking.
			if err := os.Remove(path); err != nil {
				warning("unlink file [%s] failed: %v", path, err)
				return
			}
			debug("unlink file [%s] successful", path)
		})
		return closeErr
	}

	// Return the cleanup function to be used with defer.
	return cleanup
}
