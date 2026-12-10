package admission

import (
	"errors"
	"fmt"
	"syscall"

	"github.com/arvedeploy/arvedeploy/internal/models"
)

var (
	ErrInsufficientDisk   = errors.New("admission rejected: insufficient free disk space")
	ErrInsufficientMemory = errors.New("admission rejected: insufficient free memory for runtime preset")
)

type SystemMetrics struct {
	FreeDiskBytes uint64
	FreeMemBytes  uint64
	TotalMemBytes uint64
	CPUPercent    float64
}

type MetricsProvider interface {
	Snapshot(path string) (SystemMetrics, error)
}

type HostMetricsProvider struct{}

func (h HostMetricsProvider) Snapshot(path string) (SystemMetrics, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return SystemMetrics{}, fmt.Errorf("statfs %s: %w", path, err)
	}
	freeDisk := stat.Bavail * uint64(stat.Bsize)
	var si syscall.Sysinfo_t
	var freeMem, totalMem uint64
	if err := syscall.Sysinfo(&si); err == nil {
		freeMem = uint64(si.Freeram+si.Bufferram) * uint64(si.Unit)
		totalMem = uint64(si.Totalram) * uint64(si.Unit)
	}
	return SystemMetrics{
		FreeDiskBytes: freeDisk,
		FreeMemBytes:  freeMem,
		TotalMemBytes: totalMem,
	}, nil
}

// PresetMinMemoryBytes defines baseline RAM headroom required before starting a candidate slot.
func PresetMinMemoryBytes(preset models.RuntimePreset) uint64 {
	switch preset {
	case models.PresetNextJSNode:
		return 384 * 1024 * 1024 // 384 MiB headroom for Node SSR
	case models.PresetLaravel, models.PresetWordPress:
		return 384 * 1024 * 1024 // FrankenPHP + queue worker + scheduler
	case models.PresetGoContainer:
		return 256 * 1024 * 1024
	case models.PresetGoBinary, models.PresetGoReactEmbedded:
		return 128 * 1024 * 1024
	case models.PresetReactStatic:
		return 64 * 1024 * 1024
	default:
		return 256 * 1024 * 1024
	}
}

type Controller struct {
	Provider         MetricsProvider
	MinFreeDiskBytes uint64
	MinFreeMemBytes  uint64
}

func (c *Controller) CheckDeployment(dataDir string, preset models.RuntimePreset) error {
	m, err := c.Provider.Snapshot(dataDir)
	if err != nil {
		return err
	}
	if m.FreeDiskBytes < c.MinFreeDiskBytes {
		return fmt.Errorf("%w: have %d bytes, need %d bytes", ErrInsufficientDisk, m.FreeDiskBytes, c.MinFreeDiskBytes)
	}
	requiredMem := PresetMinMemoryBytes(preset)
	if c.MinFreeMemBytes > requiredMem {
		requiredMem = c.MinFreeMemBytes
	}
	if m.FreeMemBytes > 0 && m.FreeMemBytes < requiredMem {
		return fmt.Errorf("%w: have %d bytes, need %d bytes", ErrInsufficientMemory, m.FreeMemBytes, requiredMem)
	}
	return nil
}
