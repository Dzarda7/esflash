//go:build linux || darwin

package native

/*
#cgo CFLAGS: -I${SRCDIR}/../../../third_party/esp-serial-flasher/include
#cgo CFLAGS: -I${SRCDIR}/../../../third_party/esp-serial-flasher/port
#cgo CFLAGS: -I${SRCDIR}/../../../third_party/esp-serial-flasher/private_include
#cgo CFLAGS: -I${SRCDIR}/../../../platform
#include "esf_bridge.h"
*/
import "C"

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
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
const ramBlockSize = 0x1800
const readBlockSize = 4096
const deflateFinishTimeoutPerMB = 40000

type Backend struct{}

type session struct {
	initialized     bool
	transportHandle uintptr
}

func (s *session) loader() *C.esp_loader_t {
	return C.esf_loader()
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
	loader := s.loader()

	var cInfo C.esf_chip_info_t
	if err := check(C.esf_chip_info(loader, &cInfo)); err != nil {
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
	loader := s.loader()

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
		if err := checkLoader(C.esp_loader_flash_read(loader, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.uint32_t(current), C.uint32_t(chunk))); err != nil {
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
	loader := s.loader()
	report(opts, flasher.ProgressEvent{Message: "Erasing entire flash..."})
	if err := checkLoader(C.esp_loader_flash_erase(loader)); err != nil {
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
	loader := s.loader()
	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Erasing %d bytes at 0x%x...", size, address)})
	if err := checkLoader(C.esp_loader_flash_erase_region(loader, C.uint32_t(address), C.uint32_t(size))); err != nil {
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
	if err := s.loadRAMImage(ctx, opts, data); err != nil {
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
	loader := s.loader()
	report(opts, flasher.ProgressEvent{Message: "Resetting target..."})
	C.esp_loader_reset_target(loader)
	report(opts, flasher.ProgressEvent{Message: "Reset: done"})
	return nil
}

func (Backend) ReadRegister(ctx context.Context, opts flasher.Options, address uint32) (uint32, error) {
	s, err := newConnectedSession(ctx, opts)
	if err != nil {
		return 0, err
	}
	defer s.close()
	loader := s.loader()

	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Reading register 0x%x...", address)})
	var value C.uint32_t
	if err := checkLoader(C.esp_loader_read_register(loader, C.uint32_t(address), &value)); err != nil {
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
	loader := s.loader()
	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Writing 0x%x to register 0x%x...", value, address)})
	if err := checkLoader(C.esp_loader_write_register(loader, C.uint32_t(address), C.uint32_t(value))); err != nil {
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
	loader := s.loader()
	var args C.esp_loader_connect_args_t
	args.sync_timeout = C.uint32_t(opts.TimeoutMillis)
	args.trials = C.int32_t(opts.ConnectAttempts)

	var connectErr C.esp_loader_error_t
	if opts.NoStub {
		connectErr = C.esp_loader_connect(loader, &args)
	} else {
		connectErr = C.esp_loader_connect_with_stub(loader, &args)
	}
	if err := checkLoader(connectErr); err != nil {
		s.close()
		return nil, err
	}

	if afterBaud != 0 && C.esp_loader_get_target(loader) != C.ESP8266_CHIP {
		errCode := C.esp_loader_change_transmission_rate(loader, C.uint32_t(afterBaud))
		if errCode != C.ESP_LOADER_SUCCESS && errCode != C.ESP_LOADER_ERROR_UNSUPPORTED_FUNC {
			s.close()
			return nil, checkLoader(errCode)
		}
	}
	report(opts, flasher.ProgressEvent{Message: "Connected"})
	return s, nil
}

func newSession(ctx context.Context, opts flasher.Options) (*session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Opening %s...", opts.Port)})
	if opts.Port == "" {
		return nil, fmt.Errorf("port is required")
	}

	s := &session{}

	if isRFC2217Port(opts.Port) {
		transport, err := newRFC2217Transport(ctx, opts.Port)
		if err != nil {
			return nil, err
		}
		s.transportHandle = registerGoTransport(transport)
		if err := check(C.esf_loader_init_go(C.uintptr_t(s.transportHandle), C.uint32_t(opts.Baud), C.int(resetMode(opts.ResetMode)))); err != nil {
			s.close()
			return nil, err
		}
	} else {
		device := append([]byte(opts.Port), 0)
		if err := check(C.esf_loader_init((*C.char)(unsafe.Pointer(&device[0])), C.uint32_t(opts.Baud), C.int(resetMode(opts.ResetMode)))); err != nil {
			s.close()
			return nil, err
		}
	}

	s.initialized = true
	return s, nil
}

func (s *session) close() {
	if s == nil {
		return
	}
	if s.initialized {
		C.esf_loader_deinit()
		s.initialized = false
	}
	if s.transportHandle != 0 {
		unregisterGoTransport(s.transportHandle)
		s.transportHandle = 0
	}
}

func (s *session) writeImage(ctx context.Context, opts flasher.Options, image flasher.Image) error {
	if !opts.NoCompress {
		return s.writeImageCompressed(ctx, opts, image)
	}
	return s.writeImageUncompressed(ctx, opts, image)
}

func (s *session) loadRAMImage(ctx context.Context, opts flasher.Options, image []byte) error {
	header, err := s.parseRAMHeader(image)
	if err != nil {
		return err
	}

	cursor := header.offset
	for seg := 0; seg < header.segments; seg++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		segment, nextCursor, err := parseRAMSegment(image, cursor, seg)
		if err != nil {
			return err
		}
		cursor = nextCursor
		if len(segment.data) == 0 {
			continue
		}
		if err := s.loadRAMSegment(ctx, opts, segment, seg); err != nil {
			return err
		}
	}

	var cfg C.esp_loader_mem_cfg_t
	if err := checkLoader(C.esp_loader_mem_finish(s.loader(), &cfg, C.uint32_t(header.entrypoint))); err != nil {
		return err
	}
	return nil
}

type ramHeader struct {
	segments   int
	entrypoint uint32
	offset     int
}

type ramSegment struct {
	address uint32
	data    []byte
}

func (s *session) parseRAMHeader(image []byte) (ramHeader, error) {
	if len(image) < 8 {
		return ramHeader{}, fmt.Errorf("RAM image is too small")
	}

	header := ramHeader{
		segments:   int(image[1]),
		entrypoint: binary.LittleEndian.Uint32(image[4:8]),
		offset:     0x18,
	}
	if C.esp_loader_get_target(s.loader()) == C.ESP8266_CHIP {
		header.offset = 0x8
	}
	if len(image) < header.offset {
		return ramHeader{}, fmt.Errorf("RAM image is too small for target header")
	}
	return header, nil
}

func parseRAMSegment(image []byte, cursor int, segmentIndex int) (ramSegment, int, error) {
	if len(image)-cursor < 8 {
		return ramSegment{}, 0, fmt.Errorf("RAM image segment %d header is truncated", segmentIndex)
	}

	address := binary.LittleEndian.Uint32(image[cursor : cursor+4])
	size := binary.LittleEndian.Uint32(image[cursor+4 : cursor+8])
	cursor += 8

	if uint64(size) > uint64(len(image)-cursor) {
		return ramSegment{}, 0, fmt.Errorf("RAM image segment %d is truncated", segmentIndex)
	}
	nextCursor := cursor + int(size)
	return ramSegment{address: address, data: image[cursor:nextCursor]}, nextCursor, nil
}

func (s *session) loadRAMSegment(ctx context.Context, opts flasher.Options, segment ramSegment, segmentIndex int) error {
	var cfg C.esp_loader_mem_cfg_t
	cfg.offset = C.uint32_t(segment.address)
	cfg.size = C.uint32_t(len(segment.data))
	cfg.block_size = C.uint32_t(ramBlockSize)
	if err := checkLoader(C.esp_loader_mem_start(s.loader(), &cfg)); err != nil {
		return err
	}

	operation := fmt.Sprintf("Load RAM segment %d", segmentIndex+1)
	return writeChunks(ctx, opts, operation, uint64(len(segment.data)), uint64(len(segment.data)), ramBlockSize,
		func(offset, chunk uint64) error {
			if err := checkLoader(C.esp_loader_mem_write(
				s.loader(),
				&cfg,
				unsafe.Pointer(&segment.data[int(offset)]),
				C.uint32_t(chunk),
			)); err != nil {
				return err
			}
			return nil
		},
		nil)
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
	zw, err := zlib.NewWriterLevel(&compressed, zlib.BestCompression)
	if err != nil {
		return fmt.Errorf("create compressor for %s: %w", image.Path, err)
	}
	if _, err := zw.Write(data); err != nil {
		zw.Close()
		return fmt.Errorf("compress %s: %w", image.Path, err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finish compression for %s: %w", image.Path, err)
	}

	compressedData := compressed.Bytes()
	if uint64(len(compressedData)) > uint64(^uint32(0)) {
		return fmt.Errorf("%s compressed data is too large", image.Path)
	}
	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Compressed %d bytes to %d bytes (%.1f%%).", len(data), len(compressedData), compressionRatio(len(compressedData), len(data))),
	})
	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Erasing flash for %s at 0x%x (%d bytes uncompressed)...", image.Path, image.Address, len(data)),
	})
	var cfg C.esp_loader_flash_deflate_cfg_t
	cfg.offset = C.uint32_t(image.Address)
	cfg.image_size = C.uint32_t(len(data))
	cfg.compressed_size = C.uint32_t(len(compressedData))
	cfg.block_size = C.uint32_t(deflateBlockSize)
	loader := s.loader()
	if err := checkLoader(C.esp_loader_flash_deflate_start(loader, &cfg)); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{
		Message: fmt.Sprintf("Writing compressed %s at 0x%x...", image.Path, image.Address),
	})
	total := uint64(len(data))
	compressedTotal := uint64(len(compressedData))
	if err := writeChunks(ctx, opts, "Write flash", compressedTotal, total, deflateBlockSize,
		func(offset, chunk uint64) error {
			return checkLoader(C.esp_loader_flash_deflate_write(
				loader,
				&cfg,
				unsafe.Pointer(&compressedData[int(offset)]),
				C.uint32_t(chunk),
			))
		},
		func(sent uint64) uint64 {
			return (sent * total) / compressedTotal
		}); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{Message: "Finishing compressed write..."})
	if err := check(C.esf_flash_deflate_finish_with_timeout(loader, C.uint32_t(timeoutPerMB(uint64(len(data)), deflateFinishTimeoutPerMB)))); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{Message: "Verifying flash MD5..."})
	sum := md5.Sum(data)
	md5Hex := make([]byte, hex.EncodedLen(len(sum)))
	hex.Encode(md5Hex, sum[:])
	if err := checkLoader(C.esp_loader_flash_verify_known_md5(
		loader,
		C.uint32_t(image.Address),
		C.uint32_t(len(data)),
		(*C.uint8_t)(unsafe.Pointer(&md5Hex[0])),
	)); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Flash verified."})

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
	var cfg C.esp_loader_flash_cfg_t
	cfg.offset = C.uint32_t(image.Address)
	cfg.image_size = C.uint32_t(stat.Size())
	cfg.block_size = C.uint32_t(flashBlockSize)
	cfg.skip_verify = C.bool(false)
	loader := s.loader()
	if err := checkLoader(C.esp_loader_flash_start(loader, &cfg)); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{Message: fmt.Sprintf("Writing %s at 0x%x...", image.Path, image.Address)})
	buf := make([]byte, flashBlockSize)
	total := uint64(stat.Size())
	if err := writeChunks(ctx, opts, "Write flash", total, total, flashBlockSize,
		func(_ uint64, chunk uint64) error {
			if _, err := io.ReadFull(file, buf[:int(chunk)]); err != nil {
				return fmt.Errorf("read %s: %w", image.Path, err)
			}
			return checkLoader(C.esp_loader_flash_write(loader, &cfg, unsafe.Pointer(&buf[0]), C.uint32_t(chunk)))
		},
		nil); err != nil {
		return err
	}

	report(opts, flasher.ProgressEvent{Message: "Verifying flash MD5..."})
	if err := checkLoader(C.esp_loader_flash_finish(loader, &cfg)); err != nil {
		return err
	}
	report(opts, flasher.ProgressEvent{Message: "Flash verified."})
	return nil
}

