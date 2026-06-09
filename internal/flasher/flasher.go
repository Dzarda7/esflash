package flasher

import (
	"context"
	"fmt"
	"strconv"
)

type ResetMode string

const (
	ResetModeDTRRTS ResetMode = "dtr-rts"
	ResetModeNone   ResetMode = "none"
)

type Options struct {
	Port            string
	Baud            uint32
	AfterBaud       uint32
	NoStub          bool
	NoCompress      bool
	ResetMode       ResetMode
	TimeoutMillis   uint32
	ConnectAttempts int32
	Progress        ProgressFunc
}

type ProgressFunc func(ProgressEvent)

type ProgressEvent struct {
	Operation string
	Message   string
	Current   uint64
	Total     uint64
	RateKbit  float64
	Done      bool
}

type Image struct {
	Address uint32
	Path    string
}

type ChipInfo struct {
	TargetName     string
	MAC            [6]byte
	FlashSize      uint32
	FlashSizeOK    bool
	SecurityInfo   SecurityInfo
	SecurityInfoOK bool
}

type SecurityInfo struct {
	SecureBootEnabled                 bool
	SecureBootAggressiveRevokeEnabled bool
	SecureDownloadModeEnabled         bool
	FlashEncryptionEnabled            bool
	JtagSoftwareDisabled              bool
	JtagHardwareDisabled              bool
	USBDisabled                       bool
}

type Backend interface {
	ChipInfo(ctx context.Context, opts Options) (ChipInfo, error)
	WriteFlash(ctx context.Context, opts Options, images []Image) error
	ReadFlash(ctx context.Context, opts Options, address, size uint32, outputPath string) error
	EraseFlash(ctx context.Context, opts Options) error
	EraseRegion(ctx context.Context, opts Options, address, size uint32) error
	LoadRAM(ctx context.Context, opts Options, path string) error
	Reset(ctx context.Context, opts Options) error
	ReadRegister(ctx context.Context, opts Options, address uint32) (uint32, error)
	WriteRegister(ctx context.Context, opts Options, address, value uint32) error
}

func DefaultOptions(defaultPort string) Options {
	return Options{
		Port:            defaultPort,
		Baud:            115200,
		AfterBaud:       460800,
		ResetMode:       ResetModeDTRRTS,
		TimeoutMillis:   100,
		ConnectAttempts: 10,
	}
}

func ParseUint32(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 0, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q: %w", s, err)
	}
	return uint32(v), nil
}

func ValidateResetMode(mode ResetMode) error {
	switch mode {
	case ResetModeDTRRTS, ResetModeNone:
		return nil
	default:
		return fmt.Errorf("unsupported reset mode %q (use %q or %q)", mode, ResetModeDTRRTS, ResetModeNone)
	}
}

func ValidateEraseRegion(address, size uint32) error {
	if address%4096 != 0 {
		return fmt.Errorf("erase address 0x%x is not 4096-byte aligned", address)
	}
	if size == 0 {
		return fmt.Errorf("erase size must be greater than zero")
	}
	if size%4096 != 0 {
		return fmt.Errorf("erase size 0x%x is not 4096-byte aligned", size)
	}
	return nil
}
