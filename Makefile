GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
GOARM ?=
CC ?= cc
AR ?= ar
GO_TAGS ?= netgo osusergo
GO_LDFLAGS ?=

ifeq ($(STATIC),1)
ifeq ($(GOOS),linux)
GO_LDFLAGS += -linkmode external -extldflags "-static -no-pie"
endif
endif

ifeq ($(GOARCH),arm)
TARGET := $(GOOS)-armv$(GOARM)
else
TARGET := $(GOOS)-$(GOARCH)
endif
BUILD_DIR := $(CURDIR)/build/$(TARGET)
ESF_BUILD_DIR := $(BUILD_DIR)/esp-serial-flasher
LIB_DIR := $(BUILD_DIR)/lib
BIN_DIR := $(BUILD_DIR)/bin
ESF_DIR := $(CURDIR)/third_party/esp-serial-flasher
PLATFORM_DIR := $(CURDIR)/platform
PLATFORM_OBJS := $(BUILD_DIR)/obj/esflash_port.o $(BUILD_DIR)/obj/serial_posix.o

.PHONY: build test c-archive platform-archive tidy clean check-supported

build: c-archive platform-archive
	mkdir -p "$(BIN_DIR)"
	CGO_ENABLED=1 GOOS="$(GOOS)" GOARCH="$(GOARCH)" GOARM="$(GOARM)" CC="$(CC)" \
		CGO_LDFLAGS="-L$(LIB_DIR) -lesflash_platform -lflasher" \
		go build -tags "$(GO_TAGS)" -ldflags '$(GO_LDFLAGS)' -o "$(BIN_DIR)/esflash" ./cmd/esflash

test: c-archive platform-archive
	CGO_ENABLED=1 GOOS="$(GOOS)" GOARCH="$(GOARCH)" GOARM="$(GOARM)" CC="$(CC)" \
		CGO_LDFLAGS="-L$(LIB_DIR) -lesflash_platform -lflasher" \
		go test -tags "$(GO_TAGS)" -ldflags '$(GO_LDFLAGS)' ./...

c-archive: check-supported
	mkdir -p "$(LIB_DIR)"
	CC="$(CC)" cmake -Wno-dev -S "$(ESF_DIR)" -B "$(ESF_BUILD_DIR)" \
		-DPORT=USER_DEFINED \
		-DCMAKE_ARCHIVE_OUTPUT_DIRECTORY="$(LIB_DIR)"
	cmake --build "$(ESF_BUILD_DIR)" --target flasher

platform-archive: check-supported
	mkdir -p "$(LIB_DIR)" "$(BUILD_DIR)/obj"
	"$(CC)" -I"$(PLATFORM_DIR)" \
		-I"$(ESF_DIR)/include" -I"$(ESF_DIR)/port" -I"$(ESF_DIR)/private_include" \
		-c "$(PLATFORM_DIR)/esflash_port.c" -o "$(BUILD_DIR)/obj/esflash_port.o"
	"$(CC)" -I"$(PLATFORM_DIR)" \
		-c "$(PLATFORM_DIR)/posix/serial.c" -o "$(BUILD_DIR)/obj/serial_posix.o"
	"$(AR)" rcs "$(LIB_DIR)/libesflash_platform.a" $(PLATFORM_OBJS)

tidy:
	go mod tidy

clean:
	rm -rf "$(CURDIR)/build"

check-supported:
	@if [ "$(GOOS)" != "linux" ] && [ "$(GOOS)" != "darwin" ]; then \
		echo "Only linux and darwin builds are implemented right now; requested GOOS=$(GOOS)"; \
		exit 1; \
	fi
	@if [ "$(STATIC)" = "1" ] && [ "$(GOOS)" != "linux" ]; then \
		echo "STATIC=1 is only implemented for Linux; requested GOOS=$(GOOS)"; \
		exit 1; \
	fi
	@if [ "$(STATIC)" = "1" ] && [ "$(GOOS)" = "linux" ]; then \
		triple="$$("$(CC)" -dumpmachine 2>/dev/null || true)"; \
		case "$(CC) $$triple" in \
			*musl*) ;; \
			*) echo "STATIC=1 on Linux requires a musl toolchain, for example CC=musl-gcc or CC=x86_64-linux-musl-gcc"; exit 1 ;; \
		esac; \
	fi