func writeChunks(
	ctx context.Context,
	opts flasher.Options,
	operation string,
	wireTotal uint64,
	progressTotal uint64,
	chunkSize uint64,
	write func(offset, chunk uint64) error,
	progressCurrent func(wireWritten uint64) uint64,
) error {
	if progressCurrent == nil {
		progressCurrent = func(wireWritten uint64) uint64 {
			return wireWritten
		}
	}

	start := time.Now()
	var written uint64
	for written < wireTotal {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := minU64(chunkSize, wireTotal-written)
		if err := write(written, chunk); err != nil {
			return err
		}
		written += chunk
		current := progressCurrent(written)
		if current < progressTotal {
			report(opts, flasher.ProgressEvent{
				Operation: operation,
				Current:   current,
				Total:     progressTotal,
				RateKbit:  kbitRate(current, start),
			})
		}
	}
	report(opts, flasher.ProgressEvent{
		Operation: operation,
		Current:   progressTotal,
		Total:     progressTotal,
		RateKbit:  kbitRate(progressTotal, start),
		Done:      true,
	})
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

func timeoutPerMB(bytes uint64, timeoutMillisPerMB uint64) uint32 {
	timeout := (bytes * timeoutMillisPerMB) / (1024 * 1024)
	if timeout < 1000 {
		timeout = 1000
	}
	if timeout > uint64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(timeout)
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
	return fmt.Errorf("esp-serial-flasher error %s (%d)", errorName(code), int(code))
}

func checkLoader(code C.esp_loader_error_t) error {
	return check(C.int(code))
}

func errorName(code C.int) string {
	switch code {
	case C.ESF_BRIDGE_ERR_ALLOC:
		return "BRIDGE_ALLOC"
	case C.ESF_BRIDGE_ERR_PARAM:
		return "BRIDGE_PARAM"
	case C.ESP_LOADER_ERROR_FAIL:
		return "FAIL"
	case C.ESP_LOADER_ERROR_TIMEOUT:
		return "TIMEOUT"
	case C.ESP_LOADER_ERROR_IMAGE_SIZE:
		return "IMAGE_SIZE"
	case C.ESP_LOADER_ERROR_INVALID_MD5:
		return "INVALID_MD5"
	case C.ESP_LOADER_ERROR_INVALID_PARAM:
		return "INVALID_PARAM"
	case C.ESP_LOADER_ERROR_INVALID_TARGET:
		return "INVALID_TARGET"
	case C.ESP_LOADER_ERROR_UNSUPPORTED_CHIP:
		return "UNSUPPORTED_CHIP"
	case C.ESP_LOADER_ERROR_UNSUPPORTED_FUNC:
		return "UNSUPPORTED_FUNC"
	case C.ESP_LOADER_ERROR_INVALID_RESPONSE:
		return "INVALID_RESPONSE"
	default:
		return "UNKNOWN"
	}
}
