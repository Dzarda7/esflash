#include "go_port.h"

#include <stdarg.h>
#include <stdio.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "_cgo_export.h"
#include "esp_loader_error.h"
#include "esp_loader_io.h"

#define SERIAL_FLASHER_RESET_HOLD_TIME_MS 100
#define SERIAL_FLASHER_BOOT_HOLD_TIME_MS 50

static int64_t time_now_ms(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000LL + (int64_t)ts.tv_nsec / 1000000LL;
}

static void delay_ms(uint32_t ms)
{
    usleep((useconds_t)ms * 1000U);
}

static esp_loader_error_t go_port_init(esp_loader_port_t *port)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    p->time_end = 0;
    return (esp_loader_error_t)esflash_go_transport_set_baud(p->handle, p->baudrate);
}

static void go_port_deinit(esp_loader_port_t *port)
{
    (void)port;
}

static esp_loader_error_t go_port_write(esp_loader_port_t *port, const uint8_t *data,
                                        uint16_t size, uint32_t timeout)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    return (esp_loader_error_t)esflash_go_transport_write(
        p->handle, (uint8_t *)data, size, timeout);
}

static esp_loader_error_t go_port_read(esp_loader_port_t *port, uint8_t *data,
                                       uint16_t size, uint32_t timeout)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    (void)timeout;
    int64_t remaining = p->time_end - time_now_ms();
    uint32_t wait_ms = remaining > 0 ? (uint32_t)remaining : 0;
    return (esp_loader_error_t)esflash_go_transport_read(p->handle, data, size, wait_ms);
}

static void go_port_start_timer(esp_loader_port_t *port, uint32_t ms)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    p->time_end = time_now_ms() + (int64_t)ms;
}

static uint32_t go_port_remaining_time(esp_loader_port_t *port)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    int64_t remaining = p->time_end - time_now_ms();
    return remaining > 0 ? (uint32_t)remaining : 0;
}

static void go_port_delay_ms(esp_loader_port_t *port, uint32_t ms)
{
    (void)port;
    delay_ms(ms);
}

static esp_loader_error_t go_port_change_rate(esp_loader_port_t *port, uint32_t rate)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    esp_loader_error_t err = (esp_loader_error_t)esflash_go_transport_set_baud(p->handle, rate);
    if (err == ESP_LOADER_SUCCESS) {
        p->baudrate = rate;
    }
    return err;
}

static void go_port_reset_target(esp_loader_port_t *port)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    if (p->reset_mode == ESFLASH_RESET_NONE) {
        return;
    }

    esflash_go_transport_set_dtr_rts(p->handle, 0, 1);
    delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS);
    esflash_go_transport_set_dtr_rts(p->handle, 0, 0);
}

static void go_port_enter_bootloader(esp_loader_port_t *port)
{
    esf_go_port_t *p = container_of(port, esf_go_port_t, port);
    if (p->reset_mode == ESFLASH_RESET_NONE) {
        return;
    }

    esflash_go_transport_set_dtr_rts(p->handle, 1, 0);
    delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS + SERIAL_FLASHER_BOOT_HOLD_TIME_MS);
    esflash_go_transport_flush_input(p->handle);
}

static void go_port_log(esp_loader_port_t *port, esp_loader_log_level_t level,
                        const char *fmt, va_list args)
{
    (void)port;
    (void)level;
    vfprintf(stderr, fmt, args);
    fputc('\n', stderr);
}

static const esp_loader_port_ops_t go_port_ops = {
    .init = go_port_init,
    .deinit = go_port_deinit,
    .enter_bootloader = go_port_enter_bootloader,
    .reset_target = go_port_reset_target,
    .start_timer = go_port_start_timer,
    .remaining_time = go_port_remaining_time,
    .delay_ms = go_port_delay_ms,
    .log = go_port_log,
    .log_hex = NULL,
    .change_transmission_rate = go_port_change_rate,
    .write = go_port_write,
    .read = go_port_read,
    .spi_set_cs = NULL,
    .sdio_write = NULL,
    .sdio_read = NULL,
    .sdio_card_init = NULL,
};

void esf_go_port_init(esf_go_port_t *port, uintptr_t handle, uint32_t baudrate,
                      esflash_reset_mode_t reset_mode)
{
    memset(port, 0, sizeof(*port));
    port->port.ops = &go_port_ops;
    port->handle = handle;
    port->baudrate = baudrate;
    port->reset_mode = reset_mode;
}
