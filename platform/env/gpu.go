// platform/env/gpu.go

package env

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// gpuNodes are the devices a hardware GL driver opens: DRM render nodes, or NVIDIA's own when nvidia-drm is not loaded.
var gpuNodes = []string{"/dev/dri/renderD*", "/dev/nvidiactl"}

var hasGPU = sync.OnceValue(func() bool { return runtime.GOOS != "linux" || canOpenAny(gpuNodes) })

// HasGPU reports whether this user can open a GPU device, looked up once. Off Linux it is always true.
func HasGPU() bool { return hasGPU() }

// The files are really opened, because a user outside the render group sees the GPU device but cannot use it.
func canOpenAny(patterns []string) bool {
	for _, pattern := range patterns {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
				_ = f.Close()
				return true
			}
		}
	}
	return false
}
