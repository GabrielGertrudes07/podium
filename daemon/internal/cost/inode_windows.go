//go:build windows

package cost

import "io/fs"

func inodeOf(fs.FileInfo) uint64 { return 0 }
