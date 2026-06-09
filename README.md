# esflash

`esflash` is a Go command-line frontend for Espressif's
[`esp-serial-flasher`](https://github.com/espressif/esp-serial-flasher).

The Go CLI uses Cobra for commands and keeps platform-specific flashing code
behind a backend interface. Linux and macOS use a project-owned POSIX serial
port in `platform/`, linked with `esp-serial-flasher` built as a user-defined
port.

## Setup

```bash
git submodule update --init --recursive
make build
```

The binary is written to `build/<goos>-<goarch>/bin/esflash`.

## Examples

```bash
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 chip-info

build/linux-amd64/bin/esflash --port /dev/ttyUSB0 write-flash \
  0x1000 bootloader.bin \
  0x8000 partition-table.bin \
  0x10000 app.bin

build/linux-amd64/bin/esflash --port /dev/ttyUSB0 --baud 921600 write-flash \
  0x10000 app.bin

build/linux-amd64/bin/esflash --port /dev/ttyACM0 read-flash 0x10000 0x100000 app-readback.bin
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 erase-region 0x10000 0x10000
build/linux-amd64/bin/esflash --port /dev/ttyUSB0 reset
```

The flasher stub is used by default. Pass `--no-stub` to use the ROM bootloader
connection path.

Like esptool, `--baud` is the baud rate used after the initial ROM connection.
The initial connection uses `--connect-baud`, which defaults to `115200`.

`write-flash` uses compressed flashing by default. Pass `--no-compress` to use
plain uncompressed writes. Compressed flashing requires the stub, so combine
`--no-stub` with `--no-compress`.

Supported reset modes in the first version:

- `dtr-rts`, the default for common USB-to-UART boards.
- `none`, for manual bootloader entry and reset.

GPIO reset through libgpiod is intentionally left for a later backend update.

## macOS

Build on macOS with:

```bash
make build
```

macOS serial device names vary, so pass the port explicitly:

```bash
build/darwin-arm64/bin/esflash --port /dev/cu.usbserial-0001 chip-info
build/darwin-arm64/bin/esflash --port /dev/cu.usbmodem101 chip-info
```

## Cross Builds

Cross builds require a matching C compiler because cgo links C archives into
the Go binary:

```bash
make build GOOS=linux GOARCH=arm64 CC=aarch64-linux-gnu-gcc
```

Cross-compiling to macOS from Linux requires a Darwin-capable toolchain such as
osxcross. Native macOS builds can use Apple's `clang`.

## Release Targets

The GitHub Actions workflow builds the same supported OS/architecture set as
current esptool releases, except Windows is postponed until a Windows serial
backend exists:

- `linux-amd64`
- `linux-aarch64`
- `linux-armv7`
- `macos-amd64`
- `macos-arm64`
