package hw

import "runtime"

func platform() string {
	switch runtime.GOOS {
	case "linux":
		return "linux"
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	case "android":
		return "android"
	default:
		return runtime.GOOS
	}
}
