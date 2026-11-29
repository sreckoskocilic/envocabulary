//go:build !(darwin || linux || freebsd)

package report

import "os"

func ttyWidth(*os.File) int { return 0 }
