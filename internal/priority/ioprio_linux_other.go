//go:build linux && !amd64 && !arm64

package priority

func setIOPriorityIdle() error {
	return nil
}
