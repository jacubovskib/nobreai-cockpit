//go:build windows

package main

import "os"

func ownedByMe(fi os.FileInfo) bool {
	return false
}
