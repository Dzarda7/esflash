//go:build linux || darwin

package native

/*
#cgo CFLAGS: -I${SRCDIR}/../../../third_party/esp-serial-flasher/include
#cgo CFLAGS: -I${SRCDIR}/../../../third_party/esp-serial-flasher/port
#cgo CFLAGS: -I${SRCDIR}/../../../third_party/esp-serial-flasher/private_include
#cgo CFLAGS: -I${SRCDIR}/../../../platform
#include <stdlib.h>
#include "esf_bridge.h"
*/
import "C"

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"
	"unsafe"

	"github.com/Dzarda7/esflash/internal/flasher"
)

const flashBlockSize = 16384
const deflateBlockSize = 16384
const readBlockSize = 4096

type Backend struct{}

type session struct {
	ptr *C.esf_session_t
}

func New() Backend {
	return Backend{}
}

func (Backend) ChipInfo(ctx context.Context, opts flasher.Options) (flasher.ChipInfo, error) {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return flasher.ChipInfo{}, err
	}
	defer s.close()

	var cInfo C.esf_chip_info_t
	if err := check(C.esf_chip_info(s.ptr, &cInfo)); err != nil {
		return flasher.ChipInfo{}, err
	}

	info := flasher.ChipInfo{
		TargetName:     targetName(int(cInfo.target)),
		FlashSize:      uint32(cInfo.flash_size),
		FlashSizeOK:    bool(cInfo.flash_size_ok),
		SecurityInfoOK: bool(cInfo.security_info_ok),
		SecurityInfo: flasher.SecurityInfo{
			SecureBootEnabled:                 bool(cInfo.secure_boot_enabled),
			SecureBootAggressiveRevokeEnabled: bool(cInfo.secure_boot_aggressive_revoke_enabled),
			SecureDownloadModeEnabled:         bool(cInfo.secure_download_mode_enabled),
			FlashEncryptionEnabled:            bool(cInfo.flash_encryption_enabled),
			JtagSoftwareDisabled:              bool(cInfo.jtag_software_disabled),
			JtagHardwareDisabled:              bool(cInfo.jtag_hardware_disabled),
			USBDisabled:                       bool(cInfo.usb_disabled),
		},
	}
	for i := range info.MAC {
		info.MAC[i] = byte(cInfo.mac[i])
	}
	return info, nil
}

func (Backend) WriteFlash(ctx context.Context, opts flasher.Options, images []flasher.Image) error {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()

	for _, image := range images {
		if err := s.writeImage(ctx, opts, image); err != nil {
			return err
		}
	}
	return nil
}

func (Backend) ReadFlash(ctx context.Context, opts flasher.Options, address, size uint32, outputPath string) error {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()

	out, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create %s: %w", outputPath, err)
	}
	defer out.Close()

	buf := make([]byte, readBlockSize)
	remaining := size
	current := address
	read := uint32(0)
	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Reading %d bytes from 0x%x into %s...", size, address, outputPath),
	})
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := minU32(uint32(len(buf)), remaining)
		if err := check(C.esf_flash_read(s.ptr, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.uint32_t(current), C.uint32_t(chunk))); err != nil {
			return err
		}
		if _, err := out.Write(buf[:chunk]); err != nil {
			return fmt.Errorf("write %s: %w", outputPath, err)
		}
		current += chunk
		remaining -= chunk
		read += chunk
		if read < size {
			report(opts, flasher.ProgressEvent{
				Operation: "Read flash",
				Current:   uint64(read),
				Total:     uint64(size),
			})
		}
	}
	report(opts, flasher.ProgressEvent{
		Operation: "Read flash",
		Current:   uint64(size),
		Total:     uint64(size),
		Done:      true,
	})
	return nil
}

func (Backend) EraseFlash(ctx context.Context, opts flasher.Options) error {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()
	report(opts, flasher.ProgressEvent{Message: "Erasing entire flash..."})
	if err := check(C.esf_flash_erase(s.ptr)); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Erase flash: done"})
	return nil
}

func (Backend) EraseRegion(ctx context.Context, opts flasher.Options, address, size uint32) error {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()
	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Erasing %d bytes at 0x%x...", size, address)})
	if err := check(C.esf_flash_erase_region(s.ptr, C.uint32_t(address), C.uint32_t(size))); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Erase region: done"})
	return nil
}

func (Backend) LoadRAM(ctx context.Context, opts flasher.Options, path string) error {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) == 0 {
		return fmt.Errorf("%s is empty", path)
	}
	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Loading %s into RAM...", path)})
	if err := check(C.esf_load_ram(s.ptr, (*C.uint8_t)(unsafe.Pointer(&data[0])), C.uint32_t(len(data)))); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Load RAM: done"})
	return nil
}

