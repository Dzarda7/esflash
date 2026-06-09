# esflash

`esflash` is a command-line flasher for Espressif chips. It provides an
esptool-like CLI written in Go while using Espressif's portable C library,
[`esp-serial-flasher`](https://github.com/espressif/esp-serial-flasher), for the
actual ROM bootloader and flasher-stub protocol.

The project is intentionally small: Go owns argument parsing, file handling,
progress output, and command UX; C owns the serial flashing protocol.

## Features

- Esptool-style `write-flash` with multiple `<address> <file>` pairs.
- Compressed flashing by default, with `--no-compress` for plain writes.
- Stub connection by default, with `--no-stub` for ROM bootloader mode.
- Flash readback, full-chip erase, region erase, reset, RAM load, and register
  read/write commands.
- `chip-info` command for target, MAC, flash size, and security information
  where the chip supports it.
- Progress output with write speed in `kbit/s`.
- Linux and macOS support through a project-owned POSIX serial port.
- Reproducible builds against a pinned `esp-serial-flasher` Git submodule.

## Supported Targets

Target chip support follows `esp-serial-flasher`. The current library supports
ESP8266 and the ESP32 family, including ESP32, ESP32-S2, ESP32-S3, ESP32-C2,
ESP32-C3, ESP32-C5, ESP32-C6, ESP32-H2, ESP32-P4, and ESP32-C61.

`esflash` currently supports serial transports exposed as host serial ports:

- Linux: `/dev/ttyUSB*`, `/dev/ttyACM*`, and similar serial devices.
- macOS: `/dev/cu.*` serial devices.
- RFC2217: `rfc2217://host:port` remote serial bridges.

Windows support is planned, but not implemented yet.

## Setup

Prerequisites:

- Go
- CMake
- C compiler
- Git submodule support

```bash
git submodule update --init --recursive
make build
```

The binary is written to `build/<goos>-<goarch>/bin/esflash`.

Default Linux builds are dynamically linked against the system C runtime. For
portable Linux release binaries, use the optional musl static build mode:

```bash
make build STATIC=1 CC=musl-gcc
```

For cross builds, use the matching musl compiler, for example:

```bash
make build STATIC=1 GOOS=linux GOARCH=arm64 CC=aarch64-linux-musl-gcc AR=aarch64-linux-musl-ar
```

## Quick Start

```bash
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 chip-info
```

Flash bootloader, partition table, and app:

```bash
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 write-flash \
  0x1000 bootloader.bin \
  0x8000 partition-table.bin \
  0x10000 app.bin
```

Flash at a higher baud rate:

```bash
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 --baud 921600 write-flash \
  0x10000 app.bin
```

Read, erase, and reset:

```bash
build/linux-amd64/bin/esflash --port /dev/ttyACM0 read-flash 0x10000 0x100000 app-readback.bin
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 erase-region 0x10000 0x10000
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 erase-flash
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 reset
```

Use an RFC2217 remote serial bridge:

```bash
build/linux-amd64/bin/esflash --port rfc2217://192.168.1.50:4000 chip-info
build/linux-amd64/bin/esflash --port rfc2217://192.168.1.50:4000 --baud 921600 write-flash \
  0x10000 app.bin
```

## Commands

```text
chip-info      Connect and print target information
write-flash    Write one or more binary images to flash
read-flash     Read flash contents to a file
erase-flash    Erase the whole flash chip
erase-region   Erase a flash region
load-ram       Load an ESP image into RAM and run it
reset          Reset the target
read-reg       Read a target register
write-reg      Write a target register
completion     Generate shell completion script
```

Run command-specific help with:

```bash
esflash write-flash --help
```

## Baud Rate

`esflash` follows esptool's baud-rate model:

- `--connect-baud` is the initial ROM connection baud rate. Default: `115200`.
- `--baud` is the baud rate used after connecting. Default: `460800`.

For example:

```bash
esflash --port /dev/ttyUSB0 --baud 1000000 write-flash 0x10000 app.bin
```

If `--baud` equals `--connect-baud`, `esflash` does not send a redundant
change-baud command.

## Compression

The flasher stub is used by default. Pass `--no-stub` to use the ROM bootloader
connection path.

`write-flash` uses compressed flashing by default. Pass `--no-compress` to use
plain uncompressed writes. Compressed flashing requires the stub, so combine
`--no-stub` with `--no-compress`.

```bash
esflash --port /dev/ttyUSB0 write-flash 0x10000 app.bin
esflash --port /dev/ttyUSB0 --no-compress write-flash 0x10000 app.bin
esflash --port /dev/ttyUSB0 --no-stub --no-compress write-flash 0x10000 app.bin
```

Note: large compressed writes with 16 KiB compressed blocks are still under
investigation. Use `--no-compress` if compressed flashing is unstable for your
setup.

## Reset Modes

- `dtr-rts`, the default for common USB-to-UART boards.
- `none`, for manual bootloader entry and reset.

GPIO reset through libgpiod is intentionally left for a later backend update.

## Linux

On Linux, make sure your user can access the serial device. This usually means
being in the `dialout` group:

```bash
sudo usermod -aG dialout "$USER"
```

Log out and back in after changing groups.

## macOS

Install dependencies:

```bash
brew install go cmake
xcode-select --install
```

Build:

```bash
make build
```

macOS serial device names vary, so pass the port explicitly:

```bash
build/darwin-arm64/bin/esflash --port /dev/cu.usbserial-0001 chip-info
build/darwin-arm64/bin/esflash --port /dev/cu.usbmodem101 chip-info
```

Common USB-UART adapters usually appear as `/dev/cu.usbserial*`. Native USB
serial devices often appear as `/dev/cu.usbmodem*`.

## RFC2217

RFC2217 ports are implemented in Go on top of `net.Conn`, while the C bridge
only forwards `esp-serial-flasher` port callbacks to Go. This keeps the remote
serial transport independent from POSIX serial APIs and does not add extra
dynamic library dependencies to static Linux builds.

Use the URL form `rfc2217://host:port`. The transport supports Telnet escaping,
baud-rate changes, and DTR/RTS reset control. USB Serial JTAG auto-detection is
not available through RFC2217, so remote bridges use the regular DTR/RTS reset
sequence.

## Architecture

The repository keeps third-party protocol code and project-owned platform code
separate:

```text
third_party/esp-serial-flasher  upstream C protocol library
platform/                       esflash serial port implementation
internal/flasher/native         cgo bridge and Go backend
internal/cli                    Cobra command line
```

The Makefile builds two static archives before linking the Go binary:

- `libflasher.a` from the `esp-serial-flasher` submodule with `PORT=USER_DEFINED`
- `libesflash_platform.a` from `platform/`

## Cross Builds

Cross builds require a matching C compiler because cgo links C archives into
the Go binary:

```bash
make build GOOS=linux GOARCH=arm64 CC=aarch64-linux-gnu-gcc
```

Linux ARMv7:

```bash
make build GOOS=linux GOARCH=arm GOARM=7 CC=arm-linux-gnueabihf-gcc AR=arm-linux-gnueabihf-ar
```

Cross-compiling to macOS from Linux requires a Darwin-capable toolchain such as
osxcross. Native macOS builds can use Apple's `clang`.

Static Linux builds are optional and require a musl toolchain:

```bash
make build STATIC=1 CC=x86_64-linux-musl-gcc
```

`STATIC=1` is Linux-only. macOS always links Apple system libraries and
frameworks dynamically.

## Release Targets

The GitHub Actions workflow builds the same supported OS/architecture set as
current esptool releases, except Windows is postponed until a Windows serial
backend exists:

- `linux-amd64`
- `linux-aarch64`
- `linux-armv7`
- `linux-amd64-static`
- `linux-aarch64-static`
- `linux-armv7-static`
- `macos-amd64`
- `macos-arm64`

## Development

Format and test:

```bash
gofmt -w cmd internal
make test
```

Clean generated build artifacts:

```bash
make clean
```
