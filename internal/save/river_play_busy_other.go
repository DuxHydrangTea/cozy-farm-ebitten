//go:build !windows

package save

func isRiverSharingViolation(error) bool { return false }