func (Backend) Reset(ctx context.Context, opts flasher.Options) error {
	s, err := newSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()
	report(opts, flasher.ProgressEvent{Message: "Resetting target..."})
	if err := check(C.esf_session_reset(s.ptr)); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Reset: done"})
	return nil
}

func (Backend) ReadRegister(ctx context.Context, opts flasher.Options, address uint32) (uint32, error) {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return 0, err
	}
	defer s.close()

	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Reading register 0x%x...", address)})
	var value C.uint32_t
	if err := check(C.esf_read_register(s.ptr, C.uint32_t(address), &value)); err != nil {
		return 0, err
	}
	return uint32(value), nil
}

func (Backend) WriteRegister(ctx context.Context, opts flasher.Options, address, value uint32) error {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return err
	}
	defer s.close()
	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Writing 0x%x to register 0x%x...", value, address)})
	if err := check(C.esf_write_register(s.ptr, C.uint32_t(address), C.uint32_t(value))); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Write register: done"})
	return nil
}

func newConnectedSession(ctx context.Context, opts flasher.Options) (*session, error) {
	s, err := newSession(ctx, opts)
	if err != nil {
		return nil, err
	}
	mode := "stub"
	if opts.NoStub {
		mode = "ROM bootloader"
	}
	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Connecting to %s at %d baud using %s...", opts.Port, opts.Baud, mode),
	})
	afterBaud := opts.AfterBaud
	if afterBaud == opts.Baud {
		afterBaud = 0
	}
	if afterBaud != 0 {
		report(opts, flasher.ProgressEvent{
			Message: fmt.Sprintf("Changing baud to %d after connect...", afterBaud),
		})
	}
	if err := check(C.esf_session_connect(
		s.ptr,
		C.bool(!opts.NoStub),
		C.uint32_t(afterBaud),
		C.uint32_t(opts.TimeoutMillis),
		C.int32_t(opts.ConnectAttempts),
	)); err != nil {
		s.close()
		return nil, err
	}
	report(opts, flasher.ProgressEvent{Message: "Connected"})
	return s, nil
}

func newSession(ctx context.Context, opts flasher.Options) (*session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	device := C.CString(opts.Port)
	defer C.free(unsafe.Pointer(device))

	var ptr *C.esf_session_t
	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Opening %s...", opts.Port)})
	if err := check(C.esf_session_new(device, C.uint32_t(opts.Baud), C.int(resetMode(opts.ResetMode)), &ptr)); err != nil {
		return nil, err
	}
	return &session{ptr: ptr}, nil
}

func (s *session) close() {
	if s == nil || s.ptr == nil {
		return
	}
	C.esf_session_free(s.ptr)
	s.ptr = nil
}

func (s *session) writeImage(ctx context.Context, opts flasher.Options, image flasher.Image) error {
	if !opts.NoCompress {
		return s.writeImageCompressed(ctx, opts, image)
	}
	return s.writeImageUncompressed(ctx, opts, image)
}

func (s *session) writeImageCompressed(ctx context.Context, opts flasher.Options, image flasher.Image) error {
	data, err := os.ReadFile(image.Path)
	if err != nil {
		return fmt.Errorf("read %s: %w", image.Path, err)
	}
	if len(data) == 0 {
		return fmt.Errorf("%s is empty", image.Path)
	}
	if uint64(len(data)) > uint64(^uint32(0)) {
		return fmt.Errorf("%s is too large", image.Path)
	}

	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Compressing %s (%d bytes)...", image.Path, len(data)),
	})
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(data); err != nil {
		zw.Close()
		return fmt.Errorf("compress %s: %w", image.Path, err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finish compression for %s: %w", image.Path, err)
	}

	compressedData := compressed.Bytes()
	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Compressed %d bytes to %d bytes (%.1f%%).", len(data), len(compressedData), compressionRatio(len(compressedData), len(data))),
	})
	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Erasing flash for %s at 0x%x (%d bytes uncompressed)...", image.Path, image.Address, len(data)),
	})
	if err := check(C.esf_flash_deflate_start(
		s.ptr,
		C.uint32_t(image.Address),
		C.uint32_t(len(data)),
		C.uint32_t(len(compressedData)),
		C.uint32_t(deflateBlockSize),
	)); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Writing compressed %s at 0x%x...", image.Path, image.Address),
	})

	start := time.Now()
	total := uint64(len(data))
	compressedTotal := uint64(len(compressedData))
	var sent uint64
	for sent < compressedTotal {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := minU64(uint64(deflateBlockSize), compressedTotal-sent)
		if err := check(C.esf_flash_deflate_write(
			s.ptr,
			unsafe.Pointer(&compressedData[sent]),
			C.uint32_t(chunk),
		)); err != nil {
			return err
		}
		sent += chunk
		current := (sent * total) / compressedTotal
		if current < total {
			report(opts, flasher.ProgressEvent{
				Operation: "Write flash",
				Current:   current,
				Total:     total,
				RateKbit:  kbitRate(current, start),
			})
		}
	}

	report(opts, flasher.ProgressEvent{Message: "Finishing compressed write..."})
	if err := check(C.esf_flash_deflate_finish(s.ptr)); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{
		Operation: "Write flash",
		Current:   total,
		Total:     total,
		RateKbit:  kbitRate(total, start),
		Done:      true,
	})

	report(opts, flasher.ProgressEvent{Message: "Verifying flash MD5..."})
	sum := md5.Sum(data)
	md5Hex := make([]byte, hex.EncodedLen(len(sum)))
	hex.Encode(md5Hex, sum[:])
	if err := check(C.esf_flash_verify_md5(
		s.ptr,
		C.uint32_t(image.Address),
		C.uint32_t(len(data)),
		(*C.uint8_t)(unsafe.Pointer(&md5Hex[0])),
	)); err != nil {
		return err
	}

	return nil
}

