//go:build !unix && !windows

package player

func isDiskFull(error) bool { return false }
