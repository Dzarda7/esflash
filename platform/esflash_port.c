/*
 * SPDX-License-Identifier: Apache-2.0
 */

#include "esflash_port.h"

#include <errno.h>
#include <stdarg.h>
#include <stdio.h>
#include <time.h>
#include <unistd.h>

#include "esp_loader_error.h"
#include "esp_loader_io.h"
#include "serial.h"

#ifndef SERIAL_FLASHER_RESET_HOLD_TIME_MS
#define SERIAL_FLASHER_RESET_HOLD_TIME_MS 100
#endif

#ifndef SERIAL_FLASHER_BOOT_HOLD_TIME_MS
#define SERIAL_FLASHER_BOOT_HOLD_TIME_MS 50
#endif

#ifndef ESFLASH_USB_REENUMERATE_TIMEOUT_MS
#define ESFLASH_USB_REENUMERATE_TIMEOUT_MS 3000
#endif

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

static esp_loader_error_t wait_for_port_reopen(esflash_port_t *p, uint32_t timeout_ms)
{
    serial_close(p->_serial);
    p->_serial = NULL;

    const int64_t deadline = time_now_ms() + (int64_t)timeout_ms;
    while (time_now_ms() < deadline) {
        delay_ms(100);
        if (serial_open(&p->_serial, p->device) == 0 &&
            serial_set_baud(p->_serial, p->baudrate) == 0) {
            return ESP_LOADER_SUCCESS;
        }
        if (p->_serial != NULL) {
            serial_close(p->_serial);
            p->_serial = NULL;
        }
    }

    return ESP_LOADER_ERROR_TIMEOUT;
}

static esp_loader_error_t port_init(esp_loader_port_t *port)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    p->_time_end = 0;
    p->_is_usb_jtag = false;

    if (serial_open(&p->_serial, p->device) != 0) {
        return ESP_LOADER_ERROR_FAIL;
    }

    if (serial_set_baud(p->_serial, p->baudrate) != 0) {
        serial_close(p->_serial);
        p->_serial = NULL;
        return ESP_LOADER_ERROR_FAIL;
    }

    unsigned int vid = 0;
    unsigned int pid = 0;
    p->_is_usb_jtag = serial_get_usb_id(p->device, &vid, &pid) == 0 &&
                      vid == 0x303A && pid == 0x1001;

    return ESP_LOADER_SUCCESS;
}

static void port_deinit(esp_loader_port_t *port)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    serial_close(p->_serial);
    p->_serial = NULL;
}

static esp_loader_error_t port_write(esp_loader_port_t *port, const uint8_t *data,
                                     uint16_t size, uint32_t timeout)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    (void)timeout;

    return serial_write(p->_serial, data, size) == (ssize_t)size
               ? ESP_LOADER_SUCCESS
               : ESP_LOADER_ERROR_FAIL;
}

static esp_loader_error_t port_read(esp_loader_port_t *port, uint8_t *data,
                                    uint16_t size, uint32_t timeout)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    (void)timeout;

    for (uint16_t i = 0; i < size; i++) {
        int64_t remaining = p->_time_end - time_now_ms();
        unsigned wait_ms = remaining > 0 ? (unsigned)remaining : 0;
        ssize_t n = serial_read(p->_serial, &data[i], 1, wait_ms);
        if (n == 0) {
            return ESP_LOADER_ERROR_TIMEOUT;
        }
        if (n < 0) {
            return ESP_LOADER_ERROR_FAIL;
        }
    }

    return ESP_LOADER_SUCCESS;
}

static void port_start_timer(esp_loader_port_t *port, uint32_t ms)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    p->_time_end = time_now_ms() + (int64_t)ms;
}

static uint32_t port_remaining_time(esp_loader_port_t *port)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    int64_t remaining = p->_time_end - time_now_ms();
    return remaining > 0 ? (uint32_t)remaining : 0;
}

static void port_delay_ms(esp_loader_port_t *port, uint32_t ms)
{
    (void)port;
    delay_ms(ms);
}

static esp_loader_error_t port_change_rate(esp_loader_port_t *port, uint32_t rate)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    if (serial_set_baud(p->_serial, rate) != 0) {
        return ESP_LOADER_ERROR_FAIL;
    }
    p->baudrate = rate;
    return ESP_LOADER_SUCCESS;
}

static void port_reset_target(esp_loader_port_t *port)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    if (p->reset_mode == ESFLASH_RESET_NONE) {
        return;
    }

    serial_set_dtr_rts(p->_serial, 0, 1);
    delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS);
    serial_set_dtr_rts(p->_serial, 0, 0);

    if (p->_is_usb_jtag) {
        (void)wait_for_port_reopen(p, ESFLASH_USB_REENUMERATE_TIMEOUT_MS);
    }
}

static void port_enter_bootloader(esp_loader_port_t *port)
{
    esflash_port_t *p = container_of(port, esflash_port_t, port);
    if (p->reset_mode == ESFLASH_RESET_NONE) {
        return;
    }

    if (p->_is_usb_jtag) {
        serial_set_dtr_rts(p->_serial, 0, 0);
        delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS);
        serial_set_dtr_rts(p->_serial, 1, 0);
        delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS);
        serial_set_dtr_rts(p->_serial, 1, 1);
        serial_set_dtr_rts(p->_serial, 0, 1);
        delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS);
        serial_set_dtr_rts(p->_serial, 0, 0);
        (void)wait_for_port_reopen(p, ESFLASH_USB_REENUMERATE_TIMEOUT_MS);
        return;
    }

    serial_set_dtr_rts(p->_serial, 0, 0);
    serial_set_dtr_rts(p->_serial, 1, 1);
    serial_set_dtr_rts(p->_serial, 0, 1);
    delay_ms(SERIAL_FLASHER_RESET_HOLD_TIME_MS);
    serial_set_dtr_rts(p->_serial, 1, 0);
    delay_ms(SERIAL_FLASHER_BOOT_HOLD_TIME_MS);
    serial_set_dtr_rts(p->_serial, 0, 0);
    serial_flush_input(p->_serial);
}

static void port_log(esp_loader_port_t *port, esp_loader_log_level_t level,
                     const char *fmt, va_list args)
{
    (void)port;
    (void)level;
    vfprintf(stderr, fmt, args);
    fputc('\n', stderr);
}

const esp_loader_port_ops_t esflash_port_ops = {
    .init = port_init,
    .deinit = port_deinit,
    .enter_bootloader = port_enter_bootloader,
    .reset_target = port_reset_target,
    .start_timer = port_start_timer,
    .remaining_time = port_remaining_time,
    .delay_ms = port_delay_ms,
    .log = port_log,
    .log_hex = NULL,
    .change_transmission_rate = port_change_rate,
    .write = port_write,
    .read = port_read,
    .spi_set_cs = NULL,
    .sdio_write = NULL,
    .sdio_read = NULL,
    .sdio_card_init = NULL,
};

const esp_loader_port_ops_t *esflash_port_ops_get(void)
{
    return &esflash_port_ops;
}