func (s *session) writeImageUncompressed(ctx context.Context, opts flasher.Options, image flasher.Image) error {
	file, err := os.Open(image.Path)
	if err != nil {
		return fmt.Errorf("open %s: %w", image.Path, err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat %s: %w", image.Path, err)
	}
	if stat.Size() <= 0 {
		return fmt.Errorf("%s is empty", image.Path)
	}
	if stat.Size() > int64(^uint32(0)) {
		return fmt.Errorf("%s is too large", image.Path)
	}

	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Erasing flash for %s at 0x%x (%d bytes)...", image.Path, image.Address, stat.Size()),
	})
	if err := check(C.esf_flash_start(s.ptr, C.uint32_t(image.Address), C.uint32_t(stat.Size()), C.uint32_t(flashBlockSize), C.bool(false))); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Writing %s at 0x%x...", image.Path, image.Address),
	})
	buf := make([]byte, flashBlockSize)
	written := uint64(0)
	total := uint64(stat.Size())
	start := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := file.Read(buf)
		if n > 0 {
			if err := check(C.esf_flash_write(s.ptr, unsafe.Pointer(&buf[0]), C.uint32_t(n))); err != nil {
				return err
			}
			written += uint64(n)
			if written < total {
				report(opts, flasher.ProgressEvent{
					Operation: "Write flash",
					Current:   written,
					Total:     total,
					RateKbit:  kbitRate(written, start),
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("read %s: %w", image.Path, readErr)
		}
	}

	report(opts, flasher.ProgressEvent{
		Operation: "Write flash",
		Current:   total,
		Total:     total,
		RateKbit:  kbitRate(total, start),
		Done:      true,
	})
	report(opts, flasher.ProgressEvent{Message: "Verifying flash..."})
	if err := check(C.esf_flash_finish(s.ptr)); err != nil {
		return err
	}
	return nil
}

func report(opts flasher.Options, event flasher.ProgressEvent) {
	if opts.Progress != nil {
		opts.Progress(event)
	}
}

func resetMode(mode flasher.ResetMode) int {
	switch mode {
	case flasher.ResetModeNone:
		return 1
	default:
		return 0
	}
}

func minU32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

func minU64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

func kbitRate(bytes uint64, start time.Time) float64 {
	elapsed := time.Since(start).Seconds()
	if elapsed <= 0 {
		return 0
	}
	return (float64(bytes) * 8) / 1000 / elapsed
}

func compressionRatio(compressed, original int) float64 {
	if original == 0 {
		return 0
	}
	return (float64(compressed) / float64(original)) * 100
}

func targetName(target int) string {
	switch target {
	case 0:
		return "ESP8266"
	case 1:
		return "ESP32"
	case 2:
		return "ESP32-S2"
	case 3:
		return "ESP32-C3"
	case 4:
		return "ESP32-S3"
	case 5:
		return "ESP32-C2"
	case 6:
		return "ESP32-C5"
	case 7:
		return "ESP32-H2"
	case 8:
		return "ESP32-C6"
	case 9:
		return "ESP32-P4"
	case 10:
		return "ESP32-C61"
	default:
		return fmt.Sprintf("unknown (%d)", target)
	}
}

func check(code C.int) error {
	if code == C.ESF_BRIDGE_OK {
		return nil
	}
	return fmt.Errorf("esp-serial-flasher error %d", int(code))
}
