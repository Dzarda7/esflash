//go:build linux || darwin

package native

/*
#include <stdint.h>
#include "esp_loader_error.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
	"unsafe"
)

var errTransportTimeout = errors.New("transport timeout")

type goTransport interface {
	io.Closer
	SetBaud(baud uint32) error
	SetDTRRTS(dtr, rts bool) error
	ReadFull(buf []byte, timeout time.Duration) error
	WriteFull(buf []byte, timeout time.Duration) error
	FlushInput() error
}

var goTransports = struct {
	sync.Mutex
	next uintptr
	m    map[uintptr]goTransport
}{
	next: 1,
	m:    make(map[uintptr]goTransport),
}

func registerGoTransport(t goTransport) uintptr {
	goTransports.Lock()
	defer goTransports.Unlock()

	handle := goTransports.next
	goTransports.next++
	goTransports.m[handle] = t
	return handle
}

func lookupGoTransport(handle C.uintptr_t) (goTransport, error) {
	goTransports.Lock()
	defer goTransports.Unlock()

	t, ok := goTransports.m[uintptr(handle)]
	if !ok {
		return nil, fmt.Errorf("transport handle %d not found", uintptr(handle))
	}
	return t, nil
}

func unregisterGoTransport(handle uintptr) {
	goTransports.Lock()
	t := goTransports.m[handle]
	delete(goTransports.m, handle)
	goTransports.Unlock()

	if t != nil {
		_ = t.Close()
	}
}

func loaderResult(err error) C.int {
	if err == nil {
		return C.ESP_LOADER_SUCCESS
	}
	if errors.Is(err, errTransportTimeout) {
		return C.ESP_LOADER_ERROR_TIMEOUT
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return C.ESP_LOADER_ERROR_TIMEOUT
	}
	return C.ESP_LOADER_ERROR_FAIL
}

//export esflash_go_transport_set_baud
func esflash_go_transport_set_baud(handle C.uintptr_t, baud C.uint32_t) C.int {
	t, err := lookupGoTransport(handle)
	if err != nil {
		return loaderResult(err)
	}
	return loaderResult(t.SetBaud(uint32(baud)))
}

//export esflash_go_transport_read
func esflash_go_transport_read(handle C.uintptr_t, data *C.uint8_t, size C.uint16_t, timeout C.uint32_t) C.int {
	if size == 0 {
		return C.ESP_LOADER_SUCCESS
	}
	if data == nil {
		return C.ESP_LOADER_ERROR_FAIL
	}

	t, err := lookupGoTransport(handle)
	if err != nil {
		return loaderResult(err)
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	return loaderResult(t.ReadFull(buf, time.Duration(timeout)*time.Millisecond))
}

//export esflash_go_transport_write
func esflash_go_transport_write(handle C.uintptr_t, data *C.uint8_t, size C.uint16_t, timeout C.uint32_t) C.int {
	if size == 0 {
		return C.ESP_LOADER_SUCCESS
	}
	if data == nil {
		return C.ESP_LOADER_ERROR_FAIL
	}

	t, err := lookupGoTransport(handle)
	if err != nil {
		return loaderResult(err)
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	return loaderResult(t.WriteFull(buf, time.Duration(timeout)*time.Millisecond))
}

//export esflash_go_transport_set_dtr_rts
func esflash_go_transport_set_dtr_rts(handle C.uintptr_t, dtr C.int, rts C.int) C.int {
	t, err := lookupGoTransport(handle)
	if err != nil {
		return loaderResult(err)
	}
	return loaderResult(t.SetDTRRTS(dtr != 0, rts != 0))
}

//export esflash_go_transport_flush_input
func esflash_go_transport_flush_input(handle C.uintptr_t) C.int {
	t, err := lookupGoTransport(handle)
	if err != nil {
		return loaderResult(err)
	}
	return loaderResult(t.FlushInput())
}
