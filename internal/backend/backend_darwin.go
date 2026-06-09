//go:build darwin

package backend

import (
	"github.com/Dzarda7/esflash/internal/flasher"
	"github.com/Dzarda7/esflash/internal/flasher/native"
)

func DefaultPort() string {
	return ""
}

func New() flasher.Backend {
	return native.New()
}
