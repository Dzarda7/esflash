//go:build !linux && !darwin

package backend

import (
	"context"
	"fmt"
	"runtime"

	"github.com/Dzarda7/esflash/internal/flasher"
)

type unsupportedBackend struct{}

func DefaultPort() string {
	return ""
}

func New() flasher.Backend {
	return unsupportedBackend{}
}

func unsupported() error {
	return fmt.Errorf("esflash is not supported on %s yet", runtime.GOOS)
}

func (unsupportedBackend) ChipInfo(context.Context, flasher.Options) (flasher.ChipInfo, error) {
	return flasher.ChipInfo{}, unsupported()
}

func (unsupportedBackend) WriteFlash(context.Context, flasher.Options, []flasher.Image) error {
	return unsupported()
}

func (unsupportedBackend) ReadFlash(context.Context, flasher.Options, uint32, uint32, string) error {
	return unsupported()
}

func (unsupportedBackend) EraseFlash(context.Context, flasher.Options) error {
	return unsupported()
}

func (unsupportedBackend) EraseRegion(context.Context, flasher.Options, uint32, uint32) error {
	return unsupported()
}

func (unsupportedBackend) LoadRAM(context.Context, flasher.Options, string) error {
	return unsupported()
}

func (unsupportedBackend) Reset(context.Context, flasher.Options) error {
	return unsupported()
}

func (unsupportedBackend) ReadRegister(context.Context, flasher.Options, uint32) (uint32, error) {
	return 0, unsupported()
}

func (unsupportedBackend) WriteRegister(context.Context, flasher.Options, uint32, uint32) error {
	return unsupported()
}
